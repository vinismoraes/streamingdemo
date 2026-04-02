package sse

import (
	"sync"
	"sync/atomic"
	"time"
)

// ErrorCategory classifies stream errors for metrics tracking.
type ErrorCategory string

const (
	ErrNetwork     ErrorCategory = "network"
	ErrServer      ErrorCategory = "server"
	ErrClient      ErrorCategory = "client"
	ErrTimeout     ErrorCategory = "timeout"
	ErrCircuit     ErrorCategory = "circuit_breaker"
	ErrStream      ErrorCategory = "stream"
	ErrBadResponse ErrorCategory = "bad_response"
	ErrUnknown     ErrorCategory = "unknown"
)

// Metrics tracks streaming statistics using atomic counters for
// lock-free reads on the hot path.
type Metrics struct {
	totalStreams   atomic.Int64
	successStreams atomic.Int64
	failedStreams  atomic.Int64
	retries        atomic.Int64
	startTime      time.Time

	mu          sync.Mutex
	errorCounts map[ErrorCategory]int64
}

// NewMetrics creates a new Metrics instance.
func NewMetrics() *Metrics {
	return &Metrics{
		startTime:   time.Now(),
		errorCounts: make(map[ErrorCategory]int64),
	}
}

// RecordSuccess increments the success counter.
func (m *Metrics) RecordSuccess() {
	m.totalStreams.Add(1)
	m.successStreams.Add(1)
}

// RecordFailure increments the failure counter and records the error category.
func (m *Metrics) RecordFailure(cat ErrorCategory) {
	m.totalStreams.Add(1)
	m.failedStreams.Add(1)

	m.mu.Lock()
	m.errorCounts[cat]++
	m.mu.Unlock()
}

// RecordRetry increments the retry counter.
func (m *Metrics) RecordRetry() {
	m.retries.Add(1)
}

// Snapshot holds a point-in-time copy of metrics.
type Snapshot struct {
	Duration    time.Duration
	Total       int64
	Successes   int64
	Failures    int64
	Retries     int64
	SuccessRate float64
	Errors      map[ErrorCategory]int64
}

// Snapshot returns a consistent point-in-time view of all metrics.
func (m *Metrics) Snapshot() Snapshot {
	total := m.totalStreams.Load()
	successes := m.successStreams.Load()

	var rate float64
	if total > 0 {
		rate = float64(successes) / float64(total) * 100
	}

	m.mu.Lock()
	errors := make(map[ErrorCategory]int64, len(m.errorCounts))
	for k, v := range m.errorCounts {
		errors[k] = v
	}
	m.mu.Unlock()

	return Snapshot{
		Duration:    time.Since(m.startTime),
		Total:       total,
		Successes:   successes,
		Failures:    m.failedStreams.Load(),
		Retries:     m.retries.Load(),
		SuccessRate: rate,
		Errors:      errors,
	}
}
