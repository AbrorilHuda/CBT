package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreOpenPragmasAndMigrations(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	// Default SyncMode (empty string) must be FULL (2)
	st, err := Open(Config{DBPath: dbPath})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	var journalMode string
	if err := st.WriteDB().QueryRow(`PRAGMA journal_mode;`).Scan(&journalMode); err != nil {
		t.Fatalf("pragma journal_mode: %v", err)
	}
	if strings.ToLower(journalMode) != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", journalMode)
	}

	var syncVal int
	if err := st.WriteDB().QueryRow(`PRAGMA synchronous;`).Scan(&syncVal); err != nil {
		t.Fatalf("pragma synchronous: %v", err)
	}
	// SQLite: 1 = NORMAL, 2 = FULL
	if syncVal != 2 {
		t.Fatalf("expected synchronous=2 (FULL), got %d", syncVal)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// Re-open with NORMAL to verify migrations are idempotent
	st2, err := Open(Config{DBPath: dbPath, SyncMode: "normal"})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()

	if err := st2.WriteDB().QueryRow(`PRAGMA synchronous;`).Scan(&syncVal); err != nil {
		t.Fatalf("pragma synchronous reopen: %v", err)
	}
	if syncVal != 1 {
		t.Fatalf("expected synchronous=1 (NORMAL), got %d", syncVal)
	}

	// Verify readDB is read-only
	ctx := context.Background()
	if _, err := st2.ReadDB().ExecContext(ctx, `INSERT INTO users (nis, nama, role) VALUES ('X', 'X', 'murid')`); err == nil {
		t.Fatalf("expected readDB to reject writes")
	}

	// Verify 003_users_role.sql allows role='proktor'
	if _, err := st2.WriteDB().ExecContext(ctx, `INSERT INTO users (nis, nama, role) VALUES ('prok1', 'Proktor 1', 'proktor')`); err != nil {
		t.Fatalf("expected role='proktor' to be allowed after migration 003: %v", err)
	}
}
