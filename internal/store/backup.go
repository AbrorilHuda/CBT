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

// IsValidBackupFilename verifies that name is a safe basename matching cat-*.db with no path separators.
func IsValidBackupFilename(name string) bool {
	if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return isBackupFile(name)
}

type RestoreResult struct {
	RestoredFrom  string `json:"restored_from"`
	SafetyBackup  string `json:"safety_backup,omitempty"`
	RowsRestored  int64  `json:"rows_restored"`
	NewHMACSecret string `json:"-"`
}

// RestoreFromFile validates a standalone SQLite backup file, takes an automatic safety backup of the
// current live database first, and atomically replaces all CAT tables inside a single BatchWriter
// transaction (100% ACID, safe on Windows WAL without closing open file handles).
func (s *Store) RestoreFromFile(ctx context.Context, srcPath, backupDir string, backupKeep int) (*RestoreResult, error) {
	// 1. Verify SQLite file header
	f, err := os.Open(srcPath)
	if err != nil {
		return nil, fmt.Errorf("%w: gagal membuka berkas backup", ErrInvalidInput)
	}
	var hdr [16]byte
	_, readErr := f.Read(hdr[:])
	_ = f.Close()
	if readErr != nil || string(hdr[:]) != "SQLite format 3\x00" {
		return nil, fmt.Errorf("%w: berkas bukan database SQLite yang valid", ErrInvalidInput)
	}

	// 2. Open source backup read-only and verify integrity + required CAT tables
	absSrc, err := filepath.Abs(srcPath)
	if err != nil {
		return nil, err
	}
	srcDSN := fmt.Sprintf("file:%s?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(5000)", filepath.ToSlash(absSrc))
	srcDB, err := sql.Open("sqlite", srcDSN)
	if err != nil {
		return nil, fmt.Errorf("%w: gagal membuka SQLite backup: %v", ErrInvalidInput, err)
	}
	defer srcDB.Close()

	var integrity string
	if err := srcDB.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil || !strings.EqualFold(integrity, "ok") {
		return nil, fmt.Errorf("%w: berkas backup gagal pemeriksaan integritas SQLite (%s)", ErrInvalidInput, integrity)
	}

	requiredTables := []string{"app_settings", "users", "exams", "questions", "exam_sessions", "answers"}
	for _, tbl := range requiredTables {
		var exists int
		if err := srcDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name = ?`, tbl).Scan(&exists); err != nil || exists == 0 {
			return nil, fmt.Errorf("%w: tabel wajib %q tidak ditemukan pada berkas backup", ErrInvalidInput, tbl)
		}
	}

	// 3. Read all rows from the backup DB in parent-first order (intersecting columns with live DB)
	insertOrder := []string{
		"app_settings",
		"users",
		"exams",
		"questions",
		"exam_sessions",
		"answers",
		"session_violations",
		"auth_sessions",
		"gladi_reports",
	}
	deleteOrder := []string{
		"session_violations",
		"answers",
		"exam_sessions",
		"auth_sessions",
		"gladi_reports",
		"questions",
		"exams",
		"users",
		"app_settings",
	}

	type tableSnapshot struct {
		name string
		cols []string
		rows [][]any
	}
	snapshots := make([]tableSnapshot, 0, len(insertOrder))
	var totalRows int64

	for _, tbl := range insertOrder {
		srcCols, err := listTableColumns(ctx, srcDB, tbl)
		if err != nil || len(srcCols) == 0 {
			continue // optional table (e.g. gladi_reports on older backups)
		}
		dstCols, err := listTableColumns(ctx, s.readDB, tbl)
		if err != nil || len(dstCols) == 0 {
			continue
		}
		common := intersectColumns(srcCols, dstCols)
		if len(common) == 0 {
			continue
		}

		query := fmt.Sprintf("SELECT %s FROM %s", strings.Join(common, ", "), tbl)
		rows, err := srcDB.QueryContext(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("read backup table %s: %w", tbl, err)
		}
		var data [][]any
		for rows.Next() {
			vals := make([]any, len(common))
			ptrs := make([]any, len(common))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan backup table %s: %w", tbl, err)
			}
			data = append(data, vals)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("iterate backup table %s: %w", tbl, err)
		}
		_ = rows.Close()

		snapshots = append(snapshots, tableSnapshot{name: tbl, cols: common, rows: data})
		totalRows += int64(len(data))
	}

	// 4. Create automatic pre-restore safety backup of the live DB so admin can always undo
	safetyName := ""
	if safety, bErr := s.BackupNow(ctx, backupDir, backupKeep+1); bErr == nil && safety != nil {
		safetyName = safety.Filename
	}

	// 5. Atomically swap all table data inside ONE BatchWriter transaction
	var restoredSecret string
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		for _, tbl := range deleteOrder {
			if _, execErr := tx.Exec("DELETE FROM " + tbl); execErr != nil {
				return fmt.Errorf("clear %s: %w", tbl, execErr)
			}
		}
		for _, snap := range snapshots {
			if len(snap.rows) == 0 {
				continue
			}
			placeholders := make([]string, len(snap.cols))
			for i := range placeholders {
				placeholders[i] = "?"
			}
			insSQL := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
				snap.name, strings.Join(snap.cols, ", "), strings.Join(placeholders, ", "))
			stmt, prepErr := tx.Prepare(insSQL)
			if prepErr != nil {
				return fmt.Errorf("prepare insert %s: %w", snap.name, prepErr)
			}
			for _, row := range snap.rows {
				if _, execErr := stmt.Exec(row...); execErr != nil {
					_ = stmt.Close()
					return fmt.Errorf("insert %s: %w", snap.name, execErr)
				}
			}
			_ = stmt.Close()
		}

		// Sync sqlite_sequence so subsequent inserts never collide with restored IDs
		_, _ = tx.Exec(`DELETE FROM sqlite_sequence`)
		for _, seqTbl := range []string{"users", "exams", "questions", "exam_sessions", "session_violations", "gladi_reports"} {
			var maxID sql.NullInt64
			if qErr := tx.QueryRow("SELECT MAX(id) FROM " + seqTbl).Scan(&maxID); qErr == nil && maxID.Valid && maxID.Int64 > 0 {
				_, _ = tx.Exec(`INSERT INTO sqlite_sequence (name, seq) VALUES (?, ?)`, seqTbl, maxID.Int64)
			}
		}

		_ = tx.QueryRow(`SELECT value FROM app_settings WHERE key = 'hmac_secret'`).Scan(&restoredSecret)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("restore transaction failed: %w", err)
	}

	if s.lastSeen != nil {
		s.lastSeen.ClearAll()
	}

	return &RestoreResult{
		RestoredFrom:  filepath.Base(srcPath),
		SafetyBackup:  safetyName,
		RowsRestored:  totalRows,
		NewHMACSecret: restoredSecret,
	}, nil
}

func listTableColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return nil, err
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

func intersectColumns(src, dst []string) []string {
	dstSet := make(map[string]struct{}, len(dst))
	for _, c := range dst {
		dstSet[c] = struct{}{}
	}
	out := make([]string, 0, len(src))
	for _, c := range src {
		if _, ok := dstSet[c]; ok {
			out = append(out, c)
		}
	}
	return out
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
