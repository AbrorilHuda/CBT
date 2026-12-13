package metrics

import (
	"testing"
	"time"
)

func TestHistogramPercentilesAndReset(t *testing.T) {
	h := NewHistogram()
	for i := 1; i <= 100; i++ {
		h.Observe(time.Duration(i)*time.Millisecond, i > 95)
	}
	snap := h.Snapshot()
	if snap.Count != 100 {
		t.Fatalf("expected count=100, got %d", snap.Count)
	}
	if snap.Errors != 5 {
		t.Fatalf("expected errors=5, got %d", snap.Errors)
	}
	if snap.P50Ms < 35 || snap.P50Ms > 60 {
		t.Fatalf("unexpected p50: %.2f", snap.P50Ms)
	}
	if snap.P95Ms < 80 || snap.P95Ms > 100 {
		t.Fatalf("unexpected p95: %.2f", snap.P95Ms)
	}
	if snap.MaxMs != 100 {
		t.Fatalf("expected max=100, got %.2f", snap.MaxMs)
	}

	h.Reset()
	snap2 := h.Snapshot()
	if snap2.Count != 0 || snap2.Errors != 0 || snap2.P95Ms != 0 {
		t.Fatalf("expected zeroed snapshot after reset, got %+v", snap2)
	}
}
