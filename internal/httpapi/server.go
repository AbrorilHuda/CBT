package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/metrics"
	"cat-aida/internal/store"
	"cat-aida/internal/web"
)

type ctxKey int

const (
	ctxUserKey ctxKey = iota
	ctxAuthSessionKey
)

type Server struct {
	authSvc        *auth.Service
	examSvc        *exam.Service
	store          *store.Store
	metrics        *metrics.Registry
	rateLimiter    *auth.LoginRateLimiter
	mediaDir       string
	debugSecret    string
	devProxyURL    string
	webHandler     http.Handler
	adminCIDRs     *CIDRAllowlist
	backupDir      string
	backupKeep     int
	disableCSRF    bool
	gladiMu        sync.RWMutex
	gladiEnabled   bool
	gladiExamID    int64
	gladiGreenSec  float64
	gladiYellowSec float64
	logger         *slog.Logger
	mux            *http.ServeMux
}

type ServerOptions struct {
	MediaDir       string
	DebugSecret    string
	DevProxyURL    string
	AdminCIDRs     *CIDRAllowlist
	BackupDir      string
	BackupKeep     int
	DisableCSRF    bool
	GladiEnabled   bool
	GladiExamID    int64
	GladiGreenSec  float64
	GladiYellowSec float64
	Metrics        *metrics.Registry
	RateLimiter    *auth.LoginRateLimiter
	Logger         *slog.Logger
}

func NewServer(st *store.Store, authSvc *auth.Service, examSvc *exam.Service, opts ServerOptions) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	reg := opts.Metrics
	if reg == nil {
		reg = metrics.NewRegistry()
	}
	rl := opts.RateLimiter
	if rl == nil {
		rl = auth.NewLoginRateLimiter(5, 60*time.Second)
	}
	greenSec := opts.GladiGreenSec
	if greenSec <= 0 {
		greenSec = 15
	}
	yellowSec := opts.GladiYellowSec
	if yellowSec <= 0 {
		yellowSec = 40
	}
	wh, err := web.NewHandler(nil, opts.DevProxyURL)
	if err != nil {
		logger.Error("init web handler failed, falling back to embedded dist", "err", err)
		wh, _ = web.NewHandler(nil, "")
	}
	adminCIDRs := opts.AdminCIDRs
	if adminCIDRs == nil {
		adminCIDRs, _ = ParseAdminCIDRs("")
	}
	backupDir := opts.BackupDir
	if backupDir == "" {
		backupDir = store.DefaultBackupDir
	}
	backupKeep := opts.BackupKeep
	if backupKeep <= 0 {
		backupKeep = store.DefaultBackupKeep
	}
	if examSvc != nil && opts.MediaDir != "" {
		examSvc.SetMediaDir(opts.MediaDir)
	}
	s := &Server{
		authSvc:        authSvc,
		examSvc:        examSvc,
		store:          st,
		metrics:        reg,
		rateLimiter:    rl,
		mediaDir:       opts.MediaDir,
		debugSecret:    opts.DebugSecret,
		devProxyURL:    opts.DevProxyURL,
		webHandler:     wh,
		adminCIDRs:     adminCIDRs,
		backupDir:      backupDir,
		backupKeep:     backupKeep,
		disableCSRF:    opts.DisableCSRF,
		gladiEnabled:   opts.GladiEnabled,
		gladiExamID:    opts.GladiExamID,
		gladiGreenSec:  greenSec,
		gladiYellowSec: yellowSec,
		logger:         logger,
		mux:            http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) Metrics() *metrics.Registry {
	return s.metrics
}

func (s *Server) Handler() http.Handler {
	return s.withLogging(withGzip(s.withCSRFProtection(s.mux)))
}

func (s *Server) registerRoutes() {
	s.mux.Handle("GET /healthz", s.instrument("healthz", http.HandlerFunc(s.handleHealthz)))
	s.mux.Handle("GET /debug/stats", s.instrument("debug_stats", http.HandlerFunc(s.handleDebugStats)))
	s.mux.Handle("POST /debug/stats/reset", s.instrument("debug_stats_reset", http.HandlerFunc(s.handleDebugStatsReset)))
	s.mux.Handle("POST /api/login", s.instrument("login", http.HandlerFunc(s.handleLogin)))
	s.mux.Handle("GET /api/me", s.instrument("me", s.requireAuth(http.HandlerFunc(s.handleMe))))
	s.mux.Handle("POST /api/logout", s.instrument("logout", s.requireAuth(http.HandlerFunc(s.handleLogout))))
	s.mux.Handle("POST /api/exams/join", s.instrument("join_exam", s.requireStudent(http.HandlerFunc(s.handleJoinExamByToken))))
	s.mux.Handle("POST /api/exams/leave", s.instrument("leave_exam", s.requireStudent(http.HandlerFunc(s.handleLeaveExamToStandby))))
	s.mux.Handle("POST /api/exams/{id}/start", s.instrument("start", s.requireStudent(http.HandlerFunc(s.handleStartExam))))
	s.mux.Handle("PUT /api/sessions/{id}/answers", s.instrument("save_answer", s.requireStudent(http.HandlerFunc(s.handleSaveAnswers))))
	s.mux.Handle("POST /api/sessions/{id}/ready", s.instrument("ready", s.requireStudent(http.HandlerFunc(s.handleReady))))
	s.mux.Handle("POST /api/sessions/{id}/heartbeat", s.instrument("heartbeat", s.requireStudent(http.HandlerFunc(s.handleHeartbeat))))
	s.mux.Handle("POST /api/sessions/{id}/violation", s.instrument("violation", s.requireStudent(http.HandlerFunc(s.handleRecordViolation))))
	s.mux.Handle("POST /api/sessions/{id}/submit", s.instrument("submit", s.requireStudent(http.HandlerFunc(s.handleSubmitExam))))
	s.mux.Handle("POST /api/proktor/users/{id}/release", s.instrument("proktor_release", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleProktorRelease)))))
	s.mux.Handle("POST /api/proktor/sessions/{id}/unlock", s.instrument("proktor_unlock", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleProktorUnlockSession)))))
	s.mux.Handle("POST /api/proktor/exams/{id}/token", s.instrument("proktor_exam_token", s.requireAdminCIDR(s.requireProktor(http.HandlerFunc(s.handleProktorExamToken)))))
	s.mux.Handle("POST /api/admin/backup", s.instrument("admin_backup", s.requireAdminCIDR(s.requireAdmin(http.HandlerFunc(s.handleAdminBackup)))))
	s.mux.Handle("GET /api/admin/backups", s.instrument("admin_backups", s.requireAdminCIDR(s.requireAdmin(http.HandlerFunc(s.handleAdminListBackups)))))
	s.mux.Handle("GET /api/admin/backups/{filename}/download", s.instrument("admin_backup_download", s.requireAdminCIDR(s.requireAdmin(http.HandlerFunc(s.handleAdminDownloadBackup)))))
	s.mux.Handle("POST /api/admin/backups/{filename}/restore", s.instrument("admin_backup_restore", s.requireAdminCIDR(s.requireAdmin(http.HandlerFunc(s.handleAdminRestoreBackup)))))
	s.mux.Handle("POST /api/admin/restore/upload", s.instrument("admin_restore_upload", s.requireAdminCIDR(s.requireAdmin(http.HandlerFunc(s.handleAdminRestoreUpload)))))
	s.mux.Handle("GET /setup", s.instrument("setup_page", s.requireAdminCIDR(http.HandlerFunc(s.handleSetupPage))))
	s.mux.Handle("GET /api/setup/status", s.instrument("setup_status", s.requireAdminCIDR(http.HandlerFunc(s.handleSetupStatus))))
	s.mux.Handle("POST /api/setup", s.instrument("setup_create", s.requireAdminCIDR(http.HandlerFunc(s.handleSetupCreateAdmin))))
	s.registerPanelRoutes()
	s.registerGladiRoutes()

	if s.mediaDir != "" {
		fs := http.StripPrefix("/media/", http.FileServer(http.Dir(s.mediaDir)))
		s.mux.Handle("GET /media/", s.instrument("media", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
			fs.ServeHTTP(w, r)
		})))
	}

	if s.webHandler != nil {
		// Return 404 JSON for unknown /api/* paths instead of falling back to SPA HTML.
		s.mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "endpoint not found")
		}))
		s.mux.Handle("/panel", s.requireAdminCIDR(s.webHandler))
		s.mux.Handle("/panel/", s.requireAdminCIDR(s.webHandler))
		s.mux.Handle("/", s.webHandler)
	}
}

func (s *Server) instrument(endpoint string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		s.metrics.IncInflight()
		defer s.metrics.DecInflight()

		r = r.WithContext(metrics.WithEndpoint(r.Context(), endpoint))
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.metrics.ObserveEndpointStatus(endpoint, time.Since(start), rec.status)
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().Unix(),
	})
}

func (s *Server) handleDebugStats(w http.ResponseWriter, r *http.Request) {
	waitingSessions, _ := s.store.CountSessionsByStatus(r.Context(), store.StatusMenungguSiap)
	activeSessions, err := s.store.CountActiveExamSessions(r.Context())
	if err != nil {
		s.logger.Error("count active sessions failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	writeJSON(w, http.StatusOK, map[string]any{
		"time":              time.Now().Unix(),
		"sqlite_sync":       s.store.SyncMode(),
		"active_sessions":   activeSessions,
		"waiting_sessions":  waitingSessions,
		"active_conns":      s.metrics.ActiveConns(),
		"inflight_requests": s.metrics.Inflight(),
		"writer":            s.store.WriterStats(),
		"endpoints":         s.metrics.EndpointsSnapshot(),
		"memory": map[string]any{
			"alloc_mb":      float64(ms.Alloc) / (1024 * 1024),
			"heap_inuse_mb": float64(ms.HeapInuse) / (1024 * 1024),
			"sys_mb":        float64(ms.Sys) / (1024 * 1024),
			"num_gc":        ms.NumGC,
			"goroutines":    runtime.NumGoroutine(),
		},
	})
}

func (s *Server) handleDebugStatsReset(w http.ResponseWriter, r *http.Request) {
	if !s.allowDebugReset(r) {
		writeError(w, http.StatusForbidden, "forbidden: loopback or valid X-Debug-Secret required")
		return
	}
	s.metrics.Reset()
	s.store.ResetWriterStats()
	writeJSON(w, http.StatusOK, map[string]any{"status": "reset"})
}

func (s *Server) allowDebugReset(r *http.Request) bool {
	if s.debugSecret != "" {
		provided := r.Header.Get("X-Debug-Secret")
		if len(provided) > 0 && subtle.ConstantTimeCompare([]byte(provided), []byte(s.debugSecret)) == 1 {
			return true
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

type loginRequest struct {
	NIS        string `json:"nis"`
	PIN        string `json:"pin"`
	TokenUjian string `json:"token_ujian"`
	Token      string `json:"token"`
	DeviceID   string `json:"device_id"`
	Password   string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}

	clientIP := remoteIP(r.RemoteAddr)
	nisKey := strings.TrimSpace(req.NIS)
	if blocked, retryAfter := s.rateLimiter.Check(nisKey, clientIP); blocked {
		secs := int(retryAfter.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"error":               "terlalu banyak percobaan login gagal, coba lagi nanti",
			"code":                "rate_limited",
			"retry_after_seconds": secs,
		})
		return
	}

	userAgent := r.UserAgent()
	var (
		res *auth.LoginResult
		err error
	)
	if req.Password != "" {
		res, err = s.authSvc.LoginAdmin(r.Context(), req.NIS, req.Password, req.DeviceID, userAgent)
	} else {
		tok := req.TokenUjian
		if tok == "" {
			tok = req.Token
		}
		res, err = s.authSvc.LoginStudent(r.Context(), req.NIS, req.PIN, tok, req.DeviceID, userAgent)
	}
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			s.rateLimiter.RecordFailure(nisKey, clientIP)
			writeErrorCode(w, http.StatusUnauthorized, "invalid_credentials", "nis, pin, atau token ujian salah")
			return
		}
		if errors.Is(err, auth.ErrNeedsRelease) {
			writeJSON(w, http.StatusConflict, map[string]string{
				"error": "sesi masih aktif di perangkat lain, hubungi proktor untuk release",
				"code":  "needs_release",
			})
			return
		}
		if errors.Is(err, store.ErrShiftNotOpen) {
			writeErrorCode(w, http.StatusForbidden, "shift_not_open", err.Error())
			return
		}
		if errors.Is(err, store.ErrExamNotOpen) {
			writeErrorCode(w, http.StatusForbidden, "exam_not_open", "jadwal ujian belum dibuka atau sudah berakhir")
			return
		}
		if errors.Is(err, auth.ErrExamTokenExpired) {
			writeErrorCode(w, http.StatusUnauthorized, "token_expired", "token ujian sudah kedaluwarsa, minta pengawas merilis token baru")
			return
		}
		if errors.Is(err, auth.ErrExamTokenClosed) {
			writeErrorCode(w, http.StatusUnauthorized, "token_closed", "pintu token ujian masih ditutup oleh pengawas")
			return
		}
		s.logger.Error("login failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	s.rateLimiter.RecordSuccess(nisKey)

	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    res.RawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	payload := map[string]any{
		"user": map[string]any{
			"id":    res.User.ID,
			"nis":   res.User.NIS,
			"nama":  res.User.Nama,
			"role":  res.User.Role,
			"kelas": res.User.Kelas,
			"sesi":  res.User.Sesi,
		},
	}
	if res.ExamID > 0 {
		payload["exam_id"] = res.ExamID
	}
	if res.Exam != nil {
		payload["exam"] = exam.ToExamInfo(res.Exam)
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	authSess := authSessionFromContext(r.Context())
	var examID int64
	if authSess != nil {
		examID = authSess.ExamID
	}
	examInfo, sessSummary, serverTime, err := s.examSvc.GetMeExamAndSession(r.Context(), examID, user.ID)
	if err != nil {
		s.logger.Error("get /api/me failed", "user_id", user.ID, "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	payload := map[string]any{
		"user": map[string]any{
			"id":    user.ID,
			"nis":   user.NIS,
			"nama":  user.Nama,
			"role":  user.Role,
			"kelas": user.Kelas,
			"sesi":  user.Sesi,
		},
		"server_time": serverTime,
	}
	if examID > 0 {
		payload["exam_id"] = examID
	}
	if examInfo != nil {
		payload["exam"] = examInfo
	}
	if sessSummary != nil {
		payload["session"] = sessSummary
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	authSess := authSessionFromContext(r.Context())
	if authSess != nil {
		if err := s.authSvc.Logout(r.Context(), authSess.TokenHash, user.ID); err != nil {
			s.logger.Error("logout failed", "user_id", user.ID, "err", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"logged_out": true})
}

type joinExamReq struct {
	TokenUjian string `json:"token_ujian"`
	Token      string `json:"token"`
}

func (s *Server) handleJoinExamByToken(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	authSess := authSessionFromContext(r.Context())
	if user == nil || authSess == nil {
		writeErrorCode(w, http.StatusUnauthorized, "unauthorized", "sesi tidak valid")
		return
	}
	var req joinExamReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	tok := req.TokenUjian
	if tok == "" {
		tok = req.Token
	}
	if strings.TrimSpace(tok) == "" {
		writeErrorCode(w, http.StatusBadRequest, "invalid_token", "token ujian wajib diisi")
		return
	}
	ex, err := s.authSvc.JoinExamByToken(r.Context(), authSess.TokenHash, user, tok)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeErrorCode(w, http.StatusUnauthorized, "invalid_token", "token ujian tidak ditemukan atau salah")
		case errors.Is(err, auth.ErrExamTokenExpired):
			writeErrorCode(w, http.StatusUnauthorized, "token_expired", "token ujian sudah kedaluwarsa, minta pengawas merilis token baru")
		case errors.Is(err, auth.ErrExamTokenClosed):
			writeErrorCode(w, http.StatusUnauthorized, "token_closed", "pintu token ujian masih ditutup oleh pengawas")
		case errors.Is(err, store.ErrShiftNotOpen):
			writeErrorCode(w, http.StatusForbidden, "shift_not_open", err.Error())
		case errors.Is(err, store.ErrExamNotOpen):
			writeErrorCode(w, http.StatusForbidden, "exam_not_open", "jadwal ujian belum dibuka atau sudah berakhir")
		default:
			s.logger.Error("join exam by token failed", "user_id", user.ID, "err", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	examInfo, sessSummary, serverTime, err := s.examSvc.GetMeExamAndSession(r.Context(), ex.ID, user.ID)
	if err != nil {
		s.logger.Error("get session after join failed", "user_id", user.ID, "exam_id", ex.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	payload := map[string]any{
		"exam_id":     ex.ID,
		"exam":        examInfo,
		"server_time": serverTime,
	}
	if sessSummary != nil {
		payload["session"] = sessSummary
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleLeaveExamToStandby(w http.ResponseWriter, r *http.Request) {
	authSess := authSessionFromContext(r.Context())
	if authSess == nil {
		writeErrorCode(w, http.StatusUnauthorized, "unauthorized", "sesi tidak valid")
		return
	}
	if err := s.authSvc.LeaveExamToStandby(r.Context(), authSess.TokenHash); err != nil {
		s.logger.Error("leave exam to standby failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"standby": true})
}

func (s *Server) handleProktorRelease(w http.ResponseWriter, r *http.Request) {
	userID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || userID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	removed, err := s.authSvc.ReleaseStudentSession(r.Context(), userID)
	if err != nil {
		s.logger.Error("proktor release failed", "user_id", userID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"released":         true,
		"user_id":          userID,
		"sessions_removed": removed,
	})
}

type examTokenRequest struct {
	Active     bool   `json:"active"`
	Token      string `json:"token"`
	TTLSeconds int64  `json:"ttl_seconds"`
}

func (s *Server) handleProktorExamToken(w http.ResponseWriter, r *http.Request) {
	examID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || examID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	var req examTokenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	finalToken, expiresAt, err := s.authSvc.SetExamTokenWithTTL(r.Context(), examID, req.Active, req.Token, req.TTLSeconds)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "exam not found")
			return
		}
		s.logger.Error("set exam token failed", "exam_id", examID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	s.examSvc.InvalidateExamCache(examID)
	var remSec int64
	if req.Active && expiresAt > 0 {
		if d := expiresAt - time.Now().Unix(); d > 0 {
			remSec = d
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"exam_id":                 examID,
		"token":                   finalToken,
		"token_active":            req.Active,
		"token_expires_at":        expiresAt,
		"token_remaining_seconds": remSec,
	})
}

func (s *Server) writeExamError(w http.ResponseWriter, err error, op string, attrs ...any) {
	switch {
	case errors.Is(err, exam.ErrExamNotFound):
		writeErrorCode(w, http.StatusNotFound, "exam_not_found", "ujian tidak ditemukan")
	case errors.Is(err, exam.ErrSessionNotFound):
		writeErrorCode(w, http.StatusNotFound, "session_not_found", "sesi tidak ditemukan")
	case errors.Is(err, exam.ErrForbidden):
		writeErrorCode(w, http.StatusForbidden, "forbidden", "sesi ini bukan milik Anda")
	case errors.Is(err, exam.ErrSessionClosed):
		writeErrorCode(w, http.StatusConflict, "session_closed", "sesi sudah selesai atau waktu habis")
	case errors.Is(err, exam.ErrSessionNotReady):
		writeErrorCode(w, http.StatusConflict, "session_not_ready", "sesi belum dimulai: panggil /ready setelah paket soal siap")
	case errors.Is(err, exam.ErrExamNotOpen):
		writeErrorCode(w, http.StatusForbidden, "exam_not_open", "ujian belum dibuka atau sudah ditutup")
	case errors.Is(err, store.ErrShiftNotOpen):
		writeErrorCode(w, http.StatusForbidden, "shift_not_open", err.Error())
	case errors.Is(err, exam.ErrAnswerTooLong):
		writeErrorCode(w, http.StatusBadRequest, "answer_too_long", "panjang jawaban melebihi batas maksimum")
	case errors.Is(err, exam.ErrInvalidSeq):
		writeErrorCode(w, http.StatusBadRequest, "invalid_seq", "seq jawaban wajib berupa bilangan bulat >= 1")
	case errors.Is(err, exam.ErrSessionLocked):
		writeErrorCode(w, http.StatusLocked, "session_locked", "layar ujian terkunci karena pelanggaran; panggil pengawas untuk membuka kunci")
	default:
		s.logger.Error(op+" failed", append(attrs, "err", err)...)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) handleStartExam(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	examID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid exam id")
		return
	}
	res, err := s.examSvc.StartExam(r.Context(), examID, user.ID)
	if err != nil {
		s.writeExamError(w, err, "start exam", "exam_id", examID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	res, err := s.examSvc.Ready(r.Context(), sessionID, user.ID)
	if err != nil {
		s.writeExamError(w, err, "ready", "session_id", sessionID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type saveAnswersRequest struct {
	Answers []store.AnswerInput `json:"answers"`
}

func (s *Server) handleSaveAnswers(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req saveAnswersRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(req.Answers) == 0 {
		writeError(w, http.StatusBadRequest, "answers must not be empty")
		return
	}
	res, err := s.examSvc.SaveAnswers(r.Context(), sessionID, user.ID, req.Answers)
	if err != nil {
		s.writeExamError(w, err, "save answers", "session_id", sessionID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	tokenHash := tokenHashFromContext(r.Context())
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	res, err := s.examSvc.Heartbeat(r.Context(), sessionID, user.ID, tokenHash)
	if err != nil {
		s.writeExamError(w, err, "heartbeat", "session_id", sessionID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type recordViolationRequest struct {
	Kind        string `json:"kind"`
	DurationSec int    `json:"duration_sec"`
	Detail      string `json:"detail"`
}

func (s *Server) handleRecordViolation(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req recordViolationRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	res, err := s.examSvc.RecordViolation(r.Context(), sessionID, user.ID, req.Kind, req.DurationSec, req.Detail)
	if err != nil {
		s.writeExamError(w, err, "record violation", "session_id", sessionID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleProktorUnlockSession(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	if err := s.store.UnlockSession(r.Context(), sessionID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "sesi ujian tidak ditemukan")
			return
		}
		s.logger.Error("proktor unlock session failed", "session_id", sessionID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unlocked": true, "session_id": sessionID})
}

type submitExamRequest struct {
	Answers []store.AnswerInput `json:"answers"`
}

func (s *Server) handleSubmitExam(w http.ResponseWriter, r *http.Request) {
	user := userFromContext(r.Context())
	sessionID, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid session id")
		return
	}
	var req submitExamRequest
	if r.Body != nil {
		err := decodeJSON(r, &req)
		if err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
	}
	res, err := s.examSvc.SubmitExam(r.Context(), sessionID, user.ID, req.Answers)
	if err != nil {
		s.writeExamError(w, err, "submit exam", "session_id", sessionID, "user_id", user.ID)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(auth.CookieName)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		user, authSess, err := s.authSvc.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrSessionReplaced):
				writeErrorCode(w, http.StatusUnauthorized, "session_replaced", "sesi telah digantikan oleh login baru; simpan antrean lokal lalu login ulang")
			case errors.Is(err, auth.ErrSessionReleased):
				writeErrorCode(w, http.StatusUnauthorized, "session_released", "sesi dilepas oleh proktor; login ulang untuk melanjutkan ujian")
			case errors.Is(err, auth.ErrUnauthorized):
				writeError(w, http.StatusUnauthorized, "unauthorized")
			default:
				s.logger.Error("authenticate failed", "err", err)
				writeError(w, http.StatusInternalServerError, "internal server error")
			}
			return
		}
		ctx := context.WithValue(r.Context(), ctxUserKey, user)
		ctx = context.WithValue(ctx, ctxAuthSessionKey, authSess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireStudent(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r.Context())
		if user == nil || user.Role != "murid" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s *Server) handleAdminBackup(w http.ResponseWriter, r *http.Request) {
	res, err := s.store.BackupNow(r.Context(), s.backupDir, s.backupKeep)
	if err != nil {
		s.logger.Error("admin backup failed", "err", err)
		writeError(w, http.StatusInternalServerError, "gagal membuat backup database")
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminListBackups(w http.ResponseWriter, r *http.Request) {
	list, err := store.ListBackups(s.backupDir)
	if err != nil {
		s.logger.Error("list backups failed", "err", err)
		writeError(w, http.StatusInternalServerError, "gagal membaca daftar backup")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backups": list})
}

func (s *Server) handleAdminDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("filename")
	if !store.IsValidBackupFilename(name) {
		writeError(w, http.StatusBadRequest, "nama berkas backup tidak valid")
		return
	}
	fullPath := filepath.Join(s.backupDir, name)
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "berkas backup tidak ditemukan")
		return
	}
	w.Header().Set("Content-Type", "application/x-sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, fullPath)
}

func (s *Server) finishLiveRestore(res *store.RestoreResult) {
	if res.NewHMACSecret != "" {
		s.authSvc.SetHMACSecret(res.NewHMACSecret)
	}
	s.examSvc.InvalidateExamCache(0)
}

func (s *Server) handleAdminRestoreBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("filename")
	if !store.IsValidBackupFilename(name) {
		writeError(w, http.StatusBadRequest, "nama berkas backup tidak valid")
		return
	}
	fullPath := filepath.Join(s.backupDir, name)
	if _, err := os.Stat(fullPath); err != nil {
		writeError(w, http.StatusNotFound, "berkas backup tidak ditemukan")
		return
	}
	res, err := s.store.RestoreFromFile(r.Context(), fullPath, s.backupDir, s.backupKeep)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("restore backup failed", "file", name, "err", err)
		writeError(w, http.StatusInternalServerError, "gagal melakukan restore database")
		return
	}
	s.finishLiveRestore(res)
	writeJSON(w, http.StatusOK, map[string]any{
		"restored":      true,
		"restored_from": res.RestoredFrom,
		"safety_backup": res.SafetyBackup,
		"rows_restored": res.RowsRestored,
	})
}

func (s *Server) handleAdminRestoreUpload(w http.ResponseWriter, r *http.Request) {
	const maxUploadBytes = 100 << 20 // 100 MB max SQLite upload
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+64*1024)
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "berkas backup maksimal 100 MB")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "field multipart 'file' wajib diisi")
		return
	}
	defer file.Close()

	if !strings.HasSuffix(strings.ToLower(header.Filename), ".db") {
		writeError(w, http.StatusBadRequest, "berkas restore harus berekstensi .db")
		return
	}

	tmpFile, err := os.CreateTemp("", "cat-restore-*.db")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "gagal menyiapkan berkas sementara restore")
		return
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := io.Copy(tmpFile, io.LimitReader(file, maxUploadBytes+1)); err != nil {
		_ = tmpFile.Close()
		writeError(w, http.StatusBadRequest, "gagal membaca berkas upload")
		return
	}
	_ = tmpFile.Close()

	res, err := s.store.RestoreFromFile(r.Context(), tmpPath, s.backupDir, s.backupKeep)
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.logger.Error("restore upload failed", "filename", header.Filename, "err", err)
		writeError(w, http.StatusInternalServerError, "gagal melakukan restore database")
		return
	}
	s.finishLiveRestore(res)
	writeJSON(w, http.StatusOK, map[string]any{
		"restored":      true,
		"restored_from": filepath.Base(header.Filename),
		"safety_backup": res.SafetyBackup,
		"rows_restored": res.RowsRestored,
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r.Context())
		if user == nil || user.Role != "admin" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s *Server) requireProktor(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r.Context())
		if user == nil || !auth.IsProktorOrAdmin(user.Role) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s *Server) requireGuruOrAdmin(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r.Context())
		if user == nil || !auth.IsGuruOrAdmin(user.Role) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func (s *Server) requirePanelStaff(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := userFromContext(r.Context())
		if user == nil || !auth.IsPanelStaff(user.Role) {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	}))
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return strings.Trim(host, "[]")
}

func userFromContext(ctx context.Context) *store.User {
	u, _ := ctx.Value(ctxUserKey).(*store.User)
	return u
}

func authSessionFromContext(ctx context.Context) *store.AuthSession {
	a, _ := ctx.Value(ctxAuthSessionKey).(*store.AuthSession)
	return a
}

func tokenHashFromContext(ctx context.Context) string {
	if a := authSessionFromContext(ctx); a != nil {
		return a.TokenHash
	}
	return ""
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		if rec.status >= 500 {
			s.logger.Error("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"dur_ms", time.Since(start).Milliseconds(),
			)
		} else {
			s.logger.Debug("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"dur_ms", time.Since(start).Milliseconds(),
			)
		}
	})
}

func decodeJSON(r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20) // 1 MB max body
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
