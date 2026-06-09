package cache

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/stables-dev/stables/gateway/internal/dedup"
)

// Entry is the cached response stored in Redis.
type Entry struct {
	Body       []byte `json:"body"`
	StatusCode int    `json:"status_code"`
	Provider   string `json:"provider"`
}

// Stats holds response cache hit/miss counters.
type Stats struct {
	Hits   int64  `json:"hits"`
	Misses int64  `json:"misses"`
	Sets   int64  `json:"sets"`
	TTL    string `json:"ttl"`
}

// ResponseCache caches non-streaming temperature=0 LLM responses in Redis.
// All methods are safe for concurrent use and fail-open (Redis errors = cache miss).
type ResponseCache struct {
	client    *redis.Client
	ttl       time.Duration
	prefix    string
	hits      atomic.Int64
	misses    atomic.Int64
	sets      atomic.Int64
	errLogged sync.Once // log first Redis error, suppress rest
}

// New creates a response cache backed by the given Redis client.
func New(client *redis.Client, ttl time.Duration) *ResponseCache {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &ResponseCache{
		client: client,
		ttl:    ttl,
		prefix: "llmr:cache:",
	}
}

// logCacheResult logs cache hit or miss with latency in milliseconds.
func logCacheResult(hit bool, key string, latencyMs int64) {
	if len(key) >= 8 {
		key = key[:8]
	}
	if hit {
		log.Printf("[cache] hit key_prefix=%s latency_ms=%d", key, latencyMs)
	} else {
		log.Printf("[cache] miss key_prefix=%s latency_ms=%d", key, latencyMs)
	}
}

// Get returns a cached response for the given request body, or nil if not cached.
// Returns nil on any Redis error (fail-open).
func (c *ResponseCache) Get(ctx context.Context, body []byte) *Entry {
	start := time.Now()
	key := dedup.HashRequest(body)
	if key == "" {
		return nil
	}

	data, err := c.client.Get(ctx, c.prefix+key).Bytes()
	latencyMs := time.Since(start).Milliseconds()
	if err != nil {
		logCacheResult(false, key, latencyMs)
		c.misses.Add(1)
		if err != redis.Nil {
			c.errLogged.Do(func() {
				log.Printf("WARN: cache get failed (further errors suppressed): %v", err)
			})
		}
		return nil
	}

	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		logCacheResult(false, key, latencyMs)
		c.misses.Add(1)
		log.Printf("WARN: cache unmarshal failed: %v", err)
		return nil
	}
	logCacheResult(true, key, latencyMs)
	c.hits.Add(1)
	return &entry
}

// Set stores a response in the cache. Only caches successful (2xx) responses.
// Silently ignores Redis errors (fail-open).
func (c *ResponseCache) Set(ctx context.Context, body []byte, entry *Entry) {
	if entry.StatusCode < 200 || entry.StatusCode >= 300 {
		return // don't cache errors
	}

	key := dedup.HashRequest(body)
	if key == "" {
		return
	}

	data, err := json.Marshal(entry)
	if err != nil {
		return
	}

	if err := c.client.Set(ctx, c.prefix+key, data, c.ttl).Err(); err != nil {
		c.errLogged.Do(func() {
			log.Printf("WARN: cache set failed (further errors suppressed): %v", err)
		})
	} else {
		c.sets.Add(1)
	}
}

// GetStats returns current cache statistics.
func (c *ResponseCache) GetStats() Stats {
	return Stats{
		Hits:   c.hits.Load(),
		Misses: c.misses.Load(),
		Sets:   c.sets.Load(),
		TTL:    c.ttl.String(),
	}
}

// IsCacheable checks if a request body is eligible for response caching
// (temperature=0, non-streaming, valid model+messages).
func IsCacheable(body []byte) bool {
	return dedup.IsDedupable(body)
}
