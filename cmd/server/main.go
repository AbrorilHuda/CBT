package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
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
	LogFile                string  `json:"log_file"`
	LogMaxMB               int     `json:"log_max_mb"`
	LogBackups             int     `json:"log_backups"`
	OpenBrowser            bool    `json:"open_browser"`
}

type parsedConfig struct {
	cfg            Config
	batchLinger    time.Duration
	heartbeatFlush time.Duration
	backupInterval time.Duration
	activeWindow   time.Duration
	waitingTimeout time.Duration
	loginLockout   time.Duration
}

func loadConfig(args []string, zeroArgs bool) (parsedConfig, error) {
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
		LogMaxMB:               10,
		LogBackups:             5,
		OpenBrowser:            zeroArgs,
	}

	fs := flag.NewFlagSet("cat-server", flag.ExitOnError)
	configPath := fs.String("config", "", "path to optional JSON config file")
	addr := fs.String("addr", "", "listen address (default :8080)")
	dbPath := fs.String("db", "", "SQLite database path (default cat.db)")
	mediaDir := fs.String("media", "", "media directory path (default media)")
	syncMode := fs.String("sync", "", "SQLite synchronous mode: full|normal (default full)")
	batchSize := fs.Int("batch-size", 0, "batch writer max items per flush (default 200)")
	batchLinger := fs.String("batch-linger", "", "optional short wait to coalesce writes (default 0ms)")
	heartbeatFlush := fs.String("heartbeat-flush", "", "interval to flush in-memory heartbeat last_seen to SQLite (default 15s)")
	debugSecret := fs.String("debug-secret", "", "optional secret header X-Debug-Secret for POST /debug/stats/reset")
	devProxy := fs.String("dev-proxy", "", "DEV ONLY: proxy non-API routes to frontend dev server (e.g. http://localhost:5173)")
	adminCIDRs := fs.String("admin-cidrs", "", "comma-separated IPs/CIDRs allowed to access /panel and admin endpoints (default: localhost + host LAN IPs)")
	backupDir := fs.String("backup-dir", "", "directory for consistent VACUUM INTO backups (default data/backup)")
	backupInterval := fs.String("backup-interval", "", "scheduled backup interval (default 24h; 0 disables)")
	backupKeep := fs.Int("backup-keep", 0, "number of backup files to retain (default 7)")
	hmacSecret := fs.String("hmac-secret", "", "optional HMAC secret for student PIN verification (default: stored in DB)")
	activeWindow := fs.String("session-active-window", "", "seconds/duration before another device can take over a quiet student session (default 90s)")
	waitingTimeout := fs.String("waiting-timeout", "", "cancel sessions stuck in menunggu_siap after this long (default 30m)")
	maxEssayLen := fs.Int("max-essay-len", 0, "maximum character length for essay answers (default 5000)")
	loginMaxFail := fs.Int("login-max-fail", -1, "max failed login attempts per NIS/IP before lockout (0 disables, default 5)")
	loginLockout := fs.String("login-lockout", "", "login rate-limit lockout duration (default 60s)")
	gladiFlag := fs.Bool("gladi", false, "enable field rehearsal mode (/gladi, /api/gladi/*)")
	gladiExamID := fs.Int64("gladi-exam", 0, "exam ID used for gladi bundle (default: first exam)")
	gladiGreen := fs.Float64("gladi-green", 0, "gladi dashboard green p95 download threshold in seconds (default 15)")
	gladiYellow := fs.Float64("gladi-yellow", 0, "gladi dashboard yellow p95 download threshold in seconds (default 40)")
	logLevel := fs.String("log-level", "", "log level: debug|info|warn|error (default info)")
	logFile := fs.String("log-file", "", "optional rotating log file path (e.g. data/logs/cat-server.log)")
	logMaxMB := fs.Int("log-max-mb", 0, "max megabytes per log file before rotation (default 10)")
	logBackups := fs.Int("log-backups", 0, "number of rotated log files to retain (default 5)")
	openBrowserFlag := fs.Bool("open-browser", false, "open browser automatically on startup")
	noBrowserFlag := fs.Bool("no-browser", false, "do not open browser automatically")
	if err := fs.Parse(args); err != nil {
		return parsedConfig{}, err
	}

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
	if v := os.Getenv("CAT_LOG_FILE"); v != "" {
		cfg.LogFile = v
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
	if *logFile != "" {
		cfg.LogFile = *logFile
	}
	if *logMaxMB > 0 {
		cfg.LogMaxMB = *logMaxMB
	}
	if *logBackups > 0 {
		cfg.LogBackups = *logBackups
	}
	if *openBrowserFlag {
		cfg.OpenBrowser = true
	}
	if *noBrowserFlag {
		cfg.OpenBrowser = false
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
	waitDur, err := time.ParseDuration(cfg.WaitingTimeout)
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
		waitingTimeout: waitDur,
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

type serverApp struct {
	srv        *http.Server
	st         *store.Store
	logger     *slog.Logger
	logCloser  io.Closer
	autoCancel context.CancelFunc
	autoDone   chan struct{}
	backupDone chan struct{}
	serveErr   chan error
}

func startServerApp(pc parsedConfig, consoleInteractive bool) (*serverApp, error) {
	cfg := pc.cfg

	var logOut io.Writer = os.Stdout
	var logCloser io.Closer
	if strings.TrimSpace(cfg.LogFile) != "" {
		rf, err := newRotatingFileWriter(cfg.LogFile, cfg.LogMaxMB, cfg.LogBackups)
		if err != nil {
			return nil, fmt.Errorf("open log file %s: %w", cfg.LogFile, err)
		}
		logCloser = rf
		if consoleInteractive {
			logOut = io.MultiWriter(os.Stdout, rf)
		} else {
			logOut = rf
		}
	}

	logger := slog.New(slog.NewJSONHandler(logOut, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	}))
	slog.SetDefault(logger)

	reg := metrics.NewRegistry()
	st, err := store.Open(store.Config{
		DBPath:                 cfg.DBPath,
		SyncMode:               cfg.SyncMode,
		BatchSize:              cfg.BatchSize,
		BatchLinger:            pc.batchLinger,
		HeartbeatFlushInterval: pc.heartbeatFlush,
		BackupDir:              cfg.BackupDir,
		BackupKeep:             cfg.BackupKeep,
		Metrics:                reg,
	})
	if err != nil {
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return nil, fmt.Errorf("open store: %w", err)
	}

	hmacSecret, err := st.EnsureHMACSecret(context.Background(), cfg.HMACSecret)
	if err != nil {
		_ = st.Close()
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return nil, fmt.Errorf("init hmac secret: %w", err)
	}

	authSvc := auth.NewService(st, auth.ServiceOptions{
		HMACSecret:      hmacSecret,
		ActiveWindowSec: int64(pc.activeWindow.Seconds()),
	})
	rateLimiter := auth.NewLoginRateLimiter(cfg.LoginMaxFail, pc.loginLockout)
	examSvc := exam.NewService(st)
	examSvc.SetWaitingTimeout(pc.waitingTimeout)
	examSvc.SetMaxEssayLen(cfg.MaxEssayLen)
	examSvc.SetMediaDir(cfg.MediaDir)

	adminCIDRList, err := httpapi.ParseAdminCIDRs(cfg.AdminCIDRs)
	if err != nil {
		_ = st.Close()
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return nil, fmt.Errorf("invalid admin_cidrs: %w", err)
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

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		autoCancel()
		<-autoDone
		<-backupDone
		_ = st.Close()
		if logCloser != nil {
			_ = logCloser.Close()
		}
		return nil, fmt.Errorf("listen %s: %w", cfg.Addr, err)
	}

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
		"batch_linger", pc.batchLinger.String(),
		"gladi", cfg.GladiEnabled,
		"lan_ips", lanIPs,
	)

	if consoleInteractive {
		for _, ip := range lanIPs {
			fmt.Fprintf(os.Stderr, "  LAN URL : http://%s:%s/  (Gladi: http://%s:%s/gladi | Dashboard: http://%s:%s/gladi/dashboard | QR: http://%s:%s/qr)\n",
				ip, port, ip, port, ip, port, ip, port)
		}
		if cfg.OpenBrowser {
			if len(lanIPs) > 0 {
				qrTarget := fmt.Sprintf("http://%s:%s/", lanIPs[0], port)
				if cfg.GladiEnabled {
					qrTarget = fmt.Sprintf("http://%s:%s/gladi", lanIPs[0], port)
				}
				printConsoleQR(qrTarget)
			}
			hasAdmin, _ := st.HasAdmin(context.Background())
			startURL := fmt.Sprintf("http://127.0.0.1:%s/panel", port)
			if !hasAdmin {
				startURL = fmt.Sprintf("http://127.0.0.1:%s/setup", port)
			}
			openBrowser(startURL)
		}
	}

	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
		close(serveErr)
	}()

	return &serverApp{
		srv:        srv,
		st:         st,
		logger:     logger,
		logCloser:  logCloser,
		autoCancel: autoCancel,
		autoDone:   autoDone,
		backupDone: backupDone,
		serveErr:   serveErr,
	}, nil
}

func (a *serverApp) Shutdown() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := a.srv.Shutdown(ctx); err != nil {
		a.logger.Error("http shutdown error", "err", err)
	}
	a.autoCancel()
	<-a.autoDone
	<-a.backupDone
	a.logger.Info("flushing heartbeats and batch writer before closing database")
	if err := a.st.Close(); err != nil {
		a.logger.Error("failed to close store", "err", err)
	}
	if a.logCloser != nil {
		_ = a.logCloser.Close()
	}
}

func main() {
	var subcmd string
	rawArgs := os.Args[1:]
	if len(rawArgs) > 0 {
		switch strings.ToLower(rawArgs[0]) {
		case "install", "uninstall", "start", "stop", "run":
			subcmd = strings.ToLower(rawArgs[0])
			rawArgs = rawArgs[1:]
		}
	}

	zeroArgs := len(os.Args) == 1
	pc, err := loadConfig(rawArgs, zeroArgs)
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	if subcmd != "" {
		if err := handleServiceCommand(subcmd, pc, rawArgs); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	app, err := startServerApp(pc, true)
	if err != nil {
		slog.Error("failed to start server", "err", err)
		os.Exit(1)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		app.logger.Info("shutdown signal received", "signal", sig.String())
	case err := <-app.serveErr:
		if err != nil {
			app.logger.Error("server error", "err", err)
		}
	}
	app.Shutdown()
}
