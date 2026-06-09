package ratelimit

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
)

// Limiter implements a per-client sliding window rate limiter.
// For Phase 1 this uses in-memory storage. Phase 2+ can swap to Redis.
type Limiter struct {
	mu      sync.Mutex
	windows map[string][]time.Time // clientID → request timestamps
}

// New creates a new in-memory rate limiter.
func New() *Limiter {
	return &Limiter{
		windows: make(map[string][]time.Time),
	}
}

// Allow checks whether a request is within the client's rate limit.
// Returns (allowed bool, retryAfter time.Duration).
func (l *Limiter) Allow(clientID string, limitRPM int) (bool, time.Duration) {
	allowed, _, _, retryAfter := l.Check(clientID, limitRPM)
	return allowed, retryAfter
}

// Check checks rate limit and returns detailed state for response headers.
// Returns (allowed, remaining count, window reset time, retryAfter duration).
func (l *Limiter) Check(clientID string, limitRPM int) (bool, int, time.Time, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-time.Minute)
	resetAt := now.Add(time.Minute)

	// Prune expired entries
	timestamps := l.windows[clientID]
	valid := timestamps[:0]
	for _, t := range timestamps {
		if t.After(windowStart) {
			valid = append(valid, t)
		}
	}

	// Reset time: when the oldest entry in window expires
	if len(valid) > 0 {
		resetAt = valid[0].Add(time.Minute)
	}

	if len(valid) >= limitRPM {
		retryAfter := valid[0].Add(time.Minute).Sub(now)
		if retryAfter < 0 {
			retryAfter = time.Second
		}
		l.windows[clientID] = valid
		remaining := limitRPM - len(valid)
		if remaining < 0 {
			remaining = 0
		}
		return false, remaining, resetAt, retryAfter
	}

	l.windows[clientID] = append(valid, now)
	remaining := limitRPM - len(valid) - 1
	if remaining < 0 {
		remaining = 0
	}
	return true, remaining, resetAt, 0
}

// Middleware returns HTTP middleware that enforces rate limits.
func (l *Limiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := pluginauth.ClientFromContext(r.Context())
		if !ok {
			// No client in context — let auth middleware handle it
			next.ServeHTTP(w, r)
			return
		}

		rpm := client.RateLimitRPM
		if rpm <= 0 {
			rpm = 60
		}

		allowed, remaining, resetAt, retryAfter := l.Check(client.ID, rpm)

		// Standard rate limit headers (v1 parity)
		w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", rpm))
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))
		w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", resetAt.Unix()))

		if !allowed {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", fmt.Sprintf("%.0f", retryAfter.Seconds()))
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "rate limit exceeded",
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}
