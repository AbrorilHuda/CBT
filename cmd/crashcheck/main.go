package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"
)

type ackRecord struct {
	SessionID  int64  `json:"session_id"`
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
	QSeq       int64  `json:"q_seq"`
	Seq        int64  `json:"seq"`
}

type answerKey struct {
	SessionID  int64
	QuestionID int64
}

func main() {
	mode := flag.String("mode", "auto", "mode: auto (spawn+load+kill+restart+verify) | load | verify")
	serverBin := flag.String("server-bin", "./cat-server.exe", "path to server binary (used in auto mode)")
	addr := flag.String("addr", "127.0.0.1:8089", "server listen address (auto mode)")
	baseURL := flag.String("base-url", "", "server base URL (load mode; defaults to http://<addr>)")
	dbPath := flag.String("db", "cat.db", "SQLite database path")
	mediaDir := flag.String("media", "media", "media directory path")
	syncMode := flag.String("sync", "full", "SQLite synchronous mode: full|normal (auto mode)")
	tokenFlag := flag.String("token", "", "exam token (if empty, read automatically from DB)")
	csvPath := flag.String("csv", "kartu_ujian.csv", "path to kartu_ujian.csv containing student NIS and PIN")
	clients := flag.Int("clients", 200, "number of virtual clients")
	killAfter := flag.Duration("kill-after", 4*time.Second, "duration of active load before force-killing server (auto mode)")
	logPath := flag.String("log", "crashcheck-ack.jsonl", "local file to record acknowledged answers")
	flag.Parse()

	if *baseURL == "" {
		*baseURL = "http://" + strings.TrimPrefix(*addr, "http://")
	}

	switch strings.ToLower(*mode) {
	case "verify":
		if err := runVerify(*dbPath, *logPath); err != nil {
			fmt.Fprintf(os.Stderr, "VERIFY GAGAL: %v\n", err)
			os.Exit(1)
		}
	case "load":
		pins, err := readPinsFromCSV(*csvPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gagal membaca kartu ujian %s: %v\n", *csvPath, err)
			os.Exit(1)
		}
		token := *tokenFlag
		if token == "" {
			token, err = readTokenFromDB(*dbPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "gagal membaca token dari db: %v\n", err)
				os.Exit(1)
			}
		}
		if err := runLoad(context.Background(), *baseURL, token, pins, *clients, *logPath, nil); err != nil {
			fmt.Fprintf(os.Stderr, "load error: %v\n", err)
			os.Exit(1)
		}
	case "auto":
		pins, err := readPinsFromCSV(*csvPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gagal membaca kartu ujian %s: %v\n", *csvPath, err)
			os.Exit(1)
		}
		token := *tokenFlag
		if token == "" {
			token, err = readTokenFromDB(*dbPath)
			if err != nil {
				fmt.Fprintf(os.Stderr, "gagal membaca token dari db: %v\n", err)
				os.Exit(1)
			}
		}
		if err := runAuto(*serverBin, *addr, *baseURL, *dbPath, *mediaDir, *syncMode, token, pins, *clients, *killAfter, *logPath); err != nil {
			fmt.Fprintf(os.Stderr, "CRASHCHECK GAGAL: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "mode tidak dikenal: %s (gunakan auto|load|verify)\n", *mode)
		os.Exit(2)
	}
}

func runAuto(serverBin, addr, baseURL, dbPath, mediaDir, syncMode, token string, pins map[string]string, clients int, killAfter time.Duration, logPath string) error {
	fmt.Printf("=== CRASHCHECK AUTO (sync=%s, clients=%d, kill_after=%s) ===\n", syncMode, clients, killAfter)

	// 1. Start server process
	srvCmd := exec.Command(serverBin, "-addr", addr, "-db", dbPath, "-media", mediaDir, "-sync", syncMode, "-log-level", "error")
	if err := srvCmd.Start(); err != nil {
		return fmt.Errorf("start server %s: %w", serverBin, err)
	}
	if err := waitHealthy(baseURL, 10*time.Second); err != nil {
		_ = srvCmd.Process.Kill()
		return fmt.Errorf("server failed healthz: %w", err)
	}
	fmt.Printf("[1/4] Server berjalan (PID=%d, sync=%s)\n", srvCmd.Process.Pid, syncMode)

	// 2. Run virtual clients and force-kill server mid-load
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	readyCh := make(chan struct{})
	loadDone := make(chan error, 1)
	go func() {
		loadDone <- runLoad(ctx, baseURL, token, pins, clients, logPath, readyCh)
	}()

	// Wait until clients are actively sending writes (or timeout after 10s)
	select {
	case <-readyCh:
	case <-time.After(10 * time.Second):
	}

	fmt.Printf("[2/4] Beban berjalan (%d klien); akan mematikan paksa server dalam %s...\n", clients, killAfter)
	time.Sleep(killAfter)

	// Force kill (SIGKILL on Unix / TerminateProcess = taskkill /F on Windows)
	if err := srvCmd.Process.Kill(); err != nil {
		cancel()
		return fmt.Errorf("force kill server: %w", err)
	}
	_ = srvCmd.Wait()
	fmt.Printf("[3/4] Server dimatikan paksa (PID=%d). Menghentikan klien...\n", srvCmd.Process.Pid)

	cancel()
	<-loadDone

	// 3. Restart server to trigger SQLite WAL recovery
	srvCmd2 := exec.Command(serverBin, "-addr", addr, "-db", dbPath, "-media", mediaDir, "-sync", syncMode, "-log-level", "error")
	if err := srvCmd2.Start(); err != nil {
		return fmt.Errorf("restart server: %w", err)
	}
	if err := waitHealthy(baseURL, 10*time.Second); err != nil {
		_ = srvCmd2.Process.Kill()
		return fmt.Errorf("restarted server failed healthz: %w", err)
	}
	fmt.Printf("[4/4] Server menyala ulang (PID=%d). Menjalankan verifikasi log ack vs SQLite...\n", srvCmd2.Process.Pid)

	// Verify while server is up (read-only), then stop restarted server
	verifyErr := runVerify(dbPath, logPath)
	_ = srvCmd2.Process.Kill()
	_ = srvCmd2.Wait()
	return verifyErr
}

func runLoad(ctx context.Context, baseURL, token string, pins map[string]string, clients int, logPath string, readyCh chan struct{}) error {
	f, err := os.Create(logPath)
	if err != nil {
		return fmt.Errorf("create ack log %s: %w", logPath, err)
	}
	defer f.Close()

	var (
		logMu      sync.Mutex
		seq        atomic.Int64
		totalAcked atomic.Int64
		totalErrs  atomic.Int64
		started    atomic.Int64
		readyOnce  sync.Once
	)

	recordAck := func(rec ackRecord) error {
		rec.Seq = seq.Add(1)
		b, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		b = append(b, '\n')
		logMu.Lock()
		_, wErr := f.Write(b)
		if wErr == nil {
			wErr = f.Sync()
		}
		logMu.Unlock()
		return wErr
	}

	choices := []string{"A", "B", "C", "D", "E"}
	transport := &http.Transport{
		MaxIdleConns:        clients * 2,
		MaxIdleConnsPerHost: clients * 2,
		IdleConnTimeout:     30 * time.Second,
	}
	defer transport.CloseIdleConnections()

	var wg sync.WaitGroup
	for i := 1; i <= clients; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			jar, _ := cookiejar.New(nil)
			client := &http.Client{
				Jar:       jar,
				Transport: transport,
				Timeout:   5 * time.Second,
			}

			nis := fmt.Sprintf("NIS%04d", idx)
			pin := pins[nis]
			// Login
			loginBody, _ := json.Marshal(map[string]string{
				"nis":         nis,
				"pin":         pin,
				"token_ujian": token,
				"device_id":   fmt.Sprintf("crashcheck-dev-%04d", idx),
			})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/login", bytes.NewReader(loginBody))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-CAT-Client", "cat-crashcheck")
			resp, err := client.Do(req)
			if err != nil {
				totalErrs.Add(1)
				return
			}
			var loginOut struct {
				ExamID int64 `json:"exam_id"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&loginOut)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || loginOut.ExamID == 0 {
				totalErrs.Add(1)
				return
			}

			// Start
			startReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/exams/%d/start", baseURL, loginOut.ExamID), nil)
			startReq.Header.Set("X-CAT-Client", "cat-crashcheck")
			startResp, err := client.Do(startReq)
			if err != nil {
				totalErrs.Add(1)
				return
			}
			var startOut struct {
				SessionID int64 `json:"session_id"`
				Questions []struct {
					ID int64 `json:"id"`
				} `json:"questions"`
			}
			_ = json.NewDecoder(startResp.Body).Decode(&startOut)
			_ = startResp.Body.Close()
			if startResp.StatusCode != http.StatusOK || startOut.SessionID == 0 || len(startOut.Questions) == 0 {
				totalErrs.Add(1)
				return
			}

			// Ready: paket soal diterima -> timer ujian dimulai oleh server (tanpa ini simpan jawaban ditolak).
			readyReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/sessions/%d/ready", baseURL, startOut.SessionID), nil)
			readyReq.Header.Set("X-CAT-Client", "cat-crashcheck")
			readyResp, err := client.Do(readyReq)
			if err != nil {
				totalErrs.Add(1)
				return
			}
			_ = readyResp.Body.Close()
			if readyResp.StatusCode != http.StatusOK {
				totalErrs.Add(1)
				return
			}

			if started.Add(1) >= int64(clients/2) && readyCh != nil {
				readyOnce.Do(func() { close(readyCh) })
			}

			// Continuously save answers until ctx canceled or server dies
			step := 0
			qSeq := make(map[int64]int64, len(startOut.Questions))
			for {
				if ctx.Err() != nil {
					return
				}
				q := startOut.Questions[step%len(startOut.Questions)]
				jaw := choices[(idx+step)%len(choices)]
				step++
				qSeq[q.ID]++

				payload, _ := json.Marshal(map[string]any{
					"answers": []map[string]any{
						{"question_id": q.ID, "jawaban": jaw, "seq": qSeq[q.ID]},
					},
				})
				putReq, _ := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/api/sessions/%d/answers", baseURL, startOut.SessionID), bytes.NewReader(payload))
				putReq.Header.Set("Content-Type", "application/json")
				putReq.Header.Set("X-CAT-Client", "cat-crashcheck")
				putResp, err := client.Do(putReq)
				if err != nil {
					totalErrs.Add(1)
					return
				}
				_ = putResp.Body.Close()

				if putResp.StatusCode == http.StatusOK {
					if err := recordAck(ackRecord{
						SessionID:  startOut.SessionID,
						QuestionID: q.ID,
						Jawaban:    jaw,
						QSeq:       qSeq[q.ID],
					}); err != nil {
						totalErrs.Add(1)
						return
					}
					totalAcked.Add(1)
				} else {
					totalErrs.Add(1)
					return
				}

				select {
				case <-ctx.Done():
					return
				case <-time.After(30 * time.Millisecond):
				}
			}
		}(i)
	}

	wg.Wait()
	fmt.Printf("Ringkasan beban: total_ack=%d, error_setelah_kill_atau_jaringan=%d, log=%s\n",
		totalAcked.Load(), totalErrs.Load(), logPath)
	return nil
}

func runVerify(dbPath, logPath string) error {
	f, err := os.Open(logPath)
	if err != nil {
		return fmt.Errorf("open ack log: %w", err)
	}
	defer f.Close()

	type expectedAns struct {
		jawaban string
		qSeq    int64
	}
	expected := make(map[answerKey]expectedAns)
	totalEvents := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var rec ackRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return fmt.Errorf("parse ack line: %w", err)
		}
		expected[answerKey{SessionID: rec.SessionID, QuestionID: rec.QuestionID}] = expectedAns{
			jawaban: rec.Jawaban,
			qSeq:    rec.QSeq,
		}
		totalEvents++
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan ack log: %w", err)
	}
	if totalEvents == 0 {
		return errors.New("log ack kosong (0 jawaban terkonfirmasi)")
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return fmt.Errorf("open sqlite db: %w", err)
	}
	defer db.Close()

	actual := make(map[answerKey]expectedAns, len(expected))
	rows, err := db.Query(`SELECT session_id, question_id, jawaban, seq FROM answers`)
	if err != nil {
		return fmt.Errorf("query answers: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sid, qid, qseq int64
		var jaw string
		if err := rows.Scan(&sid, &qid, &jaw, &qseq); err != nil {
			return err
		}
		actual[answerKey{SessionID: sid, QuestionID: qid}] = expectedAns{jawaban: jaw, qSeq: qseq}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	missing := 0
	mismatched := 0
	inFlightNewer := 0
	for k, want := range expected {
		got, ok := actual[k]
		if !ok {
			missing++
			continue
		}
		if want.qSeq > 0 {
			if got.qSeq < want.qSeq {
				mismatched++
			} else if got.qSeq == want.qSeq && got.jawaban != want.jawaban {
				mismatched++
			} else if got.qSeq > want.qSeq {
				// Newer write committed right before kill, before HTTP 200 reached client.
				inFlightNewer++
			}
		} else if got.jawaban != want.jawaban {
			mismatched++
		}
	}

	fmt.Printf("=== HASIL VERIFIKASI CRASHCHECK ===\n")
	fmt.Printf("Total event ack dicatat : %d\n", totalEvents)
	fmt.Printf("Pasangan (sesi,soal)    : %d\n", len(expected))
	fmt.Printf("Jawaban hilang (target 0): %d\n", missing)
	fmt.Printf("Jawaban tidak cocok     : %d\n", mismatched)
	if inFlightNewer > 0 {
		fmt.Printf("Tulis in-flight lebih baru (seq>ack): %d (sah, COMMIT selesai sebelum kill)\n", inFlightNewer)
	}

	if missing > 0 || mismatched > 0 {
		return fmt.Errorf("ditemukan %d jawaban hilang dan %d jawaban tidak cocok", missing, mismatched)
	}
	fmt.Printf("STATUS: LULUS (0 jawaban terkonfirmasi yang hilang)\n")
	return nil
}

func waitHealthy(baseURL string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 1 * time.Second}
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timeout waiting for %s/healthz", baseURL)
}

func readTokenFromDB(dbPath string) (string, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var token string
	if err := db.QueryRow(`SELECT token FROM exams ORDER BY id ASC LIMIT 1`).Scan(&token); err != nil {
		return "", err
	}
	return token, nil
}

func readPinsFromCSV(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	pins := make(map[string]string, len(records))
	for i, row := range records {
		if i == 0 && len(row) >= 3 && strings.EqualFold(row[0], "nis") {
			continue
		}
		if len(row) >= 3 {
			pins[strings.TrimSpace(row[0])] = strings.TrimSpace(row[2])
		}
	}
	if len(pins) == 0 {
		return nil, errors.New("csv tidak berisi baris murid")
	}
	return pins, nil
}
