package store

import (
	"context"
	"log"
	"time"
)

// RetentionRunner periodically deletes old usage logs, fallback attempts, and trace events.
type RetentionRunner struct {
	usageStore    *UsageStore
	fallbackStore *FallbackAttemptStore
	traceStore    *TraceStore
	retention     time.Duration
	interval      time.Duration
	cancel        context.CancelFunc
}

// NewRetentionRunner creates a runner that deletes logs older than retention every interval.
// fallbackStore and traceStore are optional (nil = skip that cleanup).
func NewRetentionRunner(usageStore *UsageStore, fallbackStore *FallbackAttemptStore, retention, interval time.Duration) *RetentionRunner {
	return &RetentionRunner{
		usageStore:    usageStore,
		fallbackStore: fallbackStore,
		retention:     retention,
		interval:      interval,
	}
}

// SetTraceStore sets the optional trace store for retention cleanup.
func (r *RetentionRunner) SetTraceStore(s *TraceStore) {
	r.traceStore = s
}

// Start begins the periodic cleanup in a background goroutine.
func (r *RetentionRunner) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	go r.run(ctx)
}

// Stop cancels the background goroutine.
func (r *RetentionRunner) Stop() {
	if r.cancel != nil {
		r.cancel()
	}
}

func (r *RetentionRunner) run(ctx context.Context) {
	r.cleanup()

	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.cleanup()
		}
	}
}

func (r *RetentionRunner) cleanup() {
	cutoff := time.Now().Add(-r.retention)

	deleted, err := r.usageStore.DeleteOlderThan(cutoff)
	if err != nil {
		log.Printf("WARN: usage retention cleanup failed: %v", err)
	} else if deleted > 0 {
		log.Printf("retention: deleted %d usage logs older than %s", deleted, cutoff.Format(time.RFC3339))
	}

	if r.fallbackStore != nil {
		deleted, err := r.fallbackStore.DeleteOlderThan(cutoff)
		if err != nil {
			log.Printf("WARN: fallback retention cleanup failed: %v", err)
		} else if deleted > 0 {
			log.Printf("retention: deleted %d fallback attempts older than %s", deleted, cutoff.Format(time.RFC3339))
		}
	}

	if r.traceStore != nil {
		deleted, err := r.traceStore.DeleteOlderThan(cutoff)
		if err != nil {
			log.Printf("WARN: trace retention cleanup failed: %v", err)
		} else if deleted > 0 {
			log.Printf("retention: deleted %d trace events older than %s", deleted, cutoff.Format(time.RFC3339))
		}
	}
}
