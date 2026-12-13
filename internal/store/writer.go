package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"cat-aida/internal/metrics"
)

var ErrWriterClosed = errors.New("batch writer is closed")

// OpError wraps an application-level error returned by a write operation inside a batch
// that did not corrupt the transaction and should only fail that single request.
type OpError struct {
	Err error
}

func (e OpError) Error() string { return e.Err.Error() }
func (e OpError) Unwrap() error { return e.Err }

type WriterStats struct {
	QueueLen      int                       `json:"queue_len"`
	QueueCap      int                       `json:"queue_cap"`
	MaxQueueLen   int64                     `json:"max_queue_len"`
	TotalBatches  int64                     `json:"total_batches"`
	TotalOps      int64                     `json:"total_ops"`
	TotalErrors   int64                     `json:"total_errors"`
	LastBatchSize int64                     `json:"last_batch_size"`
	AvgBatchSize  float64                   `json:"avg_batch_size"`
	MaxBatchSize  int                       `json:"max_batch_size"`
	BatchLinger   string                    `json:"batch_linger"`
	QueueWait     metrics.HistogramSnapshot `json:"queue_wait"`
	CommitDur     metrics.HistogramSnapshot `json:"commit_duration"`
}

type writeReq struct {
	fn         func(tx *sql.Tx) error
	done       chan error
	enqueuedAt time.Time
	endpoint   string
}

// BatchWriter serializes all SQLite writes through a single goroutine using adaptive group commit:
// it blocks for the first item, optionally waits batch-linger (default 0ms), immediately drains all
// queued items up to maxBatch without blocking, commits them in one transaction, and replies only
// after COMMIT succeeds. Requests arriving while a commit is in flight naturally form the next batch.
type BatchWriter struct {
	db       *sql.DB
	maxBatch int
	linger   time.Duration
	metrics  *metrics.Registry

	// commitFn defaults to tx.Commit; overridden only in tests to simulate commit failures.
	commitFn func(tx *sql.Tx) error

	mu     sync.RWMutex
	closed bool
	queue  chan writeReq
	doneCh chan struct{}

	totalBatches  atomic.Int64
	totalOps      atomic.Int64
	totalErrors   atomic.Int64
	lastBatchSize atomic.Int64
	maxQueueLen   atomic.Int64
}

func NewBatchWriter(db *sql.DB, maxBatch int, linger time.Duration, queueSize int, reg *metrics.Registry) *BatchWriter {
	if maxBatch <= 0 {
		maxBatch = 200
	}
	if linger < 0 {
		linger = 0
	}
	if queueSize <= 0 {
		queueSize = 8192
	}
	w := &BatchWriter{
		db:       db,
		maxBatch: maxBatch,
		linger:   linger,
		metrics:  reg,
		commitFn: func(tx *sql.Tx) error { return tx.Commit() },
		queue:    make(chan writeReq, queueSize),
		doneCh:   make(chan struct{}),
	}
	go w.loop()
	return w
}

// Enqueue submits a write operation to the single writer goroutine and blocks until
// the enclosing SQLite transaction commits (or fails).
func (w *BatchWriter) Enqueue(ctx context.Context, fn func(tx *sql.Tx) error) error {
	req := writeReq{
		fn:         fn,
		done:       make(chan error, 1),
		enqueuedAt: time.Now(),
		endpoint:   metrics.EndpointFromContext(ctx),
	}

	w.mu.RLock()
	if w.closed {
		w.mu.RUnlock()
		return ErrWriterClosed
	}
	select {
	case w.queue <- req:
		qlen := int64(len(w.queue))
		for {
			prev := w.maxQueueLen.Load()
			if qlen <= prev || w.maxQueueLen.CompareAndSwap(prev, qlen) {
				break
			}
		}
		w.mu.RUnlock()
	case <-ctx.Done():
		w.mu.RUnlock()
		return ctx.Err()
	}

	select {
	case err := <-req.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting new writes and blocks until all queued items are flushed and committed.
func (w *BatchWriter) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		<-w.doneCh
		return
	}
	w.closed = true
	close(w.queue)
	w.mu.Unlock()
	<-w.doneCh
}

func (w *BatchWriter) ResetStats() {
	w.totalBatches.Store(0)
	w.totalOps.Store(0)
	w.totalErrors.Store(0)
	w.lastBatchSize.Store(0)
	w.maxQueueLen.Store(0)
}

func (w *BatchWriter) Stats() WriterStats {
	batches := w.totalBatches.Load()
	ops := w.totalOps.Load()
	avg := 0.0
	if batches > 0 {
		avg = float64(ops) / float64(batches)
	}
	var qw, cd metrics.HistogramSnapshot
	if w.metrics != nil {
		qw = w.metrics.QueueWait()
		cd = w.metrics.CommitDur()
	}
	return WriterStats{
		QueueLen:      len(w.queue),
		QueueCap:      cap(w.queue),
		MaxQueueLen:   w.maxQueueLen.Load(),
		TotalBatches:  batches,
		TotalOps:      ops,
		TotalErrors:   w.totalErrors.Load(),
		LastBatchSize: w.lastBatchSize.Load(),
		AvgBatchSize:  avg,
		MaxBatchSize:  w.maxBatch,
		BatchLinger:   w.linger.String(),
		QueueWait:     qw,
		CommitDur:     cd,
	}
}

func (w *BatchWriter) loop() {
	defer close(w.doneCh)

	batch := make([]writeReq, 0, w.maxBatch)
	for {
		// Block waiting for the first item.
		first, ok := <-w.queue
		if !ok {
			return
		}
		batch = append(batch[:0], first)

		// Optional short linger to allow denser batching when configured (> 0).
		if w.linger > 0 && len(batch) < w.maxBatch {
			timer := time.NewTimer(w.linger)
			lingering := true
			for lingering && len(batch) < w.maxBatch {
				select {
				case req, ok := <-w.queue:
					if !ok {
						lingering = false
					} else {
						batch = append(batch, req)
					}
				case <-timer.C:
					lingering = false
				}
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}

		// Non-blocking drain of all items already sitting in the queue.
	drainLoop:
		for len(batch) < w.maxBatch {
			select {
			case req, ok := <-w.queue:
				if !ok {
					break drainLoop
				}
				batch = append(batch, req)
			default:
				break drainLoop
			}
		}

		w.flush(batch)
	}
}

func (w *BatchWriter) flush(batch []writeReq) {
	if len(batch) == 0 {
		return
	}

	flushStart := time.Now()
	endpoints := make([]string, 0, len(batch))
	for _, req := range batch {
		if req.endpoint != "" {
			endpoints = append(endpoints, req.endpoint)
		}
		if w.metrics != nil {
			w.metrics.ObserveQueueWait(req.endpoint, flushStart.Sub(req.enqueuedAt))
		}
	}

	tx, err := w.db.Begin()
	if err != nil {
		w.totalErrors.Add(int64(len(batch)))
		if w.metrics != nil {
			w.metrics.ObserveCommit(time.Since(flushStart), true, endpoints...)
		}
		for _, req := range batch {
			req.done <- err
		}
		return
	}

	opErrs := make([]error, len(batch))
	var fatalErr error
	for i, req := range batch {
		if err := req.fn(tx); err != nil {
			var oe OpError
			if errors.As(err, &oe) {
				opErrs[i] = oe.Err
			} else {
				fatalErr = err
				break
			}
		}
	}

	if fatalErr != nil {
		_ = tx.Rollback()
		w.totalErrors.Add(int64(len(batch)))
		if w.metrics != nil {
			w.metrics.ObserveCommit(time.Since(flushStart), true, endpoints...)
		}
		for _, req := range batch {
			req.done <- fatalErr
		}
		return
	}

	commitStart := time.Now()
	commitErr := w.commitFn(tx)
	if w.metrics != nil {
		w.metrics.ObserveCommit(time.Since(commitStart), commitErr != nil, endpoints...)
	}
	if commitErr != nil {
		_ = tx.Rollback()
		w.totalErrors.Add(int64(len(batch)))
		for _, req := range batch {
			req.done <- commitErr
		}
		return
	}

	w.totalBatches.Add(1)
	w.totalOps.Add(int64(len(batch)))
	w.lastBatchSize.Store(int64(len(batch)))

	for i, req := range batch {
		req.done <- opErrs[i]
	}
}
