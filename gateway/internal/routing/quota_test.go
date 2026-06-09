package routing

import (
	"testing"
	"time"
)

func TestQuota_NewWindow(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	q.RecordRequest("claude-max", false)

	w := q.CurrentWindow("claude-max")
	if w == nil {
		t.Fatal("expected window after first request")
	}
	if w.RequestCount != 1 {
		t.Errorf("expected 1 request, got %d", w.RequestCount)
	}
}

func TestQuota_IncrementInWindow(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	q.RecordRequest("claude-max", false)
	q.RecordRequest("claude-max", false)
	q.RecordRequest("claude-max", true) // error

	w := q.CurrentWindow("claude-max")
	if w.RequestCount != 3 {
		t.Errorf("expected 3 requests, got %d", w.RequestCount)
	}
	if w.ErrorCount != 1 {
		t.Errorf("expected 1 error, got %d", w.ErrorCount)
	}
}

func TestQuota_WindowRollover(t *testing.T) {
	q := NewQuotaTracker(100 * time.Millisecond) // short window for test
	q.RecordRequest("claude-max", false)

	time.Sleep(150 * time.Millisecond)
	q.RecordRequest("claude-max", false)

	w := q.CurrentWindow("claude-max")
	if w.RequestCount != 1 {
		t.Errorf("expected 1 request in new window, got %d", w.RequestCount)
	}
}

func TestQuota_ExhaustionOn429(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	q.MarkExhausted("claude-max", "429 rate limit")

	if q.HasQuota("claude-max") {
		t.Error("expected exhausted after 429")
	}
}

func TestQuota_ExhaustionOnHighErrorRate(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	// 9 errors out of 10 requests = 90% error rate > 80% threshold
	for i := 0; i < 1; i++ {
		q.RecordRequest("claude-max", false)
	}
	for i := 0; i < 9; i++ {
		q.RecordRequest("claude-max", true)
	}

	if q.HasQuota("claude-max") {
		t.Error("expected exhausted with >80% error rate")
	}
}

func TestQuota_ResetOnWindowRoll(t *testing.T) {
	q := NewQuotaTracker(100 * time.Millisecond)
	q.MarkExhausted("claude-max", "429")

	if q.HasQuota("claude-max") {
		t.Error("should be exhausted before rollover")
	}

	time.Sleep(150 * time.Millisecond)
	// New window resets exhaustion
	if !q.HasQuota("claude-max") {
		t.Error("should have quota after window rollover")
	}
}

func TestQuota_ManualReset(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	q.MarkExhausted("claude-max", "429")
	q.ResetQuota("claude-max")

	if !q.HasQuota("claude-max") {
		t.Error("expected quota after manual reset")
	}
}

func TestQuota_HasQuota_UnknownProvider(t *testing.T) {
	q := NewQuotaTracker(5 * time.Hour)
	if !q.HasQuota("unknown") {
		t.Error("unknown provider should have quota by default")
	}
}
