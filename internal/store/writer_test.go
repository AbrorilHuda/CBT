package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"cat-aida/internal/metrics"
)

func seedBasicExam(t *testing.T, st *Store, numStudents, numQuestions int) (examID int64, sessionIDs []int64) {
	t.Helper()
	db := st.WriteDB()
	now := time.Now().Unix()

	res, err := db.Exec(
		`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token) VALUES ('Bench', 60, ?, ?, 'TOK')`,
		now-60, now+3600,
	)
	if err != nil {
		t.Fatalf("insert exam: %v", err)
	}
	examID, _ = res.LastInsertId()

	for q := 1; q <= numQuestions; q++ {
		if _, err := db.Exec(
			`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin) VALUES (?, 'pg', 'Q', '[]', 'A', 10)`,
			examID,
		); err != nil {
			t.Fatalf("insert question: %v", err)
		}
	}

	ctx := context.Background()
	for i := 1; i <= numStudents; i++ {
		uRes, err := db.Exec(`INSERT INTO users (nis, nama, role) VALUES (?, 'Murid', 'murid')`, fmt.Sprintf("U%04d", i))
		if err != nil {
			t.Fatalf("insert user: %v", err)
		}
		uid, _ := uRes.LastInsertId()
		sess, err := st.CreateExamSession(ctx, ExamSession{
			ExamID:         examID,
			UserID:         uid,
			CreatedAt:      now,
			UrutanSoalJSON: "[]",
		})
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		if _, err := st.MarkSessionReady(ctx, sess.ID, uid, now); err != nil {
			t.Fatalf("mark session ready: %v", err)
		}
		sessionIDs = append(sessionIDs, sess.ID)
	}
	return examID, sessionIDs
}

func TestBatchWriterIdleLowLatency(t *testing.T) {
	dir := t.TempDir()
	reg := metrics.NewRegistry()
	st, err := Open(Config{
		DBPath:      filepath.Join(dir, "idle.db"),
		SyncMode:    "normal",
		BatchSize:   200,
		BatchLinger: 0,
		Metrics:     reg,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	_, sessionIDs := seedBasicExam(t, st, 1, 10)
	sid := sessionIDs[0]
	now := time.Now().Unix()

	start := time.Now()
	for q := int64(1); q <= 10; q++ {
		_, _, _, err := st.UpsertAnswers(context.Background(), sid, 1, []AnswerInput{
			{QuestionID: q, Jawaban: "A", Seq: 1},
		}, now, 5, 5000)
		if err != nil {
			t.Fatalf("upsert q=%d: %v", q, err)
		}
	}
	elapsed := time.Since(start)
	// With fixed 50ms timer, 10 sequential writes would take >= 500ms.
	// With adaptive group commit (linger=0), 10 sequential writes should finish well under 250ms.
	if elapsed >= 250*time.Millisecond {
		t.Fatalf("expected adaptive group commit idle writes to be fast (<250ms for 10 writes), took %s", elapsed)
	}

	stats := st.WriterStats()
	if stats.QueueWait.Count < 10 || stats.CommitDur.Count < 10 {
		t.Fatalf("expected writer histograms to record >=10 ops, got queue_wait=%+v commit=%+v", stats.QueueWait, stats.CommitDur)
	}
}

func TestBatchWriterConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	reg := metrics.NewRegistry()
	st, err := Open(Config{
		DBPath:      filepath.Join(dir, "concurrent.db"),
		SyncMode:    "full",
		BatchSize:   50,
		BatchLinger: 0,
		Metrics:     reg,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	const numStudents = 40
	const numQuestions = 20
	_, sessionIDs := seedBasicExam(t, st, numStudents, numQuestions)

	var wg sync.WaitGroup
	errCh := make(chan error, numStudents*numQuestions)
	now := time.Now().Unix()

	for idx, sid := range sessionIDs {
		userID := int64(idx + 1)
		wg.Add(1)
		go func(sessionID, uid int64) {
			defer wg.Done()
			ctx := context.Background()
			for q := int64(1); q <= numQuestions; q++ {
				_, _, _, err := st.UpsertAnswers(ctx, sessionID, uid, []AnswerInput{
					{QuestionID: q, Jawaban: "A", Seq: 1},
				}, now, 5, 5000)
				if err != nil {
					errCh <- err
					return
				}
			}
		}(sid, userID)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent upsert error: %v", err)
	}

	var totalRows int
	if err := st.ReadDB().QueryRow(`SELECT COUNT(*) FROM answers`).Scan(&totalRows); err != nil {
		t.Fatalf("count answers: %v", err)
	}
	expected := numStudents * numQuestions
	if totalRows != expected {
		t.Fatalf("expected %d saved answers, got %d", expected, totalRows)
	}

	stats := st.WriterStats()
	if stats.TotalBatches == 0 || stats.TotalOps < int64(expected) {
		t.Fatalf("unexpected writer stats: %+v", stats)
	}
	if stats.AvgBatchSize <= 1.0 {
		t.Fatalf("expected adaptive group commit to coalesce concurrent writes, got avg_batch_size=%.2f", stats.AvgBatchSize)
	}
}

func TestBatchWriterGracefulShutdownFlushesQueue(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "shutdown.db")

	// Use a long linger (5s) so queued writes rely on Close() to flush immediately.
	st, err := Open(Config{
		DBPath:      dbPath,
		SyncMode:    "full",
		BatchSize:   500,
		BatchLinger: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	// Seed directly via writeDB so we don't wait 5s on setup.
	now := time.Now().Unix()
	_, err = st.WriteDB().Exec(`INSERT INTO exams (judul, durasi_menit, mulai, selesai, token) VALUES ('E', 60, ?, ?, 'T')`, now-60, now+3600)
	if err != nil {
		t.Fatalf("insert exam: %v", err)
	}
	_, err = st.WriteDB().Exec(`INSERT INTO users (nis, nama, role) VALUES ('U1', 'M1', 'murid')`)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	for q := 1; q <= 30; q++ {
		if _, err := st.WriteDB().Exec(`INSERT INTO questions (exam_id, tipe, isi, opsi_json, kunci, poin) VALUES (1, 'pg', 'Q', '[]', 'A', 1)`); err != nil {
			t.Fatalf("insert q: %v", err)
		}
	}
	_, err = st.WriteDB().Exec(`INSERT INTO exam_sessions (exam_id, user_id, created_at, started_at, deadline_at, urutan_soal_json, status) VALUES (1, 1, ?, ?, ?, '[]', 'berjalan')`, now, now, now+3600)
	if err != nil {
		t.Fatalf("insert session: %v", err)
	}

	const numWrites = 30
	var wg sync.WaitGroup
	errs := make(chan error, numWrites)
	for q := int64(1); q <= numWrites; q++ {
		wg.Add(1)
		go func(qid int64) {
			defer wg.Done()
			_, _, _, err := st.UpsertAnswers(context.Background(), 1, 1, []AnswerInput{
				{QuestionID: qid, Jawaban: "B", Seq: 1},
			}, now, 5, 5000)
			if err != nil {
				errs <- err
			}
		}(q)
	}

	// Give goroutines a moment to enqueue into the writer channel before shutdown.
	time.Sleep(50 * time.Millisecond)

	// Close must drain & commit all queued writes without waiting 5 seconds or losing data.
	closeStart := time.Now()
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	if time.Since(closeStart) > 2*time.Second {
		t.Fatalf("expected Close() to flush immediately, took %s", time.Since(closeStart))
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("write failed during graceful shutdown: %v", err)
	}

	// Reopen DB and confirm all 30 answers are durably stored.
	st2, err := Open(Config{DBPath: dbPath, SyncMode: "full"})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()

	var count int
	if err := st2.ReadDB().QueryRow(`SELECT COUNT(*) FROM answers WHERE session_id = 1`).Scan(&count); err != nil {
		t.Fatalf("count answers after reopen: %v", err)
	}
	if count != numWrites {
		t.Fatalf("expected %d answers persisted on graceful shutdown, got %d", numWrites, count)
	}
}

func TestBatchWriterCommitFailureReturnsErrorToAll(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(Config{
		DBPath:      filepath.Join(dir, "commit_fail.db"),
		SyncMode:    "full",
		BatchSize:   50,
		BatchLinger: 30 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	simulatedErr := errors.New("simulated disk full on commit")
	st.writer.commitFn = func(tx *sql.Tx) error {
		_ = tx.Rollback()
		return simulatedErr
	}

	const n = 10
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			err := st.writer.Enqueue(context.Background(), func(tx *sql.Tx) error {
				_, e := tx.Exec(`INSERT INTO users (nis, nama, role) VALUES (?, 'Test', 'murid')`, fmt.Sprintf("FAIL%02d", idx))
				return e
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, simulatedErr) {
			t.Fatalf("expected simulated commit error for every item in batch, got %v", err)
		}
	}

	var count int
	if err := st.ReadDB().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		t.Fatalf("count users: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 committed rows after commit failure, got %d", count)
	}
	if st.WriterStats().TotalErrors < n {
		t.Fatalf("expected TotalErrors >= %d, got %d", n, st.WriterStats().TotalErrors)
	}
}
