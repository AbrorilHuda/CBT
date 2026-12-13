package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"cat-aida/migrations"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

type Config struct {
	DBPath           string
	SyncMode         string // "normal" or "full"
	BusyTimeoutMs    int
	ReadMaxOpenConns int
}

type Store struct {
	writeDB  *sql.DB
	readDB   *sql.DB
	syncMode string
}

func Open(cfg Config) (*Store, error) {
	if cfg.DBPath == "" {
		return nil, errors.New("db path is required")
	}
	syncMode := strings.ToUpper(strings.TrimSpace(cfg.SyncMode))
	if syncMode == "" {
		syncMode = "NORMAL"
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

	if err := runMigrations(writeDB); err != nil {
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

	return &Store{
		writeDB:  writeDB,
		readDB:   readDB,
		syncMode: syncMode,
	}, nil
}

func (s *Store) Close() error {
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

func runMigrations(db *sql.DB) error {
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

	for _, name := range files {
		var exists int
		err := db.QueryRow(`SELECT 1 FROM schema_migrations WHERE version = ?`, name).Scan(&exists)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check migration %s: %w", name, err)
		}

		sqlBytes, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.Exec(string(sqlBytes)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %s: %w", name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name, time.Now().Unix()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// --- Read queries (via readDB pool) ---

func (s *Store) GetUserByNIS(ctx context.Context, nis string) (*User, error) {
	var u User
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, nis, nama, role, password_hash FROM users WHERE nis = ?`, nis,
	).Scan(&u.ID, &u.NIS, &u.Nama, &u.Role, &u.PasswordHash)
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
		`SELECT id, nis, nama, role, password_hash FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.NIS, &u.Nama, &u.Role, &u.PasswordHash)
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
		`SELECT id, judul, durasi_menit, mulai, selesai, token, settings_json FROM exams ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exams []Exam
	for rows.Next() {
		var e Exam
		if err := rows.Scan(&e.ID, &e.Judul, &e.DurasiMenit, &e.Mulai, &e.Selesai, &e.Token, &e.SettingsJSON); err != nil {
			return nil, err
		}
		exams = append(exams, e)
	}
	return exams, rows.Err()
}

func (s *Store) GetExamByID(ctx context.Context, id int64) (*Exam, error) {
	var e Exam
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, judul, durasi_menit, mulai, selesai, token, settings_json FROM exams WHERE id = ?`, id,
	).Scan(&e.ID, &e.Judul, &e.DurasiMenit, &e.Mulai, &e.Selesai, &e.Token, &e.SettingsJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) ListQuestionsByExam(ctx context.Context, examID int64) ([]Question, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, exam_id, tipe, isi, opsi_json, kunci, poin, group_id, media
		 FROM questions WHERE exam_id = ? ORDER BY id ASC`, examID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var questions []Question
	for rows.Next() {
		var q Question
		if err := rows.Scan(&q.ID, &q.ExamID, &q.Tipe, &q.Isi, &q.OpsiJSON, &q.Kunci, &q.Poin, &q.GroupID, &q.Media); err != nil {
			return nil, err
		}
		questions = append(questions, q)
	}
	return questions, rows.Err()
}

func (s *Store) GetAuthSessionByHash(ctx context.Context, tokenHash string) (*AuthSession, error) {
	var a AuthSession
	err := s.readDB.QueryRowContext(ctx,
		`SELECT token_hash, user_id, perangkat, created_at, last_seen FROM auth_sessions WHERE token_hash = ?`, tokenHash,
	).Scan(&a.TokenHash, &a.UserID, &a.Perangkat, &a.CreatedAt, &a.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) GetExamSession(ctx context.Context, examID, userID int64) (*ExamSession, error) {
	var es ExamSession
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, exam_id, user_id, started_at, deadline_at, urutan_soal_json, status, skor
		 FROM exam_sessions WHERE exam_id = ? AND user_id = ?`, examID, userID,
	).Scan(&es.ID, &es.ExamID, &es.UserID, &es.StartedAt, &es.DeadlineAt, &es.UrutanSoalJSON, &es.Status, &es.Skor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &es, nil
}

func (s *Store) GetExamSessionByID(ctx context.Context, sessionID int64) (*ExamSession, error) {
	var es ExamSession
	err := s.readDB.QueryRowContext(ctx,
		`SELECT id, exam_id, user_id, started_at, deadline_at, urutan_soal_json, status, skor
		 FROM exam_sessions WHERE id = ?`, sessionID,
	).Scan(&es.ID, &es.ExamID, &es.UserID, &es.StartedAt, &es.DeadlineAt, &es.UrutanSoalJSON, &es.Status, &es.Skor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &es, nil
}

func (s *Store) ListAnswersBySession(ctx context.Context, sessionID int64) ([]Answer, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT session_id, question_id, jawaban, updated_at FROM answers WHERE session_id = ? ORDER BY question_id ASC`, sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var answers []Answer
	for rows.Next() {
		var a Answer
		if err := rows.Scan(&a.SessionID, &a.QuestionID, &a.Jawaban, &a.UpdatedAt); err != nil {
			return nil, err
		}
		answers = append(answers, a)
	}
	return answers, rows.Err()
}

func (s *Store) CountActiveExamSessions(ctx context.Context) (int64, error) {
	var count int64
	err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM exam_sessions WHERE status = 'berjalan'`).Scan(&count)
	return count, err
}

// --- Write queries (routed via single writer; upgraded to batch writer in Tahap 2) ---

func (s *Store) ReplaceAuthSession(ctx context.Context, sess AuthSession) error {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_sessions WHERE user_id = ?`, sess.UserID); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO auth_sessions (token_hash, user_id, perangkat, created_at, last_seen) VALUES (?, ?, ?, ?, ?)`,
		sess.TokenHash, sess.UserID, sess.Perangkat, sess.CreatedAt, sess.LastSeen,
	); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// CreateExamSession inserts an exam session idempotently. If (exam_id, user_id) already exists,
// it returns the existing session without modifying urutan_soal_json or deadline_at.
func (s *Store) CreateExamSession(ctx context.Context, sess ExamSession) (*ExamSession, error) {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO exam_sessions (exam_id, user_id, started_at, deadline_at, urutan_soal_json, status)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		sess.ExamID, sess.UserID, sess.StartedAt, sess.DeadlineAt, sess.UrutanSoalJSON, sess.Status,
	)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	var out ExamSession
	err = tx.QueryRowContext(ctx,
		`SELECT id, exam_id, user_id, started_at, deadline_at, urutan_soal_json, status, skor
		 FROM exam_sessions WHERE exam_id = ? AND user_id = ?`,
		sess.ExamID, sess.UserID,
	).Scan(&out.ID, &out.ExamID, &out.UserID, &out.StartedAt, &out.DeadlineAt, &out.UrutanSoalJSON, &out.Status, &out.Skor)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &out, nil
}
