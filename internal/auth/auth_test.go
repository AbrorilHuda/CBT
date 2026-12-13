package auth

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateUnambiguousCode(t *testing.T) {
	forbidden := "0O1Il"
	for i := 0; i < 200; i++ {
		code, err := GenerateUnambiguousCode(8)
		if err != nil {
			t.Fatalf("GenerateUnambiguousCode: %v", err)
		}
		if len(code) != 8 {
			t.Fatalf("expected length 8, got %d (%q)", len(code), code)
		}
		if strings.ContainsAny(code, forbidden) {
			t.Fatalf("code %q contains ambiguous character from %q", code, forbidden)
		}
	}
}

func TestLoginRateLimiter(t *testing.T) {
	base := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	now := base
	rl := NewLoginRateLimiter(5, 60*time.Second)
	rl.SetNowFunc(func() time.Time { return now })

	for i := 1; i <= 4; i++ {
		rl.RecordFailure("NIS0001", "10.0.0.5")
		if blocked, _ := rl.Check("NIS0001", "10.0.0.5"); blocked {
			t.Fatalf("should not be blocked after %d failures", i)
		}
	}

	// 5th failure triggers 60s lockout
	rl.RecordFailure("NIS0001", "10.0.0.5")
	blocked, wait := rl.Check("NIS0001", "10.0.0.5")
	if !blocked || wait <= 0 {
		t.Fatalf("expected blocked after 5 failures, got blocked=%v wait=%s", blocked, wait)
	}
	// Another NIS from the same IP is also blocked
	if bIP, _ := rl.Check("NIS9999", "10.0.0.5"); !bIP {
		t.Fatalf("expected IP lockout to block another NIS from same IP")
	}
	// Same NIS from a different IP is also blocked
	if bNIS, _ := rl.Check("NIS0001", "10.0.0.99"); !bNIS {
		t.Fatalf("expected NIS lockout to block same NIS from another IP")
	}

	// Advance past 60s -> unblocked
	now = base.Add(61 * time.Second)
	if blocked, _ := rl.Check("NIS0001", "10.0.0.5"); blocked {
		t.Fatalf("expected lockout to expire after 61s")
	}
}
