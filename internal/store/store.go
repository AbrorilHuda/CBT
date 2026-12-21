package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"cat-aida/internal/metrics"
	"cat-aida/migrations"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound        = errors.New("not found")
	ErrForbidden       = errors.New("forbidden")
	ErrSessionClosed   = errors.New("session already finished or deadline passed")
	ErrNeedsRelease    = errors.New("needs_release")
	ErrSessionNotReady = errors.New("session not ready: call /ready first")
	ErrExamNotOpen     = errors.New("exam is outside its allowed time window")
	ErrShiftNotOpen    = errors.New("student shift is outside its allowed time window")
	ErrAnswerTooLong   = errors.New("answer exceeds maximum allowed length")
	ErrInvalidSeq      = errors.New("answer seq must be >= 1")
	ErrSessionLocked   = errors.New("session locked by anti-cheat: ask proctor to unlock")
	ErrSetupCompleted  = errors.New("initial admin already exists")
)

type Config struct {
	DBPath                 string
	SyncMode               string // "full" (default) or "normal"
	BusyTimeoutMs          int
	ReadMaxOpenConns       int
	BatchSize              int
	BatchLinger            time.Duration
	HeartbeatFlushInterval time.Duration
	BackupDir              string
	BackupKeep             int
	Metrics                *metrics.Registry
}

type Store struct {
	dbPath   string
	writeDB  *sql.DB
	readDB   *sql.DB
	writer   *BatchWriter
	lastSeen *LastSeenTracker
	syncMode string
}

func Open(cfg Config) (*Store, error) {
	if cfg.DBPath == "" {
		return nil, errors.New("db path is required")
	}
	syncMode := strings.ToUpper(strings.TrimSpace(cfg.SyncMode))
	if syncMode == "" {
		syncMode = "FULL"
	}
	if syncMode != "NORMAL" && syncMode != "FULL" {
		return nil, fmt.Errorf("invalid sqlite synchronous mode %q (must be normal or full)", cfg.SyncMode)
	}
	if cfg.BusyTimeoutMs <= 0 {
		cfg.BusyTimeoutMs = 5000
	}
	if cfg.ReadMaxOpenConns <= 0 {
		cfg.ReadMaxOpenConns = runtime.NumCPU() * 4
		if cfg.ReadMaxOpenConns < 8 {
			cfg.ReadMaxOpenConns = 8
		}
	}

	absPath, err := filepath.Abs(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("resolve db path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}

	slashPath := filepath.ToSlash(absPath)
	writeDSN := fmt.Sprintf("file:%s?_pragma=busy_timeout(%d)&_pragma=temp_store(MEMORY)&_pragma=foreign_keys(ON)", slashPath, cfg.BusyTimeoutMs)

	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open write db: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	writeDB.SetConnMaxLifetime(0)

	// Apply core PRAGMAs on the single writer connection.
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		fmt.Sprintf("PRAGMA synchronous=%s;", syncMode),
		fmt.Sprintf("PRAGMA busy_timeout=%d;", cfg.BusyTimeoutMs),
		"PRAGMA temp_store=MEMORY;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA cache_size=-32000;",
	}
	for _, p := range pragmas {
		if _, err := writeDB.Exec(p); err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("exec %q: %w", p, err)
		}
	}

	if err := runMigrations(writeDB, cfg.BackupDir, cfg.BackupKeep); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	readDSN := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(%d)&_pragma=temp_store(MEMORY)&_pragma=query_only(ON)&_pragma=cache_size(-16000)", slashPath, cfg.BusyTimeoutMs)
	readDB, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("open read db: %w", err)
	}
	readDB.SetMaxOpenConns(cfg.ReadMaxOpenConns)
	readDB.SetMaxIdleConns(cfg.ReadMaxOpenConns)
	readDB.SetConnMaxLifetime(0)

	if err := readDB.Ping(); err != nil {
		_ = readDB.Close()
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping read db: %w", err)
	}

	st := &Store{
		dbPath:   absPath,
		writeDB:  writeDB,
		readDB:   readDB,
		writer:   NewBatchWriter(writeDB, cfg.BatchSize, cfg.BatchLinger, 8192, cfg.Metrics),
		syncMode: syncMode,
	}
	st.lastSeen = newLastSeenTracker(cfg.HeartbeatFlushInterval, st.FlushLastSeen)
	return st, nil
}

func (s *Store) Close() error {
	// Stop periodic heartbeat flusher and flush remaining in-memory last_seen BEFORE closing writer.
	if s.lastSeen != nil {
		s.lastSeen.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _ = s.FlushLastSeen(ctx)
		cancel()
	}
	// Flush all pending writes in the batch writer before closing DB handles.
	if s.writer != nil {
		s.writer.Close()
	}
	var errs []error
	if s.readDB != nil {
		if err := s.readDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.writeDB != nil {
		if err := s.writeDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Store) WriterStats() WriterStats {
	if s.writer == nil {
		return WriterStats{}
	}
	return s.writer.Stats()
}

func (s *Store) ResetWriterStats() {
	if s.writer != nil {
		s.writer.ResetStats()
	}
}

func (s *Store) SyncMode() string {
	return s.syncMode
}

// WriteDB exposes the underlying single-connection write handle for seeding and tests.
func (s *Store) WriteDB() *sql.DB {
	return s.writeDB
}

// ReadDB exposes the read-only pool for diagnostics and tests.
func (s *Store) ReadDB() *sql.DB {
	return s.readDB
}

func runMigrations(db *sql.DB, backupDir string, backupKeep int) error {
	const createTable = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    version TEXT PRIMARY KEY,
    applied_at INTEGER NOT NULL
);`
	if _, err := db.Exec(createTable); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)

	var pending []string
	for _, name := range files {
		var exists int
		err := db.QueryRow(`SELECT 1 FROM schema_migrations WHERE version = ?`, name).Scan(&exists)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		pending = append(pending, name)
	}
	if len(pending) == 0 {
		return nil
	}

	// Automatic consistent backup (VACUUM INTO) before applying pending migrations on an existing DB.
	if err := backupBeforeMigrations(db, backupDir, backupKeep); err != nil {
		return fmt.Errorf("pre-migration backup: %w", err)
	}

	for _, name := range pending {
		sqlBytes, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		if err := applyMigration(db, name, string(sqlBytes)); err != nil {
			return err
		}
	}
	return nil
}

// applyMigration runs one migration file in a single transaction on a pinned connection.
// foreign_keys is switched OFF for the duration (the PRAGMA is a no-op inside a transaction), which is
// required for table rebuilds; foreign_key_check must come back empty before commit, then it is restored.
func applyMigration(db *sql.DB, name, sqlText string) (err error) {
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migration %s: get connection: %w", name, err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return fmt.Errorf("migration %s: disable foreign keys: %w", name, err)
	}
	defer func() {
		if _, e := conn.ExecContext(ctx, `PRAGMA foreign_keys=ON`); e != nil && err == nil {
			err = fmt.Errorf("migration %s: re-enable foreign keys: %w", name, e)
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", name, err)
	}
	if _, err := tx.Exec(sqlText); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("exec migration %s: %w", name, err)
	}
	rows, err := tx.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("migration %s: foreign_key_check: %w", name, err)
	}
	violated := rows.Next()
	_ = rows.Close()
	if violated {
		_ = tx.Rollback()
		return fmt.Errorf("migration %s: foreign key violations after migration", name)
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name, time.Now().Unix()); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("record migration %s: %w", name, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", name, err)
	}
	return nil
}

// --- Read queries (via readDB pool) ---

func (s *Store) GetUserByNIS(ctx context.Context, nis string) (*User, error) {
	var u User
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, nis, nama, role, kelas, sesi, password_hash, pin_hmac FROM users WHERE LOWER(nis) = LOWER(?)`,
		strings.TrimSpace(nis),
	).Scan(&u.ID, &u.NIS, &u.Nama, &u.Role, &u.Kelas, &u.Sesi, &u.PasswordHash, &u.PinHMAC)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*User, error) {
	var u User
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, nis, nama, role, kelas, sesi, password_hash, pin_hmac FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.NIS, &u.Nama, &u.Role, &u.Kelas, &u.Sesi, &u.PasswordHash, &u.PinHMAC)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) ListExams(ctx context.Context) ([]Exam, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, judul, durasi_menit, mulai, selesai, token, token_active, aturan, settings_json FROM exams ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exams []Exam
	for rows.Next() {
		var e Exam
		var tokActive int
		if err := rows.Scan(&e.ID, &e.Judul, &e.DurasiMenit, &e.Mulai, &e.Selesai, &e.Token, &tokActive, &e.Aturan, &e.SettingsJSON); err != nil {
			return nil, err
		}
		e.TokenActive = tokActive != 0
		exams = append(exams, e)
	}
	return exams, rows.Err()
}

func (s *Store) GetExamByID(ctx context.Context, id int64) (*Exam, error) {
	var e Exam
	var tokActive int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, judul, durasi_menit, mulai, selesai, token, token_active, aturan, settings_json FROM exams WHERE id = ?`, id,
	).Scan(&e.ID, &e.Judul, &e.DurasiMenit, &e.Mulai, &e.Selesai, &e.Token, &tokActive, &e.Aturan, &e.SettingsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	e.TokenActive = tokActive != 0
	return &e, nil
}

func (s *Store) ListQuestionsByExam(ctx context.Context, examID int64) ([]Question, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media, metadata_json
		 FROM questions WHERE exam_id = ? ORDER BY id ASC`, examID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var questions []Question
	for rows.Next() {
		var q Question
		if err := rows.Scan(&q.ID, &q.ExamID, &q.Tipe, &q.Isi, &q.OpsiJSON, &q.Kunci, &q.Poin, &q.GroupID, &q.Media, &q.MetadataJSON); err != nil {
			return nil, err
		}
		questions = append(questions, q)
	}
	return questions, rows.Err()
}

func (s *Store) GetAuthSessionByHash(ctx context.Context, tokenHash string) (*AuthSession, error) {
	var a AuthSession
	err := s.readDB.QueryRowContext(ctx,
		`SELECT token_hash, user_id, exam_id, device_id, perangkat, created_at, last_seen, revoked_reason FROM auth_sessions WHERE token_hash = ?`, tokenHash,
	).Scan(&a.TokenHash, &a.UserID, &a.ExamID, &a.DeviceID, &a.Perangkat, &a.CreatedAt, &a.LastSeen, &a.RevokedReason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) HasAnyData(ctx context.Context) (bool, error) {
	var n int
	if err := s.readDB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM users) + (SELECT COUNT(*) FROM exams)`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

func (s *Store) HasAdmin(ctx context.Context) (bool, error) {
	var n int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateInitialAdmin atomically creates the first admin account only when no admin exists yet.
func (s *Store) CreateInitialAdmin(ctx context.Context, nis, nama, passwordHash string) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return OpError{Err: ErrSetupCompleted}
		}
		_, err := tx.Exec(
			`INSERT INTO users (nis, nama, role, password_hash, pin_hmac) VALUES (?, ?, 'admin', ?, NULL)`,
			nis, nama, passwordHash,
		)
		return err
	})
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := s.readDB.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return val, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO app_settings (key, value) VALUES (?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			key, value,
		)
		return err
	})
}

// EnsureHMACSecret returns override if non-empty (and persists it to app_settings so seed/server
// always stay in sync — fixes audit B3), otherwise reads/generates a 32-byte random hex secret.
func (s *Store) EnsureHMACSecret(ctx context.Context, override string) (string, error) {
	if sVal := strings.TrimSpace(override); sVal != "" {
		if err := s.SetSetting(ctx, "hmac_secret", sVal); err != nil {
			return "", err
		}
		return sVal, nil
	}
	if existing, err := s.GetSetting(ctx, "hmac_secret"); err == nil && existing != "" {
		return existing, nil
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return "", err
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("generate hmac secret: %w", err)
	}
	secret := hex.EncodeToString(buf[:])
	// Use INSERT OR IGNORE so concurrent initializers converge on one secret.
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		_, e := tx.Exec(`INSERT OR IGNORE INTO app_settings (key, value) VALUES ('hmac_secret', ?)`, secret)
		return e
	})
	if err != nil {
		return "", err
	}
	return s.GetSetting(ctx, "hmac_secret")
}

const sessionCols = `id, exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status, skor, violation_count, locked_reason`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSession(row rowScanner) (*ExamSession, error) {
	var es ExamSession
	if err := row.Scan(&es.ID, &es.ExamID, &es.UserID, &es.CreatedAt, &es.StartedAt, &es.DeadlineAt, &es.UrutanSoalJSON, &es.Status, &es.Skor, &es.ViolationCount, &es.LockedReason); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &es, nil
}

func (s *Store) GetExamSession(ctx context.Context, examID, userID int64) (*ExamSession, error) {
	return scanSession(s.readDB.QueryRowContext(ctx,
		`SELECT `+sessionCols+` FROM exam_sessions WHERE exam_id = ? AND user_id = ?`, examID, userID))
}

func (s *Store) GetExamSessionByID(ctx context.Context, sessionID int64) (*ExamSession, error) {
	return scanSession(s.readDB.QueryRowContext(ctx,
		`SELECT `+sessionCols+` FROM exam_sessions WHERE id = ?`, sessionID))
}

func (s *Store) ListAnswersBySession(ctx context.Context, sessionID int64) ([]Answer, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT session_id, question_id, jawaban, seq, updated_at, nilai_manual, catatan_koreksi, koreksi_status
		 FROM answers WHERE session_id = ? ORDER BY question_id ASC`, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var answers []Answer
	for rows.Next() {
		var a Answer
		if err := rows.Scan(&a.SessionID, &a.QuestionID, &a.Jawaban, &a.Seq, &a.UpdatedAt, &a.NilaiManual, &a.CatatanKoreksi, &a.KoreksiStatus); err != nil {
			return nil, err
		}
		answers = append(answers, a)
	}
	return answers, rows.Err()
}

// CountSessionsByStatus returns the number of sessions with the given status.
func (s *Store) CountSessionsByStatus(ctx context.Context, status string) (int64, error) {
	var count int64
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = ?`, status).Scan(&count)
	return count, err
}

func (s *Store) CountActiveExamSessions(ctx context.Context) (int64, error) {
	return s.CountSessionsByStatus(ctx, StatusBerjalan)
}

// ListExpiredRunningSessions only returns sessions that are running (timer started) and past the cutoff.
func (s *Store) ListExpiredRunningSessions(ctx context.Context, cutoffUnix int64) ([]int64, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id FROM exam_sessions WHERE status = 'berjalan' AND deadline_at IS NOT NULL AND deadline_at <= ? ORDER BY deadline_at ASC`,
		cutoffUnix,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// --- Write queries (ALL routed through single-goroutine BatchWriter) ---

func (s *Store) ReplaceAuthSession(ctx context.Context, sess AuthSession) error {
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE auth_sessions SET revoked_reason = 'replaced' WHERE user_id = ? AND revoked_reason = ''`, sess.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO auth_sessions (token_hash, user_id, exam_id, device_id, perangkat, created_at, last_seen, revoked_reason) VALUES (?, ?, ?, ?, ?, ?, ?, '')`,
			sess.TokenHash, sess.UserID, sess.ExamID, sess.DeviceID, sess.Perangkat, sess.CreatedAt, sess.LastSeen,
		)
		return err
	})
	if err == nil && s.lastSeen != nil {
		s.lastSeen.SetLogin(sess.TokenHash, sess.UserID, sess.DeviceID, sess.LastSeen)
	}
	return err
}

// ReplaceAuthSessionWithPolicy enforces single-device takeover protection for students:
//   - Same device_id: immediately replaces old session (marks old session revoked_reason='replaced').
//   - Different device_id: checks effective last_seen (combining DB and in-memory heartbeat map);
//     if active within activeWindowSec, returns ErrNeedsRelease.
//   - Different device_id and quiet > activeWindowSec: allows takeover and marks old session revoked_reason='replaced'.
func (s *Store) ReplaceAuthSessionWithPolicy(ctx context.Context, sess AuthSession, activeWindowSec int64) error {
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var existingToken, existingDevice string
		var existingLastSeen int64
		err := tx.QueryRow(
			`SELECT token_hash, device_id, last_seen FROM auth_sessions WHERE user_id = ? AND revoked_reason = '' ORDER BY last_seen DESC LIMIT 1`,
			sess.UserID,
		).Scan(&existingToken, &existingDevice, &existingLastSeen)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			effectiveSeen := s.lastSeen.EffectiveLastSeen(sess.UserID, existingToken, existingLastSeen)
			sameDevice := existingDevice != "" && sess.DeviceID != "" && existingDevice == sess.DeviceID
			if !sameDevice && (sess.CreatedAt-effectiveSeen) <= activeWindowSec {
				return OpError{Err: ErrNeedsRelease}
			}
		}

		if _, err := tx.Exec(`UPDATE auth_sessions SET revoked_reason = 'replaced' WHERE user_id = ? AND revoked_reason = ''`, sess.UserID); err != nil {
			return err
		}
		_, err = tx.Exec(
			`INSERT INTO auth_sessions (token_hash, user_id, exam_id, device_id, perangkat, created_at, last_seen, revoked_reason) VALUES (?, ?, ?, ?, ?, ?, ?, '')`,
			sess.TokenHash, sess.UserID, sess.ExamID, sess.DeviceID, sess.Perangkat, sess.CreatedAt, sess.LastSeen,
		)
		return err
	})
	if err == nil && s.lastSeen != nil {
		s.lastSeen.SetLogin(sess.TokenHash, sess.UserID, sess.DeviceID, sess.LastSeen)
	}
	return err
}

func (s *Store) UpdateAuthSessionExam(ctx context.Context, tokenHash string, examID int64, nowUnix int64) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(
			`UPDATE auth_sessions SET exam_id = ?, last_seen = ? WHERE token_hash = ? AND revoked_reason = ''`,
			examID, nowUnix, tokenHash,
		)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return OpError{Err: ErrNotFound}
		}
		return nil
	})
}

// FindRunningExamIDForUser returns the exam_id of a student's currently running exam session, or 0 if none.
func (s *Store) FindRunningExamIDForUser(ctx context.Context, userID int64) (int64, error) {
	var examID int64
	err := s.readDB.QueryRowContext(
		ctx,
		`SELECT exam_id FROM exam_sessions WHERE user_id = ? AND status = 'berjalan' ORDER BY id DESC LIMIT 1`,
		userID,
	).Scan(&examID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return examID, err
}

func (s *Store) ReleaseUserAuthSession(ctx context.Context, userID int64) (int64, error) {
	var updated int64
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE auth_sessions SET revoked_reason = 'released' WHERE user_id = ? AND revoked_reason = ''`, userID)
		if err != nil {
			return err
		}
		updated, _ = res.RowsAffected()
		return nil
	})
	if err == nil && s.lastSeen != nil {
		s.lastSeen.DeleteUser(userID)
	}
	return updated, err
}

func (s *Store) LogoutAuthSession(ctx context.Context, tokenHash string, userID int64) error {
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE auth_sessions SET revoked_reason = 'logout' WHERE token_hash = ? AND revoked_reason = ''`, tokenHash)
		return err
	})
	if err == nil && s.lastSeen != nil {
		s.lastSeen.DeleteUser(userID)
	}
	return err
}

// SetExamTokenWithExpiry updates an exam's token gate state, optional new token, and expiration timestamp (0 = no expiry).
// If active is true and the exam's current token is already expired, the caller MUST supply a different token
// (or the auth layer auto-generates one); reusing an expired token is rejected.
func (s *Store) SetExamTokenWithExpiry(ctx context.Context, examID int64, active bool, newToken string, expiresAt int64) (string, error) {
	activeInt := 0
	if active {
		activeInt = 1
	} else {
		expiresAt = 0
	}
	var finalToken string
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var curToken, curSettings string
		qErr := tx.QueryRow(`SELECT token, settings_json FROM exams WHERE id = ?`, examID).Scan(&curToken, &curSettings)
		if errors.Is(qErr, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if qErr != nil {
			return qErr
		}
		nextSettings := MergeTokenExpiresAtIntoSettings(curSettings, expiresAt)
		cleanNew := strings.ToUpper(strings.TrimSpace(newToken))
		if cleanNew != "" {
			finalToken = cleanNew
			_, err := tx.Exec(
				`UPDATE exams SET token_active = ?, token = ?, settings_json = ? WHERE id = ?`,
				activeInt, finalToken, nextSettings, examID,
			)
			return err
		}
		finalToken = curToken
		_, err := tx.Exec(
			`UPDATE exams SET token_active = ?, settings_json = ? WHERE id = ?`,
			activeInt, nextSettings, examID,
		)
		return err
	})
	return finalToken, err
}

func (s *Store) SetExamTokenActive(ctx context.Context, examID int64, active bool, newToken string) error {
	_, err := s.SetExamTokenWithExpiry(ctx, examID, active, newToken, 0)
	return err
}

func (s *Store) InsertGladiReport(ctx context.Context, rep GladiReport) error {
	return s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO gladi_reports (device_id, user_agent, download_ms, download_bytes, save_p50_ms, save_p95_ms, retries, failures, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rep.DeviceID, rep.UserAgent, rep.DownloadMs, rep.DownloadBytes,
			rep.SaveP50Ms, rep.SaveP95Ms, rep.Retries, rep.Failures, rep.CreatedAt,
		)
		return err
	})
}

func (s *Store) ListGladiReports(ctx context.Context) ([]GladiReport, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, device_id, user_agent, download_ms, download_bytes, save_p50_ms, save_p95_ms, retries, failures, created_at
		 FROM gladi_reports ORDER BY id DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []GladiReport
	for rows.Next() {
		var r GladiReport
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.UserAgent, &r.DownloadMs, &r.DownloadBytes, &r.SaveP50Ms, &r.SaveP95Ms, &r.Retries, &r.Failures, &r.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Store) ClearGladiReports(ctx context.Context) (int64, error) {
	var deleted int64
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM gladi_reports`)
		if err != nil {
			return err
		}
		deleted, _ = res.RowsAffected()
		return nil
	})
	return deleted, err
}

// UpdateLastSeen records last_seen in memory; flushed to SQLite periodically and on shutdown.
func (s *Store) UpdateLastSeen(_ context.Context, tokenHash string, userID int64, nowUnix int64) error {
	if s.lastSeen != nil {
		s.lastSeen.Touch(tokenHash, userID, nowUnix)
		return nil
	}
	return nil
}

// CreateExamSession inserts a session in status 'menunggu_siap' (timer not started: started_at/deadline_at NULL)
// idempotently via BatchWriter. If (exam_id, user_id) already exists, returns the existing session unchanged.
func (s *Store) CreateExamSession(ctx context.Context, sess ExamSession) (*ExamSession, error) {
	var out *ExamSession
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT OR IGNORE INTO exam_sessions (exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status)
			 VALUES (?, ?, ?, NULL, NULL, ?, 'menunggu_siap')`,
			sess.ExamID, sess.UserID, sess.CreatedAt, sess.UrutanSoalJSON,
		)
		if err != nil {
			return err
		}
		out, err = scanSession(tx.QueryRow(
			`SELECT `+sessionCols+` FROM exam_sessions WHERE exam_id = ? AND user_id = ?`,
			sess.ExamID, sess.UserID,
		))
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// MarkSessionReady is idempotent. On the first call for a 'menunggu_siap' session it sets
// started_at = now, deadline_at = now + exam duration and status 'berjalan' (only inside the exam window).
// Later calls return the stored values unchanged.
func (s *Store) MarkSessionReady(ctx context.Context, sessionID, userID, nowUnix int64) (*ExamSession, error) {
	var out *ExamSession
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		cur, err := scanSession(tx.QueryRow(`SELECT `+sessionCols+` FROM exam_sessions WHERE id = ?`, sessionID))
		if errors.Is(err, ErrNotFound) {
			return OpError{Err: ErrNotFound}
		}
		if err != nil {
			return err
		}
		if cur.UserID != userID {
			return OpError{Err: ErrForbidden}
		}
		if cur.Status == StatusMenungguSiap {
			var durMin int
			var mulai, selesai int64
			var settingsJSON string
			if err := tx.QueryRow(`SELECT durasi_menit, mulai, selesai, settings_json FROM exams WHERE id = ?`, cur.ExamID).Scan(&durMin, &mulai, &selesai, &settingsJSON); err != nil {
				return err
			}
			var studentSesi int
			_ = tx.QueryRow(`SELECT sesi FROM users WHERE id = ?`, userID).Scan(&studentSesi)
			if winErr := CheckExamAccessWindow(mulai, selesai, settingsJSON, studentSesi, nowUnix); winErr != nil {
				return OpError{Err: winErr}
			}
			deadline := nowUnix + int64(durMin)*60
			if _, err := tx.Exec(
				`UPDATE exam_sessions SET started_at = ?, deadline_at = ?, status = 'berjalan' WHERE id = ? AND status = 'menunggu_siap'`,
				nowUnix, deadline, sessionID,
			); err != nil {
				return err
			}
			cur.StartedAt = sql.NullInt64{Int64: nowUnix, Valid: true}
			cur.DeadlineAt = sql.NullInt64{Int64: deadline, Valid: true}
			cur.Status = StatusBerjalan
		}
		out = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteStaleWaitingSessions cancels sessions stuck in 'menunggu_siap' since before cutoff.
// They hold no answers (answers are rejected before /ready), so deleting lets the student start again cleanly.
func (s *Store) DeleteStaleWaitingSessions(ctx context.Context, cutoffUnix int64) (int64, error) {
	var n int64
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`DELETE FROM exam_sessions WHERE status = 'menunggu_siap' AND created_at <= ?`, cutoffUnix)
		if err != nil {
			return err
		}
		n, _ = res.RowsAffected()
		return nil
	})
	return n, err
}

type AnswerInput struct {
	QuestionID int64  `json:"question_id"`
	Jawaban    string `json:"jawaban"`
	Seq        int64  `json:"seq"`
}

type AnswerApplyResult struct {
	QuestionID int64 `json:"question_id"`
	Applied    bool  `json:"applied"`
	Seq        int64 `json:"seq"`
}

func validateAnswerInputs(items []AnswerInput, maxAnswerLen int) error {
	for _, item := range items {
		if item.Seq < 1 {
			return ErrInvalidSeq
		}
		if maxAnswerLen > 0 && utf8.RuneCountInString(item.Jawaban) > maxAnswerLen {
			return ErrAnswerTooLong
		}
	}
	return nil
}

// applyAnswersTx upserts each answer only when item.Seq > stored seq (or no row yet).
// Equal or stale seq values are ignored without error and return applied=false with stored seq.
func applyAnswersTx(tx *sql.Tx, sessionID int64, items []AnswerInput, nowUnix int64) ([]AnswerApplyResult, int, error) {
	results := make([]AnswerApplyResult, 0, len(items))
	appliedCount := 0
	for _, item := range items {
		var curSeq int64
		qErr := tx.QueryRow(
			`SELECT seq FROM answers WHERE session_id = ? AND question_id = ?`,
			sessionID, item.QuestionID,
		).Scan(&curSeq)
		if qErr != nil && !errors.Is(qErr, sql.ErrNoRows) {
			return nil, 0, qErr
		}
		if errors.Is(qErr, sql.ErrNoRows) {
			if _, execErr := tx.Exec(
				`INSERT INTO answers (session_id, question_id, jawaban, seq, updated_at) VALUES (?, ?, ?, ?, ?)`,
				sessionID, item.QuestionID, item.Jawaban, item.Seq, nowUnix,
			); execErr != nil {
				return nil, 0, execErr
			}
			appliedCount++
			results = append(results, AnswerApplyResult{QuestionID: item.QuestionID, Applied: true, Seq: item.Seq})
			continue
		}
		if item.Seq > curSeq {
			if _, execErr := tx.Exec(
				`UPDATE answers SET jawaban = ?, seq = ?, updated_at = ? WHERE session_id = ? AND question_id = ?`,
				item.Jawaban, item.Seq, nowUnix, sessionID, item.QuestionID,
			); execErr != nil {
				return nil, 0, execErr
			}
			appliedCount++
			results = append(results, AnswerApplyResult{QuestionID: item.QuestionID, Applied: true, Seq: item.Seq})
		} else {
			results = append(results, AnswerApplyResult{QuestionID: item.QuestionID, Applied: false, Seq: curSeq})
		}
	}
	return results, appliedCount, nil
}

// UpsertAnswers validates session ownership, status, deadline (+ toleranceSec), seq >= 1, and maxAnswerLen,
// then applies answers monotonically by seq inside the single writer batch transaction.
func (s *Store) UpsertAnswers(ctx context.Context, sessionID, userID int64, items []AnswerInput, nowUnix, toleranceSec int64, maxAnswerLen int) (results []AnswerApplyResult, saved int, remaining int64, err error) {
	if err := validateAnswerInputs(items, maxAnswerLen); err != nil {
		return nil, 0, 0, err
	}
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var ownerID int64
		var deadline sql.NullInt64
		var status, lockedReason string
		qErr := tx.QueryRow(
			`SELECT user_id, deadline_at, status, locked_reason FROM exam_sessions WHERE id = ?`, sessionID,
		).Scan(&ownerID, &deadline, &status, &lockedReason)
		if errors.Is(qErr, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if qErr != nil {
			return qErr
		}
		if ownerID != userID {
			return OpError{Err: ErrForbidden}
		}
		if status == StatusMenungguSiap {
			return OpError{Err: ErrSessionNotReady}
		}
		if lockedReason != "" {
			return OpError{Err: ErrSessionLocked}
		}
		if status != StatusBerjalan || !deadline.Valid || nowUnix > deadline.Int64+toleranceSec {
			return OpError{Err: ErrSessionClosed}
		}
		deadlineAt := deadline.Int64

		var applyErr error
		results, saved, applyErr = applyAnswersTx(tx, sessionID, items, nowUnix)
		if applyErr != nil {
			return applyErr
		}

		remaining = deadlineAt - nowUnix
		if remaining < 0 {
			remaining = 0
		}
		return nil
	})
	return results, saved, remaining, err
}

// SubmitSession idempotently saves any optional final answers (using the same seq rules) and
// grades auto-gradable answers inside ONE atomic transaction before closing the session.
func (s *Store) SubmitSession(ctx context.Context, sessionID, userID int64, checkOwner bool, finalAnswers []AnswerInput, nowUnix, toleranceSec int64, maxAnswerLen int) (skor float64, status string, results []AnswerApplyResult, err error) {
	if len(finalAnswers) > 0 {
		if err := validateAnswerInputs(finalAnswers, maxAnswerLen); err != nil {
			return 0, "", nil, err
		}
	}
	err = s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		var ownerID, examID int64
		var curStatus string
		var curSkor sql.NullFloat64
		var deadline sql.NullInt64
		qErr := tx.QueryRow(
			`SELECT user_id, exam_id, status, skor, deadline_at FROM exam_sessions WHERE id = ?`, sessionID,
		).Scan(&ownerID, &examID, &curStatus, &curSkor, &deadline)
		if errors.Is(qErr, sql.ErrNoRows) {
			return OpError{Err: ErrNotFound}
		}
		if qErr != nil {
			return qErr
		}
		if checkOwner && ownerID != userID {
			return OpError{Err: ErrForbidden}
		}
		if curStatus == StatusMenungguSiap {
			return OpError{Err: ErrSessionNotReady}
		}
		if curStatus == StatusSelesai || curStatus == StatusMenungguKoreksi {
			status = curStatus
			if curSkor.Valid {
				skor = curSkor.Float64
			}
			return nil
		}

		if len(finalAnswers) > 0 {
			if !deadline.Valid || nowUnix <= deadline.Int64+toleranceSec {
				var applyErr error
				results, _, applyErr = applyAnswersTx(tx, sessionID, finalAnswers, nowUnix)
				if applyErr != nil {
					return applyErr
				}
			}
		}

		// Auto-grade only auto-gradable question types (pilihan_ganda / legacy pg).
		var total float64
		scoreErr := tx.QueryRow(
			`SELECT COALESCE(SUM(q.poin), 0)
			 FROM answers a
			 JOIN questions q ON q.id = a.question_id
			 WHERE a.session_id = ?
			   AND q.exam_id = ?
			   AND q.tipe IN ('pilihan_ganda', 'pg')
			   AND UPPER(TRIM(a.jawaban)) = UPPER(TRIM(q.kunci))`,
			sessionID, examID,
		).Scan(&total)
		if scoreErr != nil {
			return scoreErr
		}

		var essayCount int
		if err := tx.QueryRow(
			`SELECT COUNT(*) FROM questions WHERE exam_id = ? AND tipe = 'esai'`, examID,
		).Scan(&essayCount); err != nil {
			return err
		}

		nextStatus := StatusSelesai
		if essayCount > 0 {
			nextStatus = StatusMenungguKoreksi
			if _, err := tx.Exec(
				`UPDATE answers SET koreksi_status = 'menunggu'
				 WHERE session_id = ? AND question_id IN (SELECT id FROM questions WHERE exam_id = ? AND tipe = 'esai')`,
				sessionID, examID,
			); err != nil {
				return err
			}
		}

		if _, updErr := tx.Exec(
			`UPDATE exam_sessions SET status = ?, skor = ? WHERE id = ?`,
			nextStatus, total, sessionID,
		); updErr != nil {
			return updErr
		}
		skor = total
		status = nextStatus
		return nil
	})
	return skor, status, results, err
}
