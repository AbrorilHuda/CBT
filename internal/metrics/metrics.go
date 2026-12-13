package metrics

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

type ctxEndpointKey struct{}

// WithEndpoint tags a context with its HTTP endpoint name so downstream store/writer
// operations can attribute queue_wait and commit_duration per endpoint.
func WithEndpoint(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, ctxEndpointKey{}, name)
}

func EndpointFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(ctxEndpointKey{}).(string)
	return v
}

// Fixed upper bounds in milliseconds covering sub-ms idle writes up to multi-second spikes.
var defaultBoundsMs = []float64{
	0.5, 1, 2, 5, 10, 20, 35, 50, 75, 100, 150, 200, 350, 500, 1000, 2000, 5000, 10000,
}

type HistogramSnapshot struct {
	Count     int64         `json:"count"`
	Errors    int64         `json:"errors,omitempty"` // 5xx / internal errors ONLY (B7)
	Status4xx map[int]int64 `json:"status_4xx,omitempty"`
	P50Ms     float64       `json:"p50_ms"`
	P95Ms     float64       `json:"p95_ms"`
	P99Ms     float64       `json:"p99_ms"`
	MaxMs     float64       `json:"max_ms"`
	AvgMs     float64       `json:"avg_ms"`
}

type EndpointSnapshot struct {
	HistogramSnapshot
	WriterQueueWait *HistogramSnapshot `json:"writer_queue_wait,omitempty"`
	WriterCommit    *HistogramSnapshot `json:"writer_commit,omitempty"`
}

// Histogram is a lightweight, dependency-free fixed-bucket latency histogram.
type Histogram struct {
	boundsMs []float64
	buckets  []atomic.Int64 // len = len(boundsMs) + 1 (last is +Inf)
	count    atomic.Int64
	errors   atomic.Int64 // 5xx / system errors only
	sumNs    atomic.Int64
	maxNs    atomic.Int64

	mu4xx     sync.Mutex
	status4xx map[int]int64
}

func NewHistogram() *Histogram {
	return &Histogram{
		boundsMs: defaultBoundsMs,
		buckets:  make([]atomic.Int64, len(defaultBoundsMs)+1),
	}
}

func (h *Histogram) Observe(d time.Duration, isErr bool) {
	status := 200
	if isErr {
		status = 500
	}
	h.ObserveStatus(d, status)
}

// ObserveStatus records duration; errors only counts 5xx (status >= 500), while 4xx codes
// are tracked separately in status_4xx per HTTP status code (fixes audit B7).
func (h *Histogram) ObserveStatus(d time.Duration, statusCode int) {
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
	if statusCode >= 500 {
		h.errors.Add(1)
	} else if statusCode >= 400 {
		h.mu4xx.Lock()
		if h.status4xx == nil {
			h.status4xx = make(map[int]int64)
		}
		h.status4xx[statusCode]++
		h.mu4xx.Unlock()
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
	h.mu4xx.Lock()
	h.status4xx = nil
	h.mu4xx.Unlock()
}

func (h *Histogram) Snapshot() HistogramSnapshot {
	total := h.count.Load()
	errs := h.errors.Load()
	maxMs := float64(h.maxNs.Load()) / 1e6

	h.mu4xx.Lock()
	var s4 map[int]int64
	if len(h.status4xx) > 0 {
		s4 = make(map[int]int64, len(h.status4xx))
		for k, v := range h.status4xx {
			s4[k] = v
		}
	}
	h.mu4xx.Unlock()

	if total == 0 {
		return HistogramSnapshot{Errors: errs, Status4xx: s4}
	}

	counts := make([]int64, len(h.buckets))
	for i := range h.buckets {
		counts[i] = h.buckets[i].Load()
	}

	avgMs := (float64(h.sumNs.Load()) / 1e6) / float64(total)
	return HistogramSnapshot{
		Count:     total,
		Errors:    errs,
		Status4xx: s4,
		P50Ms:     round2(quantile(h.boundsMs, counts, total, 0.50, maxMs)),
		P95Ms:     round2(quantile(h.boundsMs, counts, total, 0.95, maxMs)),
		P99Ms:     round2(quantile(h.boundsMs, counts, total, 0.99, maxMs)),
		MaxMs:     round2(maxMs),
		AvgMs:     round2(avgMs),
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

type endpointMetrics struct {
	handler   *Histogram
	queueWait *Histogram
	commitDur *Histogram
}

// Registry holds server-side histograms for HTTP endpoints (handler, writer queue wait,
// and writer commit duration) as well as global writer histograms.
type Registry struct {
	mu          sync.RWMutex
	endpoints   map[string]*endpointMetrics
	queueWait   *Histogram
	commitDur   *Histogram
	activeConns atomic.Int64
	inflight    atomic.Int64
}

func NewRegistry() *Registry {
	return &Registry{
		endpoints: make(map[string]*endpointMetrics),
		queueWait: NewHistogram(),
		commitDur: NewHistogram(),
	}
}

func (r *Registry) getOrCreateEndpoint(name string) *endpointMetrics {
	r.mu.RLock()
	em, ok := r.endpoints[name]
	r.mu.RUnlock()
	if ok {
		return em
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	em, ok = r.endpoints[name]
	if !ok {
		em = &endpointMetrics{
			handler:   NewHistogram(),
			queueWait: NewHistogram(),
			commitDur: NewHistogram(),
		}
		r.endpoints[name] = em
	}
	return em
}

func (r *Registry) ObserveEndpoint(name string, d time.Duration, isErr bool) {
	status := 200
	if isErr {
		status = 500
	}
	r.ObserveEndpointStatus(name, d, status)
}

func (r *Registry) ObserveEndpointStatus(name string, d time.Duration, statusCode int) {
	r.getOrCreateEndpoint(name).handler.ObserveStatus(d, statusCode)
}

func (r *Registry) ObserveQueueWait(endpoint string, d time.Duration) {
	r.queueWait.Observe(d, false)
	if endpoint != "" {
		r.getOrCreateEndpoint(endpoint).queueWait.Observe(d, false)
	}
}

func (r *Registry) ObserveCommit(d time.Duration, isErr bool, endpoints ...string) {
	r.commitDur.Observe(d, isErr)
	seen := make(map[string]struct{}, len(endpoints))
	for _, ep := range endpoints {
		if ep == "" {
			continue
		}
		if _, dup := seen[ep]; dup {
			continue
		}
		seen[ep] = struct{}{}
		r.getOrCreateEndpoint(ep).commitDur.Observe(d, isErr)
	}
}

func (r *Registry) IncActiveConns()              { r.activeConns.Add(1) }
func (r *Registry) DecActiveConns()              { r.activeConns.Add(-1) }
func (r *Registry) ActiveConns() int64           { return r.activeConns.Load() }
func (r *Registry) IncInflight()                 { r.inflight.Add(1) }
func (r *Registry) DecInflight()                 { r.inflight.Add(-1) }
func (r *Registry) Inflight() int64              { return r.inflight.Load() }
func (r *Registry) QueueWait() HistogramSnapshot { return r.queueWait.Snapshot() }
func (r *Registry) CommitDur() HistogramSnapshot { return r.commitDur.Snapshot() }

func (r *Registry) EndpointsSnapshot() map[string]EndpointSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]EndpointSnapshot, len(r.endpoints))
	for k, em := range r.endpoints {
		snap := EndpointSnapshot{
			HistogramSnapshot: em.handler.Snapshot(),
		}
		if qw := em.queueWait.Snapshot(); qw.Count > 0 {
			snap.WriterQueueWait = &qw
		}
		if cd := em.commitDur.Snapshot(); cd.Count > 0 {
			snap.WriterCommit = &cd
		}
		out[k] = snap
	}
	return out
}

func (r *Registry) Reset() {
	r.mu.Lock()
	for _, em := range r.endpoints {
		em.handler.Reset()
		em.queueWait.Reset()
		em.commitDur.Reset()
	}
	r.mu.Unlock()
	r.queueWait.Reset()
	r.commitDur.Reset()
}
