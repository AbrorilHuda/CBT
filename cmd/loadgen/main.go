package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"cat-aida/internal/metrics"
)

type studentCard struct {
	NIS string
	PIN string
}

type loadConfig struct {
	BaseURL     string
	Token       string
	CSVPath     string
	Clients     int
	Stagger     time.Duration
	Retry       bool
	MaxRetries  int
	Stress      bool
	FetchMedia  bool
	Scenario    string
	ResetStats  bool
	DebugSecret string
}

func main() {
	var cfg loadConfig
	flag.StringVar(&cfg.BaseURL, "base-url", "http://127.0.0.1:8080", "server base URL")
	flag.StringVar(&cfg.Token, "token", "", "exam token (required)")
	flag.StringVar(&cfg.CSVPath, "csv", "kartu_ujian.csv", "path to kartu_ujian.csv")
	flag.IntVar(&cfg.Clients, "clients", 100, "number of virtual clients")
	flag.DurationVar(&cfg.Stagger, "stagger", 5*time.Second, "initial arrival stagger window (e.g. 5s or 0s)")
	flag.BoolVar(&cfg.Retry, "retry", true, "enable exponential backoff + jitter retry on connection/5xx/429 errors")
	flag.IntVar(&cfg.MaxRetries, "max-retries", 5, "max retry attempts per request")
	flag.BoolVar(&cfg.Stress, "stress", false, "3-5x faster answer think time")
	flag.BoolVar(&cfg.FetchMedia, "fetch-media", true, "download question media files")
	flag.StringVar(&cfg.Scenario, "scenario", "normal", "scenario: normal | spike-start | spike-submit")
	flag.BoolVar(&cfg.ResetStats, "reset-stats", true, "call POST /debug/stats/reset before run")
	flag.StringVar(&cfg.DebugSecret, "debug-secret", "", "optional X-Debug-Secret header for stats reset")
	flag.Parse()

	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Token == "" {
		fmt.Fprintln(os.Stderr, "error: -token wajib diisi")
		os.Exit(2)
	}

	cards, err := loadCards(cfg.CSVPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gagal baca CSV %s: %v\n", cfg.CSVPath, err)
		os.Exit(1)
	}
	if len(cards) == 0 {
		fmt.Fprintln(os.Stderr, "error: CSV kosong")
		os.Exit(1)
	}

	if cfg.ResetStats {
		resetServerStats(cfg.BaseURL, cfg.DebugSecret)
	}

	clientMetrics := metrics.NewRegistry()
	var totalReqs, totalFailed, totalRetries, totalGiveups atomic.Int64

	transport := &http.Transport{
		MaxIdleConns:        cfg.Clients * 2,
		MaxIdleConnsPerHost: cfg.Clients * 2,
		IdleConnTimeout:     60 * time.Second,
	}
	defer transport.CloseIdleConnections()

	doReq := func(hc *http.Client, endpoint, method, path string, bodyBytes []byte) (int, []byte, error) {
		maxAttempts := 1
		if cfg.Retry {
			maxAttempts = cfg.MaxRetries + 1
		}
		var (
			lastStatus int
			lastBody   []byte
			lastErr    error
		)
		for attempt := 0; attempt < maxAttempts; attempt++ {
			if attempt > 0 {
				totalRetries.Add(1)
				baseMs := 200.0 * math.Pow(2, float64(attempt-1))
				jitterMs := rand.Float64() * (baseMs * 0.5)
				time.Sleep(time.Duration(baseMs+jitterMs) * time.Millisecond)
			}

			var bodyReader io.Reader
			if bodyBytes != nil {
				bodyReader = bytes.NewReader(bodyBytes)
			}
			req, err := http.NewRequest(method, cfg.BaseURL+path, bodyReader)
			if err != nil {
				return 0, nil, err
			}
			if bodyBytes != nil {
				req.Header.Set("Content-Type", "application/json")
			}
			if method != http.MethodGet && method != http.MethodHead {
				req.Header.Set("X-CAT-Client", "cat-loadgen")
			}

			t0 := time.Now()
			resp, err := hc.Do(req)
			dur := time.Since(t0)
			totalReqs.Add(1)

			if err != nil {
				clientMetrics.ObserveEndpoint(endpoint, dur, true)
				lastStatus = 0
				lastErr = err
				continue
			}

			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			lastStatus = resp.StatusCode
			lastBody = b
			lastErr = nil

			retryable := resp.StatusCode == 429 || resp.StatusCode >= 500
			clientMetrics.ObserveEndpoint(endpoint, dur, resp.StatusCode >= 400)
			if !retryable {
				if resp.StatusCode >= 400 {
					totalFailed.Add(1)
				}
				return lastStatus, lastBody, nil
			}
		}

		totalFailed.Add(1)
		totalGiveups.Add(1)
		if lastErr == nil {
			lastErr = fmt.Errorf("http status %d", lastStatus)
		}
		return lastStatus, lastBody, lastErr
	}

	var submitBarrier time.Time
	if cfg.Scenario == "spike-submit" {
		prep := time.Duration(math.Max(8, math.Ceil(float64(cfg.Clients)/30.0))) * time.Second
		submitBarrier = time.Now().Add(prep)
	}

	startWall := time.Now()
	fmt.Printf("=== LOADGEN GO ===\nscenario=%s clients=%d stagger=%s retry=%v stress=%v media=%v\n",
		cfg.Scenario, cfg.Clients, cfg.Stagger, cfg.Retry, cfg.Stress, cfg.FetchMedia)

	choices := []string{"A", "B", "C", "D", "E"}
	var wg sync.WaitGroup
	for i := 0; i < cfg.Clients; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			rng := rand.New(rand.NewSource(time.Now().UnixNano() + int64(idx)*7919))

			if cfg.Scenario == "spike-submit" {
				time.Sleep(time.Duration(rng.Float64()*2000) * time.Millisecond)
			} else if cfg.Stagger > 0 {
				time.Sleep(time.Duration(rng.Float64() * float64(cfg.Stagger)))
			}

			card := cards[idx%len(cards)]
			jar, _ := cookiejar.New(nil)
			hc := &http.Client{
				Jar:       jar,
				Transport: transport,
				Timeout:   15 * time.Second,
			}

			// 1. Login
			loginPayload, _ := json.Marshal(map[string]string{
				"nis":         card.NIS,
				"pin":         card.PIN,
				"token_ujian": cfg.Token,
				"device_id":   fmt.Sprintf("loadgen-dev-%s", card.NIS),
			})
			code, body, err := doReq(hc, "login", http.MethodPost, "/api/login", loginPayload)
			if err != nil || code != http.StatusOK {
				return
			}
			var loginOut struct {
				ExamID int64 `json:"exam_id"`
			}
			_ = json.Unmarshal(body, &loginOut)
			if loginOut.ExamID == 0 {
				loginOut.ExamID = 1
			}

			// 2. Start
			code, body, err = doReq(hc, "start", http.MethodPost, fmt.Sprintf("/api/exams/%d/start", loginOut.ExamID), nil)
			if err != nil || code != http.StatusOK {
				return
			}
			var startOut struct {
				SessionID int64 `json:"session_id"`
				Questions []struct {
					ID    int64  `json:"id"`
					Tipe  string `json:"tipe"`
					Media string `json:"media"`
				} `json:"questions"`
				MediaManifest []struct {
					Name  string `json:"name"`
					Bytes int64  `json:"bytes"`
				} `json:"media_manifest"`
			}
			_ = json.Unmarshal(body, &startOut)
			if startOut.SessionID == 0 || len(startOut.Questions) == 0 {
				return
			}

			// 3. Ready: paket soal sudah diterima, minta server memulai timer.
			code, _, err = doReq(hc, "ready", http.MethodPost, fmt.Sprintf("/api/sessions/%d/ready", startOut.SessionID), nil)
			if err != nil || code != http.StatusOK {
				return
			}
			if cfg.Scenario == "spike-start" {
				return
			}

			if cfg.Scenario == "spike-submit" {
				n := 5
				if len(startOut.Questions) < n {
					n = len(startOut.Questions)
				}
				ans := make([]map[string]any, 0, n)
				for k := 0; k < n; k++ {
					ans = append(ans, map[string]any{"question_id": startOut.Questions[k].ID, "jawaban": "A", "seq": 1})
				}
				ansBody, _ := json.Marshal(map[string]any{"answers": ans})
				_, _, _ = doReq(hc, "save_answer", http.MethodPut, fmt.Sprintf("/api/sessions/%d/answers", startOut.SessionID), ansBody)

				target := submitBarrier.Add(time.Duration(rng.Float64()*5000) * time.Millisecond)
				if wait := time.Until(target); wait > 0 {
					time.Sleep(wait)
				}
				_, _, _ = doReq(hc, "submit", http.MethodPost, fmt.Sprintf("/api/sessions/%d/submit", startOut.SessionID), nil)
				return
			}

			// Normal / Stress flow
			if cfg.FetchMedia {
				if len(startOut.MediaManifest) > 0 {
					for _, m := range startOut.MediaManifest {
						if m.Name != "" {
							_, _, _ = doReq(hc, "media", http.MethodGet, "/media/"+m.Name, nil)
						}
					}
				} else {
					for _, q := range startOut.Questions {
						if q.Media != "" {
							_, _, _ = doReq(hc, "media", http.MethodGet, "/media/"+q.Media, nil)
						}
					}
				}
			}

			thinkMin, thinkMax := 3.0, 7.0
			if cfg.Stress {
				thinkMin, thinkMax = 0.6, 1.5
			}
			lastHB := time.Now()
			seqByQ := make(map[int64]int64, len(startOut.Questions))
			for _, q := range startOut.Questions {
				waitSec := thinkMin + rng.Float64()*(thinkMax-thinkMin)
				time.Sleep(time.Duration(waitSec * float64(time.Second)))

				seqByQ[q.ID]++
				jaw := choices[rng.Intn(len(choices))]
				if q.Tipe == "esai" {
					jaw = fmt.Sprintf("Jawaban esai uji untuk soal %d oleh %s.", q.ID, card.NIS)
				}
				ansBody, _ := json.Marshal(map[string]any{
					"answers": []map[string]any{{"question_id": q.ID, "jawaban": jaw, "seq": seqByQ[q.ID]}},
				})
				_, _, _ = doReq(hc, "save_answer", http.MethodPut, fmt.Sprintf("/api/sessions/%d/answers", startOut.SessionID), ansBody)

				if time.Since(lastHB) >= 25*time.Second {
					_, _, _ = doReq(hc, "heartbeat", http.MethodPost, fmt.Sprintf("/api/sessions/%d/heartbeat", startOut.SessionID), nil)
					lastHB = time.Now()
				}
			}

			_, _, _ = doReq(hc, "submit", http.MethodPost, fmt.Sprintf("/api/sessions/%d/submit", startOut.SessionID), nil)
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(startWall).Round(time.Millisecond)

	fmt.Printf("\n=== RINGKASAN SISI KLIEN (durasi=%s) ===\n", elapsed)
	fmt.Printf("Total requests : %d\n", totalReqs.Load())
	fmt.Printf("Total retries  : %d\n", totalRetries.Load())
	fmt.Printf("Total giveups  : %d\n", totalGiveups.Load())
	fmt.Printf("Final failures : %d\n", totalFailed.Load())

	printEndpointTable("SISI KLIEN", clientMetrics.EndpointsSnapshot())
	printServerStats(cfg.BaseURL)

	if totalGiveups.Load() > 0 || totalFailed.Load() > 0 {
		os.Exit(1)
	}
}

func printEndpointTable(title string, eps map[string]metrics.EndpointSnapshot) {
	fmt.Printf("\n--- Histogram %s ---\n", title)
	fmt.Printf("%-14s %8s %6s %9s %9s %9s %9s %10s %10s\n", "Endpoint", "Count", "5xx", "p50(ms)", "p95(ms)", "p99(ms)", "max(ms)", "qwait95", "commit95")
	keys := make([]string, 0, len(eps))
	for k := range eps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h := eps[k]
		if h.Count == 0 {
			continue
		}
		qw, cm := "-", "-"
		if h.WriterQueueWait != nil {
			qw = fmt.Sprintf("%.2fms", h.WriterQueueWait.P95Ms)
		}
		if h.WriterCommit != nil {
			cm = fmt.Sprintf("%.2fms", h.WriterCommit.P95Ms)
		}
		fmt.Printf("%-14s %8d %6d %9.2f %9.2f %9.2f %9.2f %10s %10s\n", k, h.Count, h.Errors, h.P50Ms, h.P95Ms, h.P99Ms, h.MaxMs, qw, cm)
	}
}

func resetServerStats(baseURL, secret string) {
	req, err := http.NewRequest(http.MethodPost, baseURL+"/debug/stats/reset", nil)
	if err != nil {
		return
	}
	if secret != "" {
		req.Header.Set("X-Debug-Secret", secret)
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}

func printServerStats(baseURL string) {
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(baseURL + "/debug/stats")
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var body struct {
		SQLiteSync string `json:"sqlite_sync"`
		Writer     struct {
			MaxQueueLen  int64                     `json:"max_queue_len"`
			AvgBatchSize float64                   `json:"avg_batch_size"`
			TotalBatches int64                     `json:"total_batches"`
			TotalOps     int64                     `json:"total_ops"`
			QueueWait    metrics.HistogramSnapshot `json:"queue_wait"`
			CommitDur    metrics.HistogramSnapshot `json:"commit_duration"`
		} `json:"writer"`
		Endpoints map[string]metrics.EndpointSnapshot `json:"endpoints"`
		Memory    struct {
			SysMB      float64 `json:"sys_mb"`
			AllocMB    float64 `json:"alloc_mb"`
			Goroutines int     `json:"goroutines"`
		} `json:"memory"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return
	}
	printEndpointTable("SISI SERVER (/debug/stats)", body.Endpoints)
	fmt.Printf("\n--- Writer & Memori Server (sync=%s) ---\n", body.SQLiteSync)
	fmt.Printf("Writer ops=%d batches=%d avg_batch=%.1f max_queue=%d\n",
		body.Writer.TotalOps, body.Writer.TotalBatches, body.Writer.AvgBatchSize, body.Writer.MaxQueueLen)
	fmt.Printf("Queue wait  : p50=%.2fms p95=%.2fms p99=%.2fms max=%.2fms\n",
		body.Writer.QueueWait.P50Ms, body.Writer.QueueWait.P95Ms, body.Writer.QueueWait.P99Ms, body.Writer.QueueWait.MaxMs)
	fmt.Printf("Commit dur  : p50=%.2fms p95=%.2fms p99=%.2fms max=%.2fms\n",
		body.Writer.CommitDur.P50Ms, body.Writer.CommitDur.P95Ms, body.Writer.CommitDur.P99Ms, body.Writer.CommitDur.MaxMs)
	fmt.Printf("Server Mem  : sys=%.1fMB alloc=%.1fMB goroutines=%d\n",
		body.Memory.SysMB, body.Memory.AllocMB, body.Memory.Goroutines)
}

func loadCards(path string) ([]studentCard, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	var cards []studentCard
	for i, row := range rows {
		if i == 0 && len(row) >= 3 && strings.EqualFold(strings.TrimSpace(row[0]), "nis") {
			continue
		}
		if len(row) >= 3 {
			cards = append(cards, studentCard{
				NIS: strings.TrimSpace(row[0]),
				PIN: strings.TrimSpace(row[2]),
			})
		}
	}
	if len(cards) == 0 {
		return nil, errors.New("tidak ada data murid di CSV")
	}
	return cards, nil
}
