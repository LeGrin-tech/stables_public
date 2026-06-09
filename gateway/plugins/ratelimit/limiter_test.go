package ratelimit

import (
	"testing"
	"time"
)

func TestRateLimiter_UnderLimit(t *testing.T) {
	l := New()
	for i := 0; i < 5; i++ {
		allowed, _ := l.Allow("client1", 10)
		if !allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}
}

func TestRateLimiter_AtLimit(t *testing.T) {
	l := New()
	// Fill up the limit
	for i := 0; i < 3; i++ {
		allowed, _ := l.Allow("client1", 3)
		if !allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}

	// Next request should be blocked
	allowed, retryAfter := l.Allow("client1", 3)
	if allowed {
		t.Fatal("request should be blocked at limit")
	}
	if retryAfter <= 0 {
		t.Errorf("retryAfter should be positive, got %v", retryAfter)
	}
}

func TestRateLimiter_WindowSlides(t *testing.T) {
	l := New()

	// Inject an old timestamp directly to simulate time passage
	l.mu.Lock()
	l.windows["client1"] = []time.Time{
		time.Now().Add(-59 * time.Second), // almost expired
		time.Now().Add(-58 * time.Second),
	}
	l.mu.Unlock()

	// With limit of 2, this should still allow because window slides
	// Wait for oldest to expire
	time.Sleep(2 * time.Second)

	allowed, _ := l.Allow("client1", 2)
	if !allowed {
		t.Fatal("request should be allowed after window slides")
	}
}

func TestRateLimiter_Check_ReturnsState(t *testing.T) {
	l := New()

	// First request: should be allowed with remaining = limit - 1
	allowed, remaining, resetAt, retryAfter := l.Check("c1", 5)
	if !allowed {
		t.Fatal("first request should be allowed")
	}
	if remaining != 4 {
		t.Errorf("remaining = %d, want 4", remaining)
	}
	if resetAt.Before(time.Now()) {
		t.Error("resetAt should be in the future")
	}
	if retryAfter != 0 {
		t.Errorf("retryAfter should be 0 for allowed request, got %v", retryAfter)
	}

	// Fill up to limit
	for i := 0; i < 4; i++ {
		l.Check("c1", 5)
	}

	// Over limit: blocked
	allowed, remaining, _, retryAfter = l.Check("c1", 5)
	if allowed {
		t.Fatal("should be blocked at limit")
	}
	if remaining != 0 {
		t.Errorf("remaining = %d, want 0", remaining)
	}
	if retryAfter <= 0 {
		t.Error("retryAfter should be positive when blocked")
	}
}

func TestRateLimiter_PerClient(t *testing.T) {
	l := New()

	// Fill up client1
	for i := 0; i < 2; i++ {
		l.Allow("client1", 2)
	}

	// client1 should be blocked
	allowed, _ := l.Allow("client1", 2)
	if allowed {
		t.Fatal("client1 should be blocked")
	}

	// client2 should be fine
	allowed, _ = l.Allow("client2", 2)
	if !allowed {
		t.Fatal("client2 should be allowed (independent limit)")
	}
}
