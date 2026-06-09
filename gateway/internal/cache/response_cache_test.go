package cache

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func newTestClient() *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
		DB:   15, // use separate DB for tests
	})
}

func skipIfNoRedis(t *testing.T) *redis.Client {
	t.Helper()
	client := newTestClient()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available: %v", err)
	}
	return client
}

func TestIsCacheable(t *testing.T) {
	if !IsCacheable([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)) {
		t.Error("should be cacheable")
	}
	if IsCacheable([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`)) {
		t.Error("streaming should not be cacheable")
	}
	if IsCacheable([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0.7}`)) {
		t.Error("temp>0 should not be cacheable")
	}
}

func TestResponseCache_SetGet(t *testing.T) {
	client := skipIfNoRedis(t)
	defer client.FlushDB(context.Background())

	c := New(client, 30*time.Second)
	ctx := context.Background()

	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	entry := &Entry{
		Body:       []byte(`{"choices":[{"message":{"content":"Hi!"}}]}`),
		StatusCode: 200,
		Provider:   "openai",
	}

	// Get before set → nil
	if got := c.Get(ctx, body); got != nil {
		t.Errorf("expected nil before set, got %+v", got)
	}

	// Set
	c.Set(ctx, body, entry)

	// Get after set → entry
	got := c.Get(ctx, body)
	if got == nil {
		t.Fatal("expected cached entry after set")
	}
	if string(got.Body) != string(entry.Body) {
		t.Errorf("body = %q, want %q", string(got.Body), string(entry.Body))
	}
	if got.StatusCode != 200 {
		t.Errorf("status = %d, want 200", got.StatusCode)
	}
	if got.Provider != "openai" {
		t.Errorf("provider = %q, want openai", got.Provider)
	}
}

func TestResponseCache_DoesNotCacheErrors(t *testing.T) {
	client := skipIfNoRedis(t)
	defer client.FlushDB(context.Background())

	c := New(client, 30*time.Second)
	ctx := context.Background()

	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"fail"}],"temperature":0}`)
	entry := &Entry{
		Body:       []byte(`{"error":"rate limited"}`),
		StatusCode: 429,
		Provider:   "openai",
	}

	c.Set(ctx, body, entry)

	if got := c.Get(ctx, body); got != nil {
		t.Error("should not cache error responses")
	}
}

func TestResponseCache_StreamingNotCached(t *testing.T) {
	client := skipIfNoRedis(t)
	defer client.FlushDB(context.Background())

	c := New(client, 30*time.Second)
	ctx := context.Background()

	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`)
	entry := &Entry{Body: []byte(`ok`), StatusCode: 200}

	c.Set(ctx, body, entry)
	if got := c.Get(ctx, body); got != nil {
		t.Error("streaming should not be cached")
	}
}

func TestResponseCache_DifferentBodiesDifferentCache(t *testing.T) {
	client := skipIfNoRedis(t)
	defer client.FlushDB(context.Background())

	c := New(client, 30*time.Second)
	ctx := context.Background()

	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	body2 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"world"}],"temperature":0}`)

	c.Set(ctx, body1, &Entry{Body: []byte("resp1"), StatusCode: 200})
	c.Set(ctx, body2, &Entry{Body: []byte("resp2"), StatusCode: 200})

	got1 := c.Get(ctx, body1)
	got2 := c.Get(ctx, body2)
	if got1 == nil || got2 == nil {
		t.Fatal("expected both entries cached")
	}
	if string(got1.Body) != "resp1" {
		t.Errorf("body1 = %q, want resp1", string(got1.Body))
	}
	if string(got2.Body) != "resp2" {
		t.Errorf("body2 = %q, want resp2", string(got2.Body))
	}
}

func TestResponseCache_Stats(t *testing.T) {
	client := redis.NewClient(&redis.Options{
		Addr:        "localhost:1",
		DialTimeout: 100 * time.Millisecond,
	})
	c := New(client, 30*time.Second)
	ctx := context.Background()

	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)

	// Miss (unreachable Redis)
	c.Get(ctx, body)
	c.Get(ctx, body)
	// Set (will fail, so sets counter stays 0)
	c.Set(ctx, body, &Entry{Body: []byte("ok"), StatusCode: 200})

	stats := c.GetStats()
	if stats.Misses != 2 {
		t.Errorf("misses = %d, want 2", stats.Misses)
	}
	if stats.Hits != 0 {
		t.Errorf("hits = %d, want 0", stats.Hits)
	}
	if stats.Sets != 0 {
		t.Errorf("sets = %d, want 0 (Redis unreachable)", stats.Sets)
	}
	if stats.TTL != "30s" {
		t.Errorf("ttl = %q, want 30s", stats.TTL)
	}
}

func TestResponseCache_FailOpenOnBadClient(t *testing.T) {
	// Use an unreachable Redis address
	client := redis.NewClient(&redis.Options{
		Addr:        "localhost:1",
		DialTimeout: 100 * time.Millisecond,
	})

	c := New(client, 30*time.Second)
	ctx := context.Background()

	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)

	// Should not panic, just return nil
	if got := c.Get(ctx, body); got != nil {
		t.Error("expected nil on unreachable Redis")
	}

	// Should not panic
	c.Set(ctx, body, &Entry{Body: []byte("ok"), StatusCode: 200})
}

// TestResponseCache_GetWithNonRedisNilError tests the branch at response_cache.go:66
// where err != redis.Nil (i.e., a real Redis error, not just cache miss).
// This exercises the errLogged.Do branch where first Redis error is logged.
func TestResponseCache_GetWithNonRedisNilError(t *testing.T) {
	// Use localhost:1 (unreachable) to force a real Redis connection error
	// This triggers the err != redis.Nil branch, not redis.Nil (which is just cache miss)
	client := redis.NewClient(&redis.Options{
		Addr:        "localhost:1",
		DialTimeout: 100 * time.Millisecond,
		ReadTimeout: 100 * time.Millisecond,
	})

	c := New(client, 30*time.Second)
	ctx := context.Background()
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)

	// First Get should miss and trigger error logging path
	got := c.Get(ctx, body)
	if got != nil {
		t.Error("expected nil on Redis error")
	}

	stats := c.GetStats()
	if stats.Misses != 1 {
		t.Errorf("misses = %d, want 1", stats.Misses)
	}
}

// TestResponseCache_SetWithRedisError tests the branch at response_cache.go:101-107
// where Set encounters a Redis error - verifies fail-open behavior.
func TestResponseCache_SetWithRedisError(t *testing.T) {
	client := redis.NewClient(&redis.Options{
		Addr:        "localhost:1",
		DialTimeout: 100 * time.Millisecond,
		ReadTimeout: 100 * time.Millisecond,
	})

	c := New(client, 30*time.Second)
	ctx := context.Background()
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)
	entry := &Entry{Body: []byte(`{"ok":true}`), StatusCode: 200, Provider: "test"}

	// Set should fail silently (fail-open) - no panic
	c.Set(ctx, body, entry)

	stats := c.GetStats()
	if stats.Sets != 0 {
		t.Errorf("sets = %d, want 0 (Redis unreachable)", stats.Sets)
	}
}

// TestResponseCache_SetSkipsEmptyBody tests the dedup key empty check in Set.
// When HashRequest returns empty string, Set returns early without incrementing counter.
func TestResponseCache_SetSkipsEmptyBody(t *testing.T) {
	client := skipIfNoRedis(t)
	defer client.FlushDB(context.Background())

	c := New(client, 30*time.Second)

	// Empty body (missing model/messages) produces empty hash
	c.Set(context.Background(), []byte(`{}`), &Entry{StatusCode: 200})

	stats := c.GetStats()
	if stats.Sets != 0 {
		t.Errorf("sets = %d, want 0 for empty hash key", stats.Sets)
	}
}
