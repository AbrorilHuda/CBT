package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	DefaultBackupDir  = "data/backup"
	DefaultBackupKeep = 7
)

type BackupInfo struct {
	Filename  string `json:"filename"`
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"`
}

type BackupResult struct {
	BackupInfo
	RemovedOld int `json:"removed_old"`
}

// BackupNow creates a consistent standalone SQLite snapshot using VACUUM INTO
// (safe while the server is running in WAL mode) and enforces retention count.
func (s *Store) BackupNow(ctx context.Context, backupDir string, keep int) (*BackupResult, error) {
	if strings.TrimSpace(backupDir) == "" {
		backupDir = DefaultBackupDir
	}
	// Flush in-memory heartbeats first so the backup captures recent session activity.
	_, _ = s.FlushLastSeen(ctx)

	absDir, err := filepath.Abs(backupDir)
	if err != nil {
		return nil, fmt.Errorf("resolve backup dir: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create backup dir: %w", err)
	}

	destPath := uniqueBackupPath(absDir, time.Now())
	// Open a dedicated non-query_only WAL connection so VACUUM INTO can write the target file
	// while running concurrently with live BatchWriter transactions.
	backupDSN := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)", filepath.ToSlash(s.dbPath))
	srcDB, err := sql.Open("sqlite", backupDSN)
	if err != nil {
		return nil, fmt.Errorf("open backup source connection: %w", err)
	}
	err = vacuumInto(ctx, srcDB, destPath)
	_ = srcDB.Close()
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(destPath)
	if err != nil {
		return nil, fmt.Errorf("stat backup: %w", err)
	}

	removed := 0
	if keep > 0 {
		removed, _ = pruneBackups(absDir, keep)
	}

	return &BackupResult{
		BackupInfo: BackupInfo{
			Filename:  filepath.Base(destPath),
			Path:      destPath,
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().Unix(),
		},
		RemovedOld: removed,
	}, nil
}

// ListBackups returns existing cat-*.db backup files sorted newest first.
func ListBackups(backupDir string) ([]BackupInfo, error) {
	if strings.TrimSpace(backupDir) == "" {
		backupDir = DefaultBackupDir
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupInfo{}, nil
		}
		return nil, err
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !isBackupFile(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(backupDir, e.Name())
		out = append(out, BackupInfo{
			Filename:  e.Name(),
			Path:      full,
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().Unix(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Filename > out[j].Filename })
	return out, nil
}

// StartBackupLoop runs periodic VACUUM INTO backups until ctx is canceled.
func (s *Store) StartBackupLoop(ctx context.Context, interval time.Duration, backupDir string, keep int, logger *slog.Logger) {
	if interval <= 0 {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			bCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			res, err := s.BackupNow(bCtx, backupDir, keep)
			cancel()
			if err != nil {
				if ctx.Err() == nil {
					logger.Error("scheduled backup failed", "err", err)
				}
				continue
			}
			logger.Info("scheduled backup completed", "file", res.Filename, "bytes", res.SizeBytes, "pruned", res.RemovedOld)
		}
	}
}

func vacuumInto(ctx context.Context, db *sql.DB, destPath string) error {
	// SQLite VACUUM INTO requires a string literal or parameter; modernc supports bound parameter.
	slash := filepath.ToSlash(destPath)
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, slash); err != nil {
		_ = os.Remove(destPath)
		return fmt.Errorf("VACUUM INTO %s: %w", destPath, err)
	}
	return nil
}

func backupBeforeMigrations(db *sql.DB, backupDir string, keep int) error {
	// Only take a pre-migration backup if the database already has user tables.
	var tableCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != 'schema_migrations'`).Scan(&tableCount); err != nil {
		return err
	}
	if tableCount == 0 {
		return nil
	}
	if strings.TrimSpace(backupDir) == "" {
		backupDir = DefaultBackupDir
	}
	absDir, err := filepath.Abs(backupDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return err
	}
	dest := uniqueBackupPath(absDir, time.Now())
	if err := vacuumInto(context.Background(), db, dest); err != nil {
		return err
	}
	if keep > 0 {
		_, _ = pruneBackups(absDir, keep)
	}
	return nil
}

func uniqueBackupPath(dir string, now time.Time) string {
	base := fmt.Sprintf("cat-%s.db", now.Format("20060102-150405"))
	full := filepath.Join(dir, base)
	if _, err := os.Stat(full); os.IsNotExist(err) {
		return full
	}
	for i := 1; i < 1000; i++ {
		cand := filepath.Join(dir, fmt.Sprintf("cat-%s-%02d.db", now.Format("20060102-150405"), i))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(dir, fmt.Sprintf("cat-%d.db", now.UnixNano()))
}

func isBackupFile(name string) bool {
	return strings.HasPrefix(name, "cat-") && strings.HasSuffix(name, ".db")
}

func pruneBackups(dir string, keep int) (int, error) {
	list, err := ListBackups(dir)
	if err != nil || len(list) <= keep {
		return 0, err
	}
	removed := 0
	for _, old := range list[keep:] {
		if err := os.Remove(old.Path); err == nil {
			removed++
		}
	}
	return removed, nil
}
