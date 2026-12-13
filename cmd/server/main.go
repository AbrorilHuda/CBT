package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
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
	"cat-aida/internal/store"
)

type Config struct {
	Addr          string `json:"addr"`
	DBPath        string `json:"db"`
	MediaDir      string `json:"media"`
	SyncMode      string `json:"sync"`
	BatchSize     int    `json:"batch_size"`
	BatchInterval string `json:"batch_interval"`
	LogLevel      string `json:"log_level"`
}

func loadConfig() (Config, time.Duration, error) {
	cfg := Config{
		Addr:          ":8080",
		DBPath:        "cat.db",
		MediaDir:      "media",
		SyncMode:      "normal",
		BatchSize:     200,
		BatchInterval: "50ms",
		LogLevel:      "info",
	}

	configPath := flag.String("config", "", "path to optional JSON config file")
	addr := flag.String("addr", "", "listen address (default :8080)")
	dbPath := flag.String("db", "", "SQLite database path (default cat.db)")
	mediaDir := flag.String("media", "", "media directory path (default media)")
	syncMode := flag.String("sync", "", "SQLite synchronous mode: normal|full (default normal)")
	batchSize := flag.Int("batch-size", 0, "batch writer max items per flush (default 200)")
	batchInterval := flag.String("batch-interval", "", "batch writer flush interval (default 50ms)")
	logLevel := flag.String("log-level", "", "log level: debug|info|warn|error (default info)")
	flag.Parse()

	if *configPath != "" {
		b, err := os.ReadFile(*configPath)
		if err != nil {
			return cfg, 0, err
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			return cfg, 0, err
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
	if v := os.Getenv("CAT_BATCH_INTERVAL"); v != "" {
		cfg.BatchInterval = v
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
	if *batchInterval != "" {
		cfg.BatchInterval = *batchInterval
	}
	if *logLevel != "" {
		cfg.LogLevel = *logLevel
	}

	dur, err := time.ParseDuration(cfg.BatchInterval)
	if err != nil {
		return cfg, 0, err
	}
	return cfg, dur, nil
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
	cfg, batchInterval, err := loadConfig()
	if err != nil {
		slog.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: parseLogLevel(cfg.LogLevel),
	}))
	slog.SetDefault(logger)

	st, err := store.Open(store.Config{
		DBPath:        cfg.DBPath,
		SyncMode:      cfg.SyncMode,
		BatchSize:     cfg.BatchSize,
		BatchInterval: batchInterval,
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

	authSvc := auth.NewService(st)
	examSvc := exam.NewService(st)
	api := httpapi.NewServer(st, authSvc, examSvc, cfg.MediaDir, logger)

	autoCtx, autoCancel := context.WithCancel(context.Background())
	autoDone := make(chan struct{})
	go func() {
		defer close(autoDone)
		examSvc.StartAutoSubmitLoop(autoCtx, 5*time.Second, logger)
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		logger.Info("CAT server starting",
			"addr", cfg.Addr,
			"db", cfg.DBPath,
			"media", cfg.MediaDir,
			"sync", st.SyncMode(),
			"batch_size", cfg.BatchSize,
			"batch_interval", batchInterval.String(),
		)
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
	logger.Info("flushing batch writer and closing database")
	// defer st.Close() flushes remaining queued writes before exiting.
}
