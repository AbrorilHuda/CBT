package httpapi

import (
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/store"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed gladi.html
var gladiHTML []byte

//go:embed gladi_dashboard.html
var gladiDashboardHTML []byte

const dashboardLoginHTML = `<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Login Proktor / Admin — Gladi CAT</title>
<style>body{font-family:system-ui,sans-serif;background:#f3f4f6;display:flex;justify-content:center;padding:32px}
.card{background:#fff;padding:24px;border-radius:12px;width:100%;max-width:360px;box-shadow:0 2px 10px rgba(0,0,0,.08)}
input,button{width:100%;box-sizing:border-box;padding:10px;margin:8px 0;border-radius:8px;font-size:.95rem}
input{border:1px solid #d1d5db}button{border:0;background:#2563eb;color:#fff;font-weight:600;cursor:pointer}
.err{color:#b91c1c;font-size:.88rem;min-height:1.2em}</style></head>
<body><div class="card"><h2 style="margin-top:0">Login Proktor / Admin</h2>
<form id="f"><input id="nis" placeholder="Username (mis. admin)" required><input id="pw" type="password" placeholder="Password" required>
<div id="err" class="err"></div><button type="submit">Masuk Dashboard Gladi</button></form></div>
<script>document.getElementById('f').addEventListener('submit',async e=>{e.preventDefault();
const r=await fetch('/api/login',{method:'POST',headers:{'Content-Type':'application/json','X-CAT-Client':'proktor-dashboard'},
body:JSON.stringify({nis:nis.value,password:pw.value,device_id:'proktor-browser'})});
if(r.ok){location.reload();}else{const d=await r.json().catch(()=>({}));err.textContent=d.error||'Login gagal';}});</script></body></html>`

func (s *Server) registerGladiRoutes() {
	s.mux.Handle("GET /gladi", s.instrument("gladi_page", http.HandlerFunc(s.handleGladiPage)))
	s.mux.Handle("GET /api/gladi/pack", s.instrument("gladi_pack", http.HandlerFunc(s.handleGladiPack)))
	s.mux.Handle("PUT /api/gladi/answer", s.instrument("gladi_answer", http.HandlerFunc(s.handleGladiAnswer)))
	s.mux.Handle("POST /api/gladi/ready", s.instrument("gladi_ready", http.HandlerFunc(s.handleGladiReady)))
	s.mux.Handle("POST /api/gladi/heartbeat", s.instrument("gladi_heartbeat", http.HandlerFunc(s.handleGladiHeartbeat)))
	s.mux.Handle("POST /api/gladi/report", s.instrument("gladi_report", http.HandlerFunc(s.handleGladiReport)))

	s.mux.Handle("GET /gladi/dashboard", s.instrument("gladi_dashboard", s.requireAdminCIDR(http.HandlerFunc(s.handleGladiDashboard))))
	s.mux.Handle("GET /api/gladi/summary", s.instrument("gladi_summary", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleGladiSummary)))))
	s.mux.Handle("DELETE /api/gladi/reports", s.instrument("gladi_clear", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleGladiClear)))))
	s.mux.Handle("POST /api/proktor/gladi/config", s.instrument("gladi_config", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleGladiConfig)))))
	s.mux.Handle("GET /qr", s.instrument("qr", http.HandlerFunc(s.handleQR)))
}

func (s *Server) isGladiEnabled() bool {
	s.gladiMu.RLock()
	defer s.gladiMu.RUnlock()
	return s.gladiEnabled
}

func (s *Server) getGladiExamID() int64 {
	s.gladiMu.RLock()
	defer s.gladiMu.RUnlock()
	return s.gladiExamID
}

func (s *Server) setGladiConfig(enabled bool, examID int64) {
	s.gladiMu.Lock()
	s.gladiEnabled = enabled
	if examID > 0 {
		s.gladiExamID = examID
	}
	s.gladiMu.Unlock()
}

func (s *Server) handleGladiPage(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif (jalankan server dengan -gladi atau aktifkan dari dashboard proktor)")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(gladiHTML)
}

func (s *Server) handleGladiPack(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif")
		return
	}
	wantGz := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	payload, isGz, err := s.examSvc.GetGladiPackEncoded(r.Context(), s.getGladiExamID(), wantGz)
	if err != nil {
		if errors.Is(err, exam.ErrExamNotFound) {
			writeErrorCode(w, http.StatusNotFound, "exam_not_found", "belum ada ujian untuk gladi")
			return
		}
		s.logger.Error("gladi pack failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if isGz {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

type gladiAnswerReq struct {
	DeviceID   string `json:"device_id"`
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
}

func (s *Server) handleGladiAnswer(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif")
		return
	}
	var req gladiAnswerReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	// Exercise the real single-goroutine SQLite batch writer so gladi reflects real write latency.
	if err := s.store.SetSetting(r.Context(), "gladi_last_ping", fmt.Sprintf("%s:%d:%d", req.DeviceID, req.QuestionID, time.Now().Unix())); err != nil {
		s.logger.Error("gladi answer write failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": 1, "server_time": time.Now().Unix()})
}

// handleGladiReady mimics the real "paket siap" step (POST /api/sessions/{id}/ready) without creating a session.
func (s *Server) handleGladiReady(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif")
		return
	}
	dur, err := s.examSvc.GladiDurasiDetik(r.Context(), s.getGladiExamID())
	if err != nil {
		if errors.Is(err, exam.ErrExamNotFound) {
			writeErrorCode(w, http.StatusNotFound, "exam_not_found", "belum ada ujian untuk gladi")
			return
		}
		s.logger.Error("gladi ready failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "berjalan",
		"durasi_detik":      dur,
		"remaining_seconds": dur,
		"server_time":       time.Now().Unix(),
	})
}

type gladiHeartbeatReq struct {
	DeviceID string `json:"device_id"`
}

func (s *Server) handleGladiHeartbeat(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif")
		return
	}
	var req gladiHeartbeatReq
	_ = decodeJSON(r, &req)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_time": time.Now().Unix()})
}

type gladiReportReq struct {
	DeviceID      string  `json:"device_id"`
	UserAgent     string  `json:"user_agent"`
	DownloadMs    float64 `json:"download_ms"`
	DownloadBytes int64   `json:"download_bytes"`
	SaveP50Ms     float64 `json:"save_p50_ms"`
	SaveP95Ms     float64 `json:"save_p95_ms"`
	Retries       int     `json:"retries"`
	Failures      int     `json:"failures"`
}

func (s *Server) handleGladiReport(w http.ResponseWriter, r *http.Request) {
	if !s.isGladiEnabled() {
		writeErrorCode(w, http.StatusNotFound, "gladi_disabled", "mode gladi tidak aktif")
		return
	}
	var req gladiReportReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if strings.TrimSpace(req.DeviceID) == "" {
		writeError(w, http.StatusBadRequest, "device_id is required")
		return
	}
	ua := req.UserAgent
	if ua == "" {
		ua = r.UserAgent()
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	rep := store.GladiReport{
		DeviceID:      req.DeviceID,
		UserAgent:     ua,
		DownloadMs:    req.DownloadMs,
		DownloadBytes: req.DownloadBytes,
		SaveP50Ms:     req.SaveP50Ms,
		SaveP95Ms:     req.SaveP95Ms,
		Retries:       req.Retries,
		Failures:      req.Failures,
		CreatedAt:     time.Now().Unix(),
	}
	if err := s.store.InsertGladiReport(r.Context(), rep); err != nil {
		s.logger.Error("insert gladi report failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recorded": true})
}

func (s *Server) handleGladiDashboard(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(dashboardLoginHTML))
		return
	}
	user, _, err := s.authSvc.Authenticate(r.Context(), cookie.Value)
	if err != nil || !auth.IsProktorOrAdmin(user.Role) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(dashboardLoginHTML))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(gladiDashboardHTML)
}

func (s *Server) handleGladiSummary(w http.ResponseWriter, r *http.Request) {
	reports, err := s.store.ListGladiReports(r.Context())
	if err != nil {
		s.logger.Error("list gladi reports failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	uniqueDevices := make(map[string]struct{}, len(reports))
	dlTimes := make([]float64, 0, len(reports))
	var maxDl float64
	var totalRetries, totalFailures int
	for _, rep := range reports {
		uniqueDevices[rep.DeviceID] = struct{}{}
		dlTimes = append(dlTimes, rep.DownloadMs)
		if rep.DownloadMs > maxDl {
			maxDl = rep.DownloadMs
		}
		totalRetries += rep.Retries
		totalFailures += rep.Failures
	}

	p50 := calcPercentile(dlTimes, 0.50)
	p95 := calcPercentile(dlTimes, 0.95)
	greenMaxMs := s.gladiGreenSec * 1000
	yellowMaxMs := s.gladiYellowSec * 1000

	light := "gray"
	if len(reports) > 0 {
		switch {
		case p95 < greenMaxMs && totalFailures == 0:
			light = "green"
		case p95 < yellowMaxMs && totalFailures <= maxInt(1, len(reports)/20):
			light = "yellow"
		default:
			light = "red"
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"gladi_enabled":   s.isGladiEnabled(),
		"exam_id":         s.getGladiExamID(),
		"device_count":    len(uniqueDevices),
		"report_count":    len(reports),
		"download_p50_ms": p50,
		"download_p95_ms": p95,
		"download_max_ms": math.Round(maxDl*100) / 100,
		"total_retries":   totalRetries,
		"total_failures":  totalFailures,
		"traffic_light":   light,
		"thresholds": map[string]float64{
			"green_max_sec":  s.gladiGreenSec,
			"yellow_max_sec": s.gladiYellowSec,
		},
		"reports": reports,
	})
}

func (s *Server) handleGladiClear(w http.ResponseWriter, r *http.Request) {
	deleted, err := s.store.ClearGladiReports(r.Context())
	if err != nil {
		s.logger.Error("clear gladi reports failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted})
}

type gladiConfigReq struct {
	Enabled bool  `json:"enabled"`
	ExamID  int64 `json:"exam_id"`
}

func (s *Server) handleGladiConfig(w http.ResponseWriter, r *http.Request) {
	var req gladiConfigReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	s.setGladiConfig(req.Enabled, req.ExamID)
	writeJSON(w, http.StatusOK, map[string]any{
		"gladi_enabled": s.isGladiEnabled(),
		"exam_id":       s.getGladiExamID(),
	})
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	targetURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if targetURL == "" {
		host := r.Host
		if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") || strings.HasPrefix(host, "[::1]") {
			if ips := DetectLANIPs(); len(ips) > 0 {
				_, port, err := net.SplitHostPort(host)
				if err == nil && port != "" {
					host = net.JoinHostPort(ips[0], port)
				} else {
					host = ips[0]
				}
			}
		}
		targetURL = fmt.Sprintf("http://%s/gladi", host)
	}
	png, err := qrcode.Encode(targetURL, qrcode.Medium, 256)
	if err != nil {
		s.logger.Error("qr encode failed", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to generate qr")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

// DetectLANIPs returns all non-loopback IPv4 addresses on active network interfaces.
func DetectLANIPs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				ips = append(ips, v4.String())
			}
		}
	}
	sort.Strings(ips)
	return ips
}

func calcPercentile(values []float64, q float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	idx := int(math.Ceil(float64(len(cp))*q)) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return math.Round(cp[idx]*100) / 100
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
