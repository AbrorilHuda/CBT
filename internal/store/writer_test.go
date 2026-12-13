package store

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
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
			StartedAt:      now,
			DeadlineAt:     now + 3600,
			UrutanSoalJSON: "[]",
			Status:         "berjalan",
		})
		if err != nil {
			t.Fatalf("create session: %v", err)
		}
		sessionIDs = append(sessionIDs, sess.ID)
	}
	return examID, sessionIDs
}

func TestBatchWriterConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(Config{
		DBPath:        filepath.Join(dir, "concurrent.db"),
		SyncMode:      "normal",
		BatchSize:     50,
		BatchInterval: 20 * time.Millisecond,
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
				_, _, err := st.UpsertAnswers(ctx, sessionID, uid, []AnswerInput{
					{QuestionID: q, Jawaban: "A"},
				}, now, 5)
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
		t.Fatalf("expected batching to group concurrent writes, got avg_batch_size=%.2f", stats.AvgBatchSize)
	}
}

func TestBatchWriterGracefulShutdownFlushesQueue(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "shutdown.db")

	// Use a very long flush interval (5s) so queued writes rely on Close() to flush immediately.
	st, err := Open(Config{
		DBPath:        dbPath,
		SyncMode:      "full",
		BatchSize:     500,
		BatchInterval: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	_, sessionIDs := seedBasicExam(t, st, 1, 30)
	sid := sessionIDs[0]
	now := time.Now().Unix()

	const numWrites = 30
	var wg sync.WaitGroup
	errs := make(chan error, numWrites)
	for q := int64(1); q <= numWrites; q++ {
		wg.Add(1)
		go func(qid int64) {
			defer wg.Done()
			_, _, err := st.UpsertAnswers(context.Background(), sid, 1, []AnswerInput{
				{QuestionID: qid, Jawaban: "B"},
			}, now, 5)
			if err != nil {
				errs <- err
			}
		}(q)
	}

	// Give goroutines a moment to enqueue into the writer channel before shutdown.
	time.Sleep(50 * time.Millisecond)

	// Close must drain & commit all queued writes without waiting 5 seconds or losing data.
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatalf("write failed during graceful shutdown: %v", err)
	}

	// Reopen DB and confirm all 30 answers are durably stored.
	st2, err := Open(Config{DBPath: dbPath, SyncMode: "normal"})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()

	var count int
	if err := st2.ReadDB().QueryRow(`SELECT COUNT(*) FROM answers WHERE session_id = ?`, sid).Scan(&count); err != nil {
		t.Fatalf("count answers after reopen: %v", err)
	}
	if count != numWrites {
		t.Fatalf("expected %d answers persisted on graceful shutdown, got %d", numWrites, count)
	}
}
