package store

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"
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
	QueueLen      int     `json:"queue_len"`
	QueueCap      int     `json:"queue_cap"`
	MaxQueueLen   int64   `json:"max_queue_len"`
	TotalBatches  int64   `json:"total_batches"`
	TotalOps      int64   `json:"total_ops"`
	TotalErrors   int64   `json:"total_errors"`
	LastBatchSize int64   `json:"last_batch_size"`
	AvgBatchSize  float64 `json:"avg_batch_size"`
	MaxBatchSize  int     `json:"max_batch_size"`
	FlushInterval string  `json:"flush_interval"`
}

type writeReq struct {
	fn   func(tx *sql.Tx) error
	done chan error
}

// BatchWriter serializes all SQLite writes through a single goroutine,
// grouping requests into a single transaction flushed every interval or maxBatch items.
type BatchWriter struct {
	db       *sql.DB
	maxBatch int
	interval time.Duration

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

func NewBatchWriter(db *sql.DB, maxBatch int, interval time.Duration, queueSize int) *BatchWriter {
	if maxBatch <= 0 {
		maxBatch = 200
	}
	if interval <= 0 {
		interval = 50 * time.Millisecond
	}
	if queueSize <= 0 {
		queueSize = 8192
	}
	w := &BatchWriter{
		db:       db,
		maxBatch: maxBatch,
		interval: interval,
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
		fn:   fn,
		done: make(chan error, 1),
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

func (w *BatchWriter) Stats() WriterStats {
	batches := w.totalBatches.Load()
	ops := w.totalOps.Load()
	avg := 0.0
	if batches > 0 {
		avg = float64(ops) / float64(batches)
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
		FlushInterval: w.interval.String(),
	}
}

func (w *BatchWriter) loop() {
	defer close(w.doneCh)

	batch := make([]writeReq, 0, w.maxBatch)
	for {
		first, ok := <-w.queue
		if !ok {
			return
		}
		batch = append(batch[:0], first)

		if len(batch) < w.maxBatch {
			timer := time.NewTimer(w.interval)
			collecting := true
			for collecting && len(batch) < w.maxBatch {
				select {
				case req, ok := <-w.queue:
					if !ok {
						collecting = false
					} else {
						batch = append(batch, req)
					}
				case <-timer.C:
					collecting = false
				}
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}

		w.flush(batch)
	}
}

func (w *BatchWriter) flush(batch []writeReq) {
	if len(batch) == 0 {
		return
	}

	tx, err := w.db.Begin()
	if err != nil {
		w.totalErrors.Add(int64(len(batch)))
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
		for _, req := range batch {
			req.done <- fatalErr
		}
		return
	}

	if err := tx.Commit(); err != nil {
		_ = tx.Rollback()
		w.totalErrors.Add(int64(len(batch)))
		for _, req := range batch {
			req.done <- err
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
