package store

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

const DefaultHeartbeatFlushInterval = 15 * time.Second

type userPresence struct {
	tokenHash string
	deviceID  string
	lastSeen  int64
}

// LastSeenTracker keeps session heartbeat timestamps in memory so heartbeat requests
// avoid hitting the SQLite writer on every call. Dirty entries are flushed periodically
// in a single transaction and also flushed on graceful shutdown.
type LastSeenTracker struct {
	mu       sync.RWMutex
	byUser   map[int64]userPresence
	dirty    map[string]int64 // token_hash -> latest unix timestamp
	interval time.Duration

	stopCh chan struct{}
	doneCh chan struct{}
	once   sync.Once
}

func newLastSeenTracker(interval time.Duration, flushFn func(context.Context) (int, error)) *LastSeenTracker {
	if interval <= 0 {
		interval = DefaultHeartbeatFlushInterval
	}
	t := &LastSeenTracker{
		byUser:   make(map[int64]userPresence),
		dirty:    make(map[string]int64),
		interval: interval,
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
	}
	go func() {
		defer close(t.doneCh)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-t.stopCh:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_, _ = flushFn(ctx)
				cancel()
			}
		}
	}()
	return t
}

func (t *LastSeenTracker) Stop() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		close(t.stopCh)
	})
	<-t.doneCh
}

// Touch records a heartbeat in memory and marks the token dirty for the next periodic DB flush.
func (t *LastSeenTracker) Touch(tokenHash string, userID int64, nowUnix int64) {
	if t == nil || tokenHash == "" {
		return
	}
	t.mu.Lock()
	if prev, ok := t.dirty[tokenHash]; !ok || nowUnix > prev {
		t.dirty[tokenHash] = nowUnix
	}
	if p, ok := t.byUser[userID]; ok {
		if p.tokenHash == tokenHash && nowUnix > p.lastSeen {
			p.lastSeen = nowUnix
			t.byUser[userID] = p
		}
	} else if userID > 0 {
		t.byUser[userID] = userPresence{tokenHash: tokenHash, lastSeen: nowUnix}
	}
	t.mu.Unlock()
}

// SetLogin updates the in-memory presence map when a user logs in on a device.
func (t *LastSeenTracker) SetLogin(tokenHash string, userID int64, deviceID string, nowUnix int64) {
	if t == nil || userID <= 0 {
		return
	}
	t.mu.Lock()
	if prev, ok := t.byUser[userID]; ok && prev.tokenHash != "" && prev.tokenHash != tokenHash {
		delete(t.dirty, prev.tokenHash)
	}
	t.byUser[userID] = userPresence{
		tokenHash: tokenHash,
		deviceID:  deviceID,
		lastSeen:  nowUnix,
	}
	t.mu.Unlock()
}

// DeleteUser removes a user's presence from memory (used on proktor release).
func (t *LastSeenTracker) DeleteUser(userID int64) {
	if t == nil || userID <= 0 {
		return
	}
	t.mu.Lock()
	if prev, ok := t.byUser[userID]; ok {
		delete(t.dirty, prev.tokenHash)
		delete(t.byUser, userID)
	}
	t.mu.Unlock()
}

// ClearAll drops all in-memory presence and dirty heartbeat entries (used after live DB restore).
func (t *LastSeenTracker) ClearAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.byUser = make(map[int64]userPresence)
	t.dirty = make(map[string]int64)
	t.mu.Unlock()
}

// EffectiveLastSeen returns the freshest known last_seen for userID by combining the DB row
// with the in-memory presence map (so takeover checks never miss an unflushed heartbeat).
func (t *LastSeenTracker) EffectiveLastSeen(userID int64, existingTokenHash string, dbLastSeen int64) int64 {
	if t == nil {
		return dbLastSeen
	}
	t.mu.RLock()
	p, ok := t.byUser[userID]
	t.mu.RUnlock()
	if ok && (p.tokenHash == "" || p.tokenHash == existingTokenHash) && p.lastSeen > dbLastSeen {
		return p.lastSeen
	}
	return dbLastSeen
}

func (t *LastSeenTracker) snapshotAndClearDirty() map[string]int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.dirty) == 0 {
		return nil
	}
	snap := t.dirty
	t.dirty = make(map[string]int64)
	return snap
}

func (t *LastSeenTracker) restoreDirty(snap map[string]int64) {
	t.mu.Lock()
	for k, v := range snap {
		if cur, ok := t.dirty[k]; !ok || v > cur {
			t.dirty[k] = v
		}
	}
	t.mu.Unlock()
}

func (t *LastSeenTracker) DirtyCount() int {
	if t == nil {
		return 0
	}
	t.mu.RLock()
	n := len(t.dirty)
	t.mu.RUnlock()
	return n
}

// FlushLastSeen writes all dirty in-memory heartbeat timestamps to SQLite in ONE transaction.
func (s *Store) FlushLastSeen(ctx context.Context) (int, error) {
	if s.lastSeen == nil {
		return 0, nil
	}
	snap := s.lastSeen.snapshotAndClearDirty()
	if len(snap) == 0 {
		return 0, nil
	}
	err := s.writer.Enqueue(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`UPDATE auth_sessions SET last_seen = ? WHERE token_hash = ? AND last_seen < ?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for hash, ts := range snap {
			if _, err := stmt.Exec(ts, hash, ts); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.lastSeen.restoreDirty(snap)
		return 0, err
	}
	return len(snap), nil
}
