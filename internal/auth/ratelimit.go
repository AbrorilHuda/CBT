package auth

import (
	"sync"
	"time"
)

type rateEntry struct {
	failures    int
	lockedUntil time.Time
	lastAttempt time.Time
}

// LoginRateLimiter limits failed login attempts per NIS and per client IP in memory.
type LoginRateLimiter struct {
	mu          sync.Mutex
	maxFailures int
	lockout     time.Duration
	now         func() time.Time
	byNIS       map[string]*rateEntry
	byIP        map[string]*rateEntry
}

func NewLoginRateLimiter(maxFailures int, lockout time.Duration) *LoginRateLimiter {
	if maxFailures < 0 {
		maxFailures = 0
	}
	if lockout <= 0 {
		lockout = 60 * time.Second
	}
	return &LoginRateLimiter{
		maxFailures: maxFailures,
		lockout:     lockout,
		now:         time.Now,
		byNIS:       make(map[string]*rateEntry),
		byIP:        make(map[string]*rateEntry),
	}
}

func (l *LoginRateLimiter) SetNowFunc(fn func() time.Time) {
	l.mu.Lock()
	l.now = fn
	l.mu.Unlock()
}

// Check returns whether either the NIS or IP is currently locked out and the remaining retry-after duration.
func (l *LoginRateLimiter) Check(nis, ip string) (bool, time.Duration) {
	if l == nil || l.maxFailures <= 0 {
		return false, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	var maxWait time.Duration
	if nis != "" {
		if e, ok := l.byNIS[nis]; ok && now.Before(e.lockedUntil) {
			if w := e.lockedUntil.Sub(now); w > maxWait {
				maxWait = w
			}
		}
	}
	if ip != "" {
		if e, ok := l.byIP[ip]; ok && now.Before(e.lockedUntil) {
			if w := e.lockedUntil.Sub(now); w > maxWait {
				maxWait = w
			}
		}
	}
	return maxWait > 0, maxWait
}

func (l *LoginRateLimiter) RecordFailure(nis, ip string) {
	if l == nil || l.maxFailures <= 0 {
		return
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if nis != "" {
		l.recordLocked(l.byNIS, nis, now)
	}
	if ip != "" {
		l.recordLocked(l.byIP, ip, now)
	}
}

func (l *LoginRateLimiter) RecordSuccess(nis string) {
	if l == nil || l.maxFailures <= 0 || nis == "" {
		return
	}
	l.mu.Lock()
	delete(l.byNIS, nis)
	l.mu.Unlock()
}

func (l *LoginRateLimiter) recordLocked(m map[string]*rateEntry, key string, now time.Time) {
	e, ok := m[key]
	if !ok {
		e = &rateEntry{}
		m[key] = e
	}
	// Reset counter if previous lockout already expired or entry is stale (> 5x lockout).
	if (!e.lockedUntil.IsZero() && now.After(e.lockedUntil)) || (!e.lastAttempt.IsZero() && now.Sub(e.lastAttempt) > l.lockout*5) {
		e.failures = 0
		e.lockedUntil = time.Time{}
	}
	e.failures++
	e.lastAttempt = now
	if e.failures >= l.maxFailures {
		e.lockedUntil = now.Add(l.lockout)
	}
}
