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

func TestB7Errors5xxOnlyAndPerEndpointWriterMetrics(t *testing.T) {
	reg := NewRegistry()
	reg.ObserveEndpointStatus("login", 5*time.Millisecond, 200)
	reg.ObserveEndpointStatus("login", 6*time.Millisecond, 401)
	reg.ObserveEndpointStatus("login", 7*time.Millisecond, 409)
	reg.ObserveEndpointStatus("login", 8*time.Millisecond, 429)
	reg.ObserveEndpointStatus("login", 9*time.Millisecond, 500)
	reg.ObserveQueueWait("login", 2*time.Millisecond)
	reg.ObserveCommit(4*time.Millisecond, false, "login")

	eps := reg.EndpointsSnapshot()
	ep := eps["login"]
	if ep.Count != 5 {
		t.Fatalf("expected count=5, got %d", ep.Count)
	}
	if ep.Errors != 1 {
		t.Fatalf("expected only 5xx counted in errors (1), got %d", ep.Errors)
	}
	if ep.Status4xx[401] != 1 || ep.Status4xx[409] != 1 || ep.Status4xx[429] != 1 {
		t.Fatalf("expected 4xx breakdown per status code, got %+v", ep.Status4xx)
	}
	if ep.WriterQueueWait == nil || ep.WriterQueueWait.Count != 1 {
		t.Fatalf("expected per-endpoint writer_queue_wait, got %+v", ep.WriterQueueWait)
	}
	if ep.WriterCommit == nil || ep.WriterCommit.Count != 1 {
		t.Fatalf("expected per-endpoint writer_commit, got %+v", ep.WriterCommit)
	}
}
