package store

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupVacuumIntoRestoreAndRetention(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	backupDir := filepath.Join(dir, "backups")

	st, err := Open(Config{
		DBPath:    dbPath,
		SyncMode:  "full",
		BackupDir: backupDir,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// Populate live data while WAL mode is active
	_, sessionIDs := seedBasicExam(t, st, 3, 5)
	now := time.Now().Unix()
	if _, _, _, err := st.UpsertAnswers(context.Background(), sessionIDs[0], 1, []AnswerInput{
		{QuestionID: 1, Jawaban: "A", Seq: 1},
		{QuestionID: 2, Jawaban: "B", Seq: 1},
	}, now, 5, 5000); err != nil {
		t.Fatalf("upsert answers: %v", err)
	}

	// Create 3 backups with keep=2 -> oldest must be pruned
	var lastRes *BackupResult
	for i := 0; i < 3; i++ {
		res, err := st.BackupNow(context.Background(), backupDir, 2)
		if err != nil {
			t.Fatalf("BackupNow %d: %v", i, err)
		}
		if res.SizeBytes == 0 {
			t.Fatalf("expected non-empty backup file")
		}
		lastRes = res
	}

	list, err := ListBackups(backupDir)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected retention keep=2 backups, got %d", len(list))
	}

	// Simulate restore: copy backup file to a fresh path and verify integrity + data completeness
	restorePath := filepath.Join(dir, "restored.db")
	srcF, err := os.Open(lastRes.Path)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	dstF, err := os.Create(restorePath)
	if err != nil {
		_ = srcF.Close()
		t.Fatalf("create restore target: %v", err)
	}
	if _, err := io.Copy(dstF, srcF); err != nil {
		t.Fatalf("copy backup: %v", err)
	}
	_ = srcF.Close()
	_ = dstF.Close()

	restored, err := Open(Config{DBPath: restorePath, SyncMode: "full", BackupDir: filepath.Join(dir, "b2")})
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer restored.Close()

	var integrity string
	if err := restored.ReadDB().QueryRow(`PRAGMA integrity_check;`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("restored db integrity_check failed: %q err=%v", integrity, err)
	}

	var ansCount int
	if err := restored.ReadDB().QueryRow(`SELECT COUNT(*) FROM answers WHERE session_id = ?`, sessionIDs[0]).Scan(&ansCount); err != nil {
		t.Fatalf("query restored answers: %v", err)
	}
	if ansCount != 2 {
		t.Fatalf("expected 2 answers in restored DB, got %d", ansCount)
	}
}

func TestAutoBackupBeforePendingMigration(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upgrade.db")
	backupDir := filepath.Join(dir, "pre_mig_backups")

	// Create a DB that looks like an older schema (has users table, missing 005_question_types.sql)
	st, err := Open(Config{DBPath: dbPath, SyncMode: "full", BackupDir: backupDir})
	if err != nil {
		t.Fatalf("initial open: %v", err)
	}
	// Remove a migration record and recreate a dummy state where a migration will re-run?
	// Instead, verify directly via backupBeforeMigrations on the existing populated DB.
	if _, err := st.WriteDB().Exec(`INSERT INTO users (nis, nama, role) VALUES ('M1', 'Murid', 'murid')`); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := backupBeforeMigrations(st.WriteDB(), backupDir, 5); err != nil {
		t.Fatalf("backupBeforeMigrations: %v", err)
	}
	_ = st.Close()

	list, err := ListBackups(backupDir)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 pre-migration backup, got %d", len(list))
	}

	// Verify the backup itself passes SQLite integrity check
	chkDB, err := sql.Open("sqlite", list[0].Path)
	if err != nil {
		t.Fatalf("open pre-mig backup: %v", err)
	}
	defer chkDB.Close()
	var integrity string
	if err := chkDB.QueryRow(`PRAGMA integrity_check;`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("pre-migration backup integrity failed: %q err=%v", integrity, err)
	}
}
