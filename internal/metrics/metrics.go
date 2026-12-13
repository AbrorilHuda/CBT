package metrics

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// Fixed upper bounds in milliseconds covering sub-ms idle writes up to multi-second spikes.
var defaultBoundsMs = []float64{
	0.5, 1, 2, 5, 10, 20, 35, 50, 75, 100, 150, 200, 350, 500, 1000, 2000, 5000, 10000,
}

type HistogramSnapshot struct {
	Count  int64   `json:"count"`
	Errors int64   `json:"errors,omitempty"`
	P50Ms  float64 `json:"p50_ms"`
	P95Ms  float64 `json:"p95_ms"`
	P99Ms  float64 `json:"p99_ms"`
	MaxMs  float64 `json:"max_ms"`
	AvgMs  float64 `json:"avg_ms"`
}

// Histogram is a lightweight, dependency-free fixed-bucket latency histogram.
type Histogram struct {
	boundsMs []float64
	buckets  []atomic.Int64 // len = len(boundsMs) + 1 (last is +Inf)
	count    atomic.Int64
	errors   atomic.Int64
	sumNs    atomic.Int64
	maxNs    atomic.Int64
}

func NewHistogram() *Histogram {
	return &Histogram{
		boundsMs: defaultBoundsMs,
		buckets:  make([]atomic.Int64, len(defaultBoundsMs)+1),
	}
}

func (h *Histogram) Observe(d time.Duration, isErr bool) {
	ns := d.Nanoseconds()
	if ns < 0 {
		ns = 0
	}
	ms := float64(ns) / 1e6

	idx := len(h.boundsMs)
	for i, b := range h.boundsMs {
		if ms <= b {
			idx = i
			break
		}
	}
	h.buckets[idx].Add(1)
	h.count.Add(1)
	h.sumNs.Add(ns)
	if isErr {
		h.errors.Add(1)
	}
	for {
		prev := h.maxNs.Load()
		if ns <= prev || h.maxNs.CompareAndSwap(prev, ns) {
			break
		}
	}
}

func (h *Histogram) Reset() {
	for i := range h.buckets {
		h.buckets[i].Store(0)
	}
	h.count.Store(0)
	h.errors.Store(0)
	h.sumNs.Store(0)
	h.maxNs.Store(0)
}

func (h *Histogram) Snapshot() HistogramSnapshot {
	total := h.count.Load()
	errs := h.errors.Load()
	maxMs := float64(h.maxNs.Load()) / 1e6
	if total == 0 {
		return HistogramSnapshot{Errors: errs}
	}

	counts := make([]int64, len(h.buckets))
	for i := range h.buckets {
		counts[i] = h.buckets[i].Load()
	}

	avgMs := (float64(h.sumNs.Load()) / 1e6) / float64(total)
	return HistogramSnapshot{
		Count:  total,
		Errors: errs,
		P50Ms:  round2(quantile(h.boundsMs, counts, total, 0.50, maxMs)),
		P95Ms:  round2(quantile(h.boundsMs, counts, total, 0.95, maxMs)),
		P99Ms:  round2(quantile(h.boundsMs, counts, total, 0.99, maxMs)),
		MaxMs:  round2(maxMs),
		AvgMs:  round2(avgMs),
	}
}

func quantile(bounds []float64, counts []int64, total int64, q float64, maxMs float64) float64 {
	if total == 0 {
		return 0
	}
	target := float64(total) * q
	var cum int64
	prevBound := 0.0
	for i, c := range counts {
		cum += c
		if float64(cum) >= target {
			if i >= len(bounds) {
				if maxMs > prevBound {
					return maxMs
				}
				return prevBound
			}
			upper := bounds[i]
			if c == 0 {
				return upper
			}
			inBucket := target - float64(cum-c)
			frac := inBucket / float64(c)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
			val := prevBound + (upper-prevBound)*frac
			if maxMs > 0 && val > maxMs {
				return maxMs
			}
			return val
		}
		if i < len(bounds) {
			prevBound = bounds[i]
		}
	}
	return maxMs
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// Registry holds server-side histograms for HTTP endpoints and the SQLite batch writer.
type Registry struct {
	mu          sync.RWMutex
	endpoints   map[string]*Histogram
	queueWait   *Histogram
	commitDur   *Histogram
	activeConns atomic.Int64
	inflight    atomic.Int64
}

func NewRegistry() *Registry {
	return &Registry{
		endpoints: make(map[string]*Histogram),
		queueWait: NewHistogram(),
		commitDur: NewHistogram(),
	}
}

func (r *Registry) ObserveEndpoint(name string, d time.Duration, isErr bool) {
	r.mu.RLock()
	h, ok := r.endpoints[name]
	r.mu.RUnlock()
	if !ok {
		r.mu.Lock()
		h, ok = r.endpoints[name]
		if !ok {
			h = NewHistogram()
			r.endpoints[name] = h
		}
		r.mu.Unlock()
	}
	h.Observe(d, isErr)
}

func (r *Registry) ObserveQueueWait(d time.Duration) {
	r.queueWait.Observe(d, false)
}

func (r *Registry) ObserveCommit(d time.Duration, isErr bool) {
	r.commitDur.Observe(d, isErr)
}

func (r *Registry) IncActiveConns()              { r.activeConns.Add(1) }
func (r *Registry) DecActiveConns()              { r.activeConns.Add(-1) }
func (r *Registry) ActiveConns() int64           { return r.activeConns.Load() }
func (r *Registry) IncInflight()                 { r.inflight.Add(1) }
func (r *Registry) DecInflight()                 { r.inflight.Add(-1) }
func (r *Registry) Inflight() int64              { return r.inflight.Load() }
func (r *Registry) QueueWait() HistogramSnapshot { return r.queueWait.Snapshot() }
func (r *Registry) CommitDur() HistogramSnapshot { return r.commitDur.Snapshot() }

func (r *Registry) EndpointsSnapshot() map[string]HistogramSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]HistogramSnapshot, len(r.endpoints))
	for k, h := range r.endpoints {
		out[k] = h.Snapshot()
	}
	return out
}

func (r *Registry) Reset() {
	r.mu.Lock()
	for _, h := range r.endpoints {
		h.Reset()
	}
	r.mu.Unlock()
	r.queueWait.Reset()
	r.commitDur.Reset()
}
