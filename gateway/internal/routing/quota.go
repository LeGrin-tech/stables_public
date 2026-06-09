package routing

import (
	"sync"
	"time"
)

const (
	errorRateThreshold = 0.8 // 80% error rate → exhausted
	minRequestsForRate = 10  // need at least 10 requests before checking error rate
)

// QuotaWindow tracks usage within a rolling time window.
type QuotaWindow struct {
	Start        time.Time
	RequestCount int
	ErrorCount   int
	IsExhausted  bool
	Reason       string
}

// QuotaTracker tracks per-provider usage in rolling windows.
type QuotaTracker struct {
	mu       sync.RWMutex
	windows  map[string]*QuotaWindow
	duration time.Duration
}

// NewQuotaTracker creates a quota tracker with the given window duration.
func NewQuotaTracker(windowDuration time.Duration) *QuotaTracker {
	return &QuotaTracker{
		windows:  make(map[string]*QuotaWindow),
		duration: windowDuration,
	}
}

// RecordRequest records a request for a provider. isError marks it as failed.
func (q *QuotaTracker) RecordRequest(provider string, isError bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	w := q.getOrCreateWindow(provider)
	w.RequestCount++
	if isError {
		w.ErrorCount++
	}

	// Auto-exhaust on high error rate
	if w.RequestCount >= minRequestsForRate {
		rate := float64(w.ErrorCount) / float64(w.RequestCount)
		if rate > errorRateThreshold {
			w.IsExhausted = true
			w.Reason = "high error rate"
		}
	}
}

// MarkExhausted explicitly marks a provider as quota-exhausted (e.g., on 429).
func (q *QuotaTracker) MarkExhausted(provider string, reason string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	w := q.getOrCreateWindow(provider)
	w.IsExhausted = true
	w.Reason = reason
}

// ResetQuota manually resets a provider's exhaustion state.
func (q *QuotaTracker) ResetQuota(provider string) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if w, ok := q.windows[provider]; ok {
		w.IsExhausted = false
		w.Reason = ""
		w.ErrorCount = 0
	}
}

// HasQuota returns true if the provider has available quota.
func (q *QuotaTracker) HasQuota(provider string) bool {
	q.mu.RLock()
	defer q.mu.RUnlock()

	w, ok := q.windows[provider]
	if !ok {
		return true // unknown provider = no quota tracking yet
	}

	// Window expired → quota resets
	if time.Now().After(w.Start.Add(q.duration)) {
		return true
	}

	return !w.IsExhausted
}

// CurrentWindow returns the current quota window for a provider (nil if none).
func (q *QuotaTracker) CurrentWindow(provider string) *QuotaWindow {
	q.mu.RLock()
	defer q.mu.RUnlock()

	w, ok := q.windows[provider]
	if !ok {
		return nil
	}

	// If window expired, return nil (will be recreated on next request)
	if time.Now().After(w.Start.Add(q.duration)) {
		return nil
	}

	return w
}

// getOrCreateWindow returns the current window, creating a new one if needed.
// Must be called with q.mu held.
func (q *QuotaTracker) getOrCreateWindow(provider string) *QuotaWindow {
	w, ok := q.windows[provider]
	if !ok || time.Now().After(w.Start.Add(q.duration)) {
		w = &QuotaWindow{Start: time.Now()}
		q.windows[provider] = w
	}
	return w
}
