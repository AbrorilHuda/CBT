package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"cat-aida/internal/auth"
	"cat-aida/internal/exam"
	"cat-aida/internal/httpapi"
	"cat-aida/internal/metrics"
	"cat-aida/internal/store"
)

type Config struct {
	Addr                   string  `json:"addr"`
	DBPath                 string  `json:"db"`
	MediaDir               string  `json:"media"`
	SyncMode               string  `json:"sync"`
	BatchSize              int     `json:"batch_size"`
	BatchLinger            string  `json:"batch_linger"`
	HeartbeatFlushInterval string  `json:"heartbeat_flush_interval"`
	DebugSecret            string  `json:"debug_secret"`
	DevProxyURL            string  `json:"dev_proxy"`
	AdminCIDRs             string  `json:"admin_cidrs"`
	BackupDir              string  `json:"backup_dir"`
	BackupInterval         string  `json:"backup_interval"`
	BackupKeep             int     `json:"backup_keep"`
	HMACSecret             string  `json:"hmac_secret"`
	SessionActiveWindow    string  `json:"session_active_window"`
	WaitingTimeout         string  `json:"waiting_timeout"`
	MaxEssayLen            int     `json:"max_essay_len"`
	LoginMaxFail           int     `json:"login_max_fail"`
	LoginLockout           string  `json:"login_lockout"`
	GladiEnabled           bool    `json:"gladi"`
	GladiExamID            int64   `json:"gladi_exam_id"`
	GladiGreenSec          float64 `json:"gladi_green_sec"`
	GladiYellowSec         float64 `json:"gladi_yellow_sec"`
	LogLevel               string  `json:"log_level"`
}

type parsedConfig struct {
	cfg            Config
	batchLinger    time.Duration
	heartbeatFlush time.Duration
	backupInterval time.Duration
	activeWindow   time.Duration
	loginLockout   time.Duration
}

func loadConfig() (parsedConfig, error) {
	cfg := Config{
		Addr:                   ":8080",
		DBPath:                 "cat.db",
		MediaDir:               "media",
		SyncMode:               "full",
		BatchSize:              200,
		BatchLinger:            "0ms",
		HeartbeatFlushInterval: "15s",
		BackupDir:              store.DefaultBackupDir,
		BackupInterval:         "24h",
		BackupKeep:             store.DefaultBackupKeep,
		SessionActiveWindow:    "90s",
		WaitingTimeout:         "30m",
		MaxEssayLen:            5000,
		LoginMaxFail:           5,
		LoginLockout:           "60s",
		GladiGreenSec:          15,
		GladiYellowSec:         40,
		LogLevel:               "info",
	}

	configPath := flag.String("config", "", "path to optional JSON config file")
	addr := flag.String("addr", "", "listen address (default :8080)")
	dbPath := flag.String("db", "", "SQLite database path (default cat.db)")
	mediaDir := flag.String("media", "", "media directory path (default media)")
	syncMode := flag.String("sync", "", "SQLite synchronous mode: full|normal (default full)")
	batchSize := flag.Int("batch-size", 0, "batch writer max items per flush (default 200)")
	batchLinger := flag.String("batch-linger", "", "optional short wait to coalesce writes (default 0ms)")
	heartbeatFlush := flag.String("heartbeat-flush", "", "interval to flush in-memory heartbeat last_seen to SQLite (default 15s)")
	debugSecret := flag.String("debug-secret", "", "optional secret header X-Debug-Secret for POST /debug/stats/reset")
	devProxy := flag.String("dev-proxy", "", "DEV ONLY: proxy non-API routes to frontend dev server (e.g. http://localhost:5173)")
	adminCIDRs := flag.String("admin-cidrs", "", "comma-separated IPs/CIDRs allowed to access /panel and admin endpoints (default: localhost + host LAN IPs)")
	backupDir := flag.String("backup-dir", "", "directory for consistent VACUUM INTO backups (default data/backup)")
	backupInterval := flag.String("backup-interval", "", "scheduled backup interval (default 24h; 0 disables)")
	backupKeep := flag.Int("backup-keep", 0, "number of backup files to retain (default 7)")
	hmacSecret := flag.String("hmac-secret", "", "optional HMAC secret for student PIN verification (default: stored in DB)")
	activeWindow := flag.String("session-active-window", "", "seconds/duration before another device can take over a quiet student session (default 90s)")
	waitingTimeout := flag.String("waiting-timeout", "", "cancel sessions stuck in menunggu_siap (package never confirmed ready) after this long (default 30m)")
	maxEssayLen := flag.Int("max-essay-len", 0, "maximum character length for essay answers (default 5000)")
	loginMaxFail := flag.Int("login-max-fail", -1, "max failed login attempts per NIS/IP before lockout (0 disables, default 5)")
	loginLockout := flag.String("login-lockout", "", "login rate-limit lockout duration (default 60s)")
	gladiFlag := flag.Bool("gladi", false, "enable field rehearsal mode (/gladi, /api/gladi/*)")
	gladiExamID := flag.Int64("gladi-exam", 0, "exam ID used for gladi bundle (default: first exam)")
	gladiGreen := flag.Float64("gladi-green", 0, "gladi dashboard green p95 download threshold in seconds (default 15)")
	gladiYellow := flag.Float64("gladi-yellow", 0, "gladi dashboard yellow p95 download threshold in seconds (default 40)")
	logLevel := flag.String("log-level", "", "log level: debug|info|warn|error (default info)")
	flag.Parse()

	if *configPath != "" {
		b, err := os.ReadFile(*configPath)
		if err != nil {
			return parsedConfig{}, err
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return parsedConfig{}, err
		}
	}

	// Environment variable overrides
	if v := os.Getenv("CAT_ADDR"); v != "" {
		cfg.Addr = v
	}
	if v := os.Getenv("CAT_DB"); v != "" {
		cfg.DBPath = v
	}
	if v := os.Getenv("CAT_MEDIA"); v != "" {
		cfg.MediaDir = v
	}
	if v := os.Getenv("CAT_SYNC"); v != "" {
		cfg.SyncMode = v
	}
	if v := os.Getenv("CAT_BATCH_SIZE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.BatchSize = n
		}
	}
	if v := os.Getenv("CAT_BATCH_LINGER"); v != "" {
		cfg.BatchLinger = v
	}
	if v := os.Getenv("CAT_HEARTBEAT_FLUSH"); v != "" {
		cfg.HeartbeatFlushInterval = v
	}
	if v := os.Getenv("CAT_DEBUG_SECRET"); v != "" {
		cfg.DebugSecret = v
	}
	if v := os.Getenv("CAT_DEV_PROXY"); v != "" {
		cfg.DevProxyURL = v
	}
	if v := os.Getenv("CAT_ADMIN_CIDRS"); v != "" {
		cfg.AdminCIDRs = v
	}
	if v := os.Getenv("CAT_BACKUP_DIR"); v != "" {
		cfg.BackupDir = v
	}
	if v := os.Getenv("CAT_BACKUP_INTERVAL"); v != "" {
		cfg.BackupInterval = v
	}
	if v := os.Getenv("CAT_BACKUP_KEEP"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.BackupKeep = n
		}
	}
	if v := os.Getenv("CAT_HMAC_SECRET"); v != "" {
		cfg.HMACSecret = v
	}
	if v := os.Getenv("CAT_SESSION_ACTIVE_WINDOW"); v != "" {
		cfg.SessionActiveWindow = v
	}
	if v := os.Getenv("CAT_LOGIN_MAX_FAIL"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			cfg.LoginMaxFail = n
		}
	}
	if v := os.Getenv("CAT_MAX_ESSAY_LEN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxEssayLen = n
		}
	}
	if v := os.Getenv("CAT_LOGIN_LOCKOUT"); v != "" {
		cfg.LoginLockout = v
	}
	if v := os.Getenv("CAT_GLADI"); v == "1" || strings.EqualFold(v, "true") {
		cfg.GladiEnabled = true
	}
	if v := os.Getenv("CAT_LOG_LEVEL"); v != "" {
		cfg.LogLevel = v
	}

	// Flag overrides
	if *addr != "" {
		cfg.Addr = *addr
	}
	if *dbPath != "" {
		cfg.DBPath = *dbPath
	}
	if *mediaDir != "" {
		cfg.MediaDir = *mediaDir
	}
	if *syncMode != "" {
		cfg.SyncMode = *syncMode
	}
	if *batchSize > 0 {
		cfg.BatchSize = *batchSize
	}
	if *batchLinger != "" {
		cfg.BatchLinger = *batchLinger
	}
	if *heartbeatFlush != "" {
		cfg.HeartbeatFlushInterval = *heartbeatFlush
	}
	if *debugSecret != "" {
		cfg.DebugSecret = *debugSecret
	}
	if *devProxy != "" {
		cfg.DevProxyURL = *devProxy
	}
	if *adminCIDRs != "" {
		cfg.AdminCIDRs = *adminCIDRs
	}
	if *backupDir != "" {
		cfg.BackupDir = *backupDir
	}
	if *backupInterval != "" {
		cfg.BackupInterval = *backupInterval
	}
	if *backupKeep > 0 {
		cfg.BackupKeep = *backupKeep
	}
	if *hmacSecret != "" {
		cfg.HMACSecret = *hmacSecret
	}
	if *activeWindow != "" {
		cfg.SessionActiveWindow = *activeWindow
	}
	if *waitingTimeout != "" {
		cfg.WaitingTimeout = *waitingTimeout
	}
	if *maxEssayLen > 0 {
		cfg.MaxEssayLen = *maxEssayLen
	}
	if *loginMaxFail >= 0 {
		cfg.LoginMaxFail = *loginMaxFail
	}
	if *loginLockout != "" {
		cfg.LoginLockout = *loginLockout
	}
	if *gladiFlag {
		cfg.GladiEnabled = true
	}
	if *gladiExamID > 0 {
		cfg.GladiExamID = *gladiExamID
	}
	if *gladiGreen > 0 {
		cfg.GladiGreenSec = *gladiGreen
	}
	if *gladiYellow > 0 {
		cfg.GladiYellowSec = *gladiYellow
	}
	if *logLevel != "" {
		cfg.LogLevel = *logLevel
	}

	lingerDur, err := time.ParseDuration(cfg.BatchLinger)
	if err != nil {
		return parsedConfig{}, err
	}
	hbFlushDur, err := time.ParseDuration(cfg.HeartbeatFlushInterval)
	if err != nil {
		return parsedConfig{}, err
	}
	var backupDur time.Duration
	if cfg.BackupInterval != "" && cfg.BackupInterval != "0" {
		backupDur, err = time.ParseDuration(cfg.BackupInterval)
		if err != nil {
			return parsedConfig{}, err
		}
	}
	winDur, err := time.ParseDuration(cfg.SessionActiveWindow)
	if err != nil {
		return parsedConfig{}, err
	}
	lockDur, err := time.ParseDuration(cfg.LoginLockout)
	if err != nil {
		return parsedConfig{}, err
	}
	return parsedConfig{
		cfg:            cfg,
		batchLinger:    lingerDur,
		heartbeatFlush: hbFlushDur,
		backupInterval: backupDur,
		activeWindow:   winDur,
		loginLockout:   lockDur,
	}, nil
}

func parseLogLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func main() {
	pc, err := loadConfig()
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}
	cfg := pc.cfg
	batchLinger := pc.batchLinger

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	}))
	slog.SetDefault(logger)

	reg := metrics.NewRegistry()
	st, err := store.Open(store.Config{
		DBPath:                 cfg.DBPath,
		SyncMode:               cfg.SyncMode,
		BatchSize:              cfg.BatchSize,
		BatchLinger:            batchLinger,
		HeartbeatFlushInterval: pc.heartbeatFlush,
		BackupDir:              cfg.BackupDir,
		BackupKeep:             cfg.BackupKeep,
		Metrics:                reg,
	})
	if err != nil {
		logger.Error("failed to open store", "err", err)
		os.Exit(1)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Error("failed to close store", "err", err)
		}
	}()

	hmacSecret, err := st.EnsureHMACSecret(context.Background(), cfg.HMACSecret)
	if err != nil {
		logger.Error("failed to initialize hmac secret", "err", err)
		os.Exit(1)
	}

	authSvc := auth.NewService(st, auth.ServiceOptions{
		HMACSecret:      hmacSecret,
		ActiveWindowSec: int64(pc.activeWindow.Seconds()),
	})
	rateLimiter := auth.NewLoginRateLimiter(cfg.LoginMaxFail, pc.loginLockout)
	examSvc := exam.NewService(st)
	if d, err := time.ParseDuration(cfg.WaitingTimeout); err == nil {
		examSvc.SetWaitingTimeout(d)
	} else {
		logger.Error("invalid waiting_timeout", "value", cfg.WaitingTimeout, "err", err)
		os.Exit(1)
	}
	examSvc.SetMaxEssayLen(cfg.MaxEssayLen)
	adminCIDRList, err := httpapi.ParseAdminCIDRs(cfg.AdminCIDRs)
	if err != nil {
		logger.Error("invalid admin_cidrs", "value", cfg.AdminCIDRs, "err", err)
		os.Exit(1)
	}
	api := httpapi.NewServer(st, authSvc, examSvc, httpapi.ServerOptions{
		MediaDir:       cfg.MediaDir,
		DebugSecret:    cfg.DebugSecret,
		DevProxyURL:    cfg.DevProxyURL,
		AdminCIDRs:     adminCIDRList,
		BackupDir:      cfg.BackupDir,
		BackupKeep:     cfg.BackupKeep,
		GladiEnabled:   cfg.GladiEnabled,
		GladiExamID:    cfg.GladiExamID,
		GladiGreenSec:  cfg.GladiGreenSec,
		GladiYellowSec: cfg.GladiYellowSec,
		Metrics:        reg,
		RateLimiter:    rateLimiter,
		Logger:         logger,
	})

	autoCtx, autoCancel := context.WithCancel(context.Background())
	autoDone := make(chan struct{})
	go func() {
		defer close(autoDone)
		examSvc.StartAutoSubmitLoop(autoCtx, 5*time.Second, logger)
	}()
	backupDone := make(chan struct{})
	go func() {
		defer close(backupDone)
		st.StartBackupLoop(autoCtx, pc.backupInterval, cfg.BackupDir, cfg.BackupKeep, logger)
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				reg.IncActiveConns()
			case http.StateHijacked, http.StateClosed:
				reg.DecActiveConns()
			}
		},
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		lanIPs := httpapi.DetectLANIPs()
		_, port, _ := net.SplitHostPort(cfg.Addr)
		if port == "" {
			port = "8080"
		}
		logger.Info("CAT server starting",
			"addr", cfg.Addr,
			"db", cfg.DBPath,
			"media", cfg.MediaDir,
			"sync", st.SyncMode(),
			"batch_size", cfg.BatchSize,
			"batch_linger", batchLinger.String(),
			"gladi", cfg.GladiEnabled,
			"lan_ips", lanIPs,
		)
		for _, ip := range lanIPs {
			fmt.Fprintf(os.Stderr, "  LAN URL : http://%s:%s/gladi  (Dashboard: http://%s:%s/gladi/dashboard | QR: http://%s:%s/qr)\n", ip, port, ip, port, ip, port)
		}
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	sig := <-sigCh
	logger.Info("shutdown signal received", "signal", sig.String())

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("http shutdown error", "err", err)
	}
	autoCancel()
	<-autoDone
	<-backupDone
	logger.Info("flushing batch writer and closing database")
	// defer st.Close() flushes remaining queued writes before exiting.
}
