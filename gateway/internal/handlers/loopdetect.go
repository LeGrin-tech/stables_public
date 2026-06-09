package handlers

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

const (
	ringSize       = 20               // max calls tracked per client
	loopWindow     = 5                // consecutive identical calls to trigger loop detection
	loopTimeWindow = 30 * time.Second // all loopWindow calls must fall within this duration
	maxClients     = 1000             // cap to prevent memory leak
)

// LoopDetector detects repeated identical requests from the same client.
// In-memory ring buffer per client, safe for concurrent use.
type LoopDetector struct {
	mu      sync.Mutex
	buffers map[string]*ring
}

type ring struct {
	entries []entry
}

type entry struct {
	hash string
	ts   time.Time
}

// NewLoopDetector creates a new loop detector.
func NewLoopDetector() *LoopDetector {
	return &LoopDetector{
		buffers: make(map[string]*ring),
	}
}

// RecordAndCheck records a request and returns true if the client is looping
// (last loopWindow requests have identical prompt hash).
func (d *LoopDetector) RecordAndCheck(clientID string, body []byte) bool {
	if d == nil {
		return false
	}

	hash := hashBody(body)

	d.mu.Lock()
	defer d.mu.Unlock()

	r, ok := d.buffers[clientID]
	if !ok {
		r = &ring{}
		d.buffers[clientID] = r
		// Cap total clients
		if len(d.buffers) > maxClients {
			for k := range d.buffers {
				delete(d.buffers, k)
				break
			}
		}
	}

	r.entries = append(r.entries, entry{hash: hash, ts: time.Now()})
	if len(r.entries) > ringSize {
		r.entries = r.entries[1:]
	}

	return d.isLooping(r)
}

func (d *LoopDetector) isLooping(r *ring) bool {
	if len(r.entries) < loopWindow {
		return false
	}
	last := r.entries[len(r.entries)-loopWindow:]
	// All hashes must match.
	for _, e := range last {
		if e.hash != last[0].hash {
			return false
		}
	}
	// All loopWindow entries must fall within the time window.
	// Legitimate retries spread over minutes should not trigger.
	if last[len(last)-1].ts.Sub(last[0].ts) > loopTimeWindow {
		return false
	}
	return true
}

// hashBody hashes the full request body. The older prefix/suffix-only hashing caused
// false loop positives for templated agent prompts whose middle section varied.
func hashBody(body []byte) string {
	h := sha256.Sum256(body)
	return fmt.Sprintf("%x", h[:16])
}

const (
	retryWindow   = 5 * time.Minute // v1 parity: RETRY_WINDOW_MS = 300000
	retryRingSize = 50              // v1 parity: last 50 calls per client
)

// RetryDetector detects when a client retries the same prompt within a time window.
// Unlike LoopDetector (which blocks on consecutive identical calls), RetryDetector
// is observability-only: it flags retries via response header but does not block.
// Mirrors v1: checkRetry() / registerForRetry().
type RetryDetector struct {
	mu      sync.Mutex
	buffers map[string][]entry
}

// NewRetryDetector creates a new retry detector.
func NewRetryDetector() *RetryDetector {
	return &RetryDetector{
		buffers: make(map[string][]entry),
	}
}

// RecordAndCheck records a request and returns true if the same prompt hash
// was seen within the retry window (5 minutes).
func (d *RetryDetector) RecordAndCheck(clientID string, body []byte) bool {
	if d == nil {
		return false
	}

	hash := hashBody(body)
	now := time.Now()

	d.mu.Lock()
	defer d.mu.Unlock()

	entries := d.buffers[clientID]

	// Check for retry: same hash within window
	isRetry := false
	for _, e := range entries {
		if e.hash == hash && now.Sub(e.ts) < retryWindow {
			isRetry = true
			break
		}
	}

	// Record this call
	entries = append(entries, entry{hash: hash, ts: now})
	if len(entries) > retryRingSize {
		entries = entries[1:]
	}

	// Evict stale entries
	cutoff := now.Add(-retryWindow)
	fresh := 0
	for _, e := range entries {
		if e.ts.After(cutoff) {
			entries[fresh] = e
			fresh++
		}
	}
	entries = entries[:fresh]

	d.buffers[clientID] = entries

	// Cap total clients
	if len(d.buffers) > maxClients {
		for k := range d.buffers {
			delete(d.buffers, k)
			break
		}
	}

	return isRetry
}
