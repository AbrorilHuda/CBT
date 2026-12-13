package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLastSeenInMemoryTakeoverAndShutdownFlush(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "lastseen.db")

	// Long flush interval (10m) so we verify memory-based takeover and shutdown flush.
	st, err := Open(Config{
		DBPath:                 dbPath,
		SyncMode:               "full",
		HeartbeatFlushInterval: 10 * time.Minute,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	_, err = st.WriteDB().Exec(`INSERT INTO users (nis, nama, role) VALUES ('S1', 'Siswa 1', 'murid')`)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	ctx := context.Background()
	t0 := int64(1_700_000_000)
	if err := st.ReplaceAuthSessionWithPolicy(ctx, AuthSession{
		TokenHash: "hash-dev1",
		UserID:    1,
		DeviceID:  "dev-1",
		CreatedAt: t0,
		LastSeen:  t0,
	}, 90); err != nil {
		t.Fatalf("initial login: %v", err)
	}

	// Simulate heartbeat at t0+80s (in memory ONLY; DB still has t0!)
	tHB := t0 + 80
	if err := st.UpdateLastSeen(ctx, "hash-dev1", 1, tHB); err != nil {
		t.Fatalf("touch last_seen: %v", err)
	}

	// Verify DB row is still old (t0), proving heartbeat did NOT hit SQLite immediately.
	sessDB, err := st.GetAuthSessionByHash(ctx, "hash-dev1")
	if err != nil {
		t.Fatalf("get auth session: %v", err)
	}
	if sessDB.LastSeen != t0 {
		t.Fatalf("expected DB last_seen to remain %d before flush, got %d", t0, sessDB.LastSeen)
	}

	// Takeover attempt from dev-2 at t0+120s: DB says 120s quiet (>90s),
	// BUT memory knows heartbeat happened at t0+80s (40s ago <= 90s) -> MUST reject ErrNeedsRelease!
	err = st.ReplaceAuthSessionWithPolicy(ctx, AuthSession{
		TokenHash: "hash-dev2",
		UserID:    1,
		DeviceID:  "dev-2",
		CreatedAt: t0 + 120,
		LastSeen:  t0 + 120,
	}, 90)
	if !errors.Is(err, ErrNeedsRelease) {
		t.Fatalf("expected ErrNeedsRelease based on in-memory heartbeat, got %v", err)
	}

	// Close() must flush dirty in-memory last_seen to SQLite before exiting.
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	st2, err := Open(Config{DBPath: dbPath, SyncMode: "full"})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()

	sessAfter, err := st2.GetAuthSessionByHash(ctx, "hash-dev1")
	if err != nil {
		t.Fatalf("get auth session after reopen: %v", err)
	}
	if sessAfter.LastSeen != tHB {
		t.Fatalf("expected flushed last_seen=%d after shutdown, got %d", tHB, sessAfter.LastSeen)
	}
}

func TestLastSeenConcurrentTouchesAndFlush(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(Config{
		DBPath:                 filepath.Join(dir, "conc_ls.db"),
		SyncMode:               "normal",
		HeartbeatFlushInterval: 25 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	const numUsers = 30
	base := int64(1_700_000_000)
	for i := 1; i <= numUsers; i++ {
		if _, err := st.WriteDB().Exec(`INSERT INTO users (nis, nama, role) VALUES (?, 'M', 'murid')`, fmt.Sprintf("U%03d", i)); err != nil {
			t.Fatalf("insert user %d: %v", i, err)
		}
		if err := st.ReplaceAuthSession(ctx, AuthSession{
			TokenHash: fmt.Sprintf("tok-%d", i),
			UserID:    int64(i),
			DeviceID:  fmt.Sprintf("dev-%d", i),
			CreatedAt: base,
			LastSeen:  base,
		}); err != nil {
			t.Fatalf("insert auth session %d: %v", i, err)
		}
	}

	var wg sync.WaitGroup
	for i := 1; i <= numUsers; i++ {
		wg.Add(1)
		go func(uid int) {
			defer wg.Done()
			tok := fmt.Sprintf("tok-%d", uid)
			for step := int64(1); step <= 20; step++ {
				_ = st.UpdateLastSeen(ctx, tok, int64(uid), base+step*10)
				if step%7 == 0 {
					_, _ = st.FlushLastSeen(ctx)
				}
			}
		}(i)
	}
	wg.Wait()

	if _, err := st.FlushLastSeen(ctx); err != nil {
		t.Fatalf("final flush: %v", err)
	}

	want := base + 200
	for i := 1; i <= numUsers; i++ {
		sess, err := st.GetAuthSessionByHash(ctx, fmt.Sprintf("tok-%d", i))
		if err != nil {
			t.Fatalf("get session %d: %v", i, err)
		}
		if sess.LastSeen != want {
			t.Fatalf("user %d expected last_seen=%d, got %d", i, want, sess.LastSeen)
		}
	}
}
