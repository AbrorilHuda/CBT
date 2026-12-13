package store

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatalf("open %s: %v", src, err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create %s: %v", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatalf("copy %s -> %s: %v", src, dst, err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("close %s: %v", dst, err)
	}
}

func TestMigrateFromIter1SnapshotFixture(t *testing.T) {
	fixture := filepath.Join("testdata", "iter1_snapshot.db")
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "migrated.db")
	backupDir := filepath.Join(dir, "pre_mig_backup")
	copyFile(t, fixture, dbPath)

	st, err := Open(Config{
		DBPath:    dbPath,
		SyncMode:  "full",
		BackupDir: backupDir,
	})
	if err != nil {
		t.Fatalf("Open(iter1_snapshot.db) failed: %v", err)
	}
	defer st.Close()

	// 1. Pre-migration backup must have been created automatically
	backups, err := ListBackups(backupDir)
	if err != nil || len(backups) == 0 {
		t.Fatalf("expected automatic pre-migration backup, got %d err=%v", len(backups), err)
	}

	// 2. Role 'proktor' must now be insertable without CHECK failure (B1)
	if _, err := st.WriteDB().Exec(`INSERT INTO users (nis, nama, role, password_hash) VALUES ('prok1', 'Proktor Ruang 1', 'proktor', '$2a$10$hash')`); err != nil {
		t.Fatalf("expected inserting role='proktor' to succeed after migrating iter1 DB: %v", err)
	}

	// 3. Verify CHECK constraints were removed from users, exam_sessions, answers (validated in Go instead)
	for _, tbl := range []string{"users", "exam_sessions", "answers"} {
		var ddl string
		if err := st.ReadDB().QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&ddl); err != nil {
			t.Fatalf("read ddl %s: %v", tbl, err)
		}
		if strings.Contains(strings.ToUpper(ddl), "CHECK(") || strings.Contains(strings.ToUpper(ddl), "CHECK (") {
			t.Fatalf("expected table %s to have no CHECK constraint after migration 006, got: %s", tbl, ddl)
		}
	}

	// 4. Existing iter1 data must remain intact and legacy 'pg' normalized to 'pilihan_ganda'
	ctx := context.Background()
	qs, err := st.ListQuestionsByExam(ctx, 1)
	if err != nil || len(qs) != 2 {
		t.Fatalf("expected 2 migrated questions, got %d err=%v", len(qs), err)
	}
	if qs[0].Tipe != QuestionTypePG {
		t.Fatalf("expected legacy 'pg' migrated to %q, got %q", QuestionTypePG, qs[0].Tipe)
	}
	sess, err := st.GetExamSession(ctx, 1, 2)
	if err != nil || sess.Status != StatusBerjalan || !sess.DeadlineAt.Valid {
		t.Fatalf("expected existing running session preserved, got %+v err=%v", sess, err)
	}
	ans, err := st.ListAnswersBySession(ctx, sess.ID)
	if err != nil || len(ans) != 1 || ans[0].Jawaban != "A" {
		t.Fatalf("expected existing answer preserved, got %+v err=%v", ans, err)
	}
}

func TestPINSecretValidAfterRestartAndBackupRestore(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	backupDir := filepath.Join(dir, "backups")

	computeHMAC := func(pin, secret string) string {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write([]byte(strings.ToUpper(strings.TrimSpace(pin))))
		return hex.EncodeToString(m.Sum(nil))
	}

	ctx := context.Background()
	st, err := Open(Config{DBPath: dbPath, SyncMode: "full", BackupDir: backupDir})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	secret1, err := st.EnsureHMACSecret(ctx, "")
	if err != nil || secret1 == "" {
		t.Fatalf("EnsureHMACSecret: %v", err)
	}
	pin := "K7M9P2QR"
	pinHash := computeHMAC(pin, secret1)
	if _, err := st.WriteDB().Exec(`INSERT INTO users (nis, nama, role, pin_hmac) VALUES ('NIS0001', 'Budi', 'murid', ?)`, pinHash); err != nil {
		t.Fatalf("insert student: %v", err)
	}

	// Backup live DB before closing
	bRes, err := st.BackupNow(ctx, backupDir, 5)
	if err != nil {
		t.Fatalf("BackupNow: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 1. Restart on same DB -> secret and PIN must still match
	stRestart, err := Open(Config{DBPath: dbPath, SyncMode: "full", BackupDir: backupDir})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	secretRestart, err := stRestart.EnsureHMACSecret(ctx, "")
	if err != nil || secretRestart != secret1 {
		t.Fatalf("secret mismatch after restart: %q vs %q (err=%v)", secretRestart, secret1, err)
	}
	uRestart, err := stRestart.GetUserByNIS(ctx, "NIS0001")
	if err != nil || !uRestart.PinHMAC.Valid || computeHMAC(pin, secretRestart) != uRestart.PinHMAC.String {
		t.Fatalf("PIN invalid after restart: user=%+v err=%v", uRestart, err)
	}
	_ = stRestart.Close()

	// 2. Restore from backup file into a brand new location -> secret and PIN must still match
	restorePath := filepath.Join(dir, "restored.db")
	copyFile(t, bRes.Path, restorePath)
	stRestored, err := Open(Config{DBPath: restorePath, SyncMode: "full", BackupDir: filepath.Join(dir, "b2")})
	if err != nil {
		t.Fatalf("open restored: %v", err)
	}
	defer stRestored.Close()

	secretRestored, err := stRestored.EnsureHMACSecret(ctx, "")
	if err != nil || secretRestored != secret1 {
		t.Fatalf("secret mismatch after restore: %q vs %q (err=%v)", secretRestored, secret1, err)
	}
	uRestored, err := stRestored.GetUserByNIS(ctx, "NIS0001")
	if err != nil || !uRestored.PinHMAC.Valid || computeHMAC(pin, secretRestored) != uRestored.PinHMAC.String {
		t.Fatalf("PIN invalid after backup restore: user=%+v err=%v", uRestored, err)
	}
}
