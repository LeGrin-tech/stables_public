package copilot

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// InitiatorStore tracks consecutive agent calls per client.
type InitiatorStore interface {
	// GetAndRecord returns the initiator to use and updates the state.
	// clientID is the unique identifier for the client.
	// detected is the initiator detected from the messages.
	GetAndRecord(ctx context.Context, clientID string, detected string) (string, error)
}

// RedisInitiatorStore implements InitiatorStore using Redis.
type RedisInitiatorStore struct {
	client               *redis.Client
	prefix               string
	ttl                  time.Duration
	maxConsecutiveAgents int
}

func NewRedisInitiatorStore(client *redis.Client) *RedisInitiatorStore {
	return &RedisInitiatorStore{
		client:               client,
		prefix:               "copilot:init:",
		ttl:                  24 * time.Hour,
		maxConsecutiveAgents: 10,
	}
}

func (s *RedisInitiatorStore) GetAndRecord(ctx context.Context, clientID string, detected string) (string, error) {
	key := s.prefix + clientID

	// Atomic increment if detected is agent, otherwise reset to 0.
	// We also want to know if it's the first call.
	// Since we want "first call = user", we can use the existence of the key.

	// Lua script to handle logic atomically
	// ARGV[1] = detected ("user" or "agent")
	// ARGV[2] = maxConsecutiveAgents
	// ARGV[3] = ttl in seconds
	script := `
		local current = redis.call("GET", KEYS[1])
		local detected = ARGV[1]
		local max_agents = tonumber(ARGV[2])
		local ttl = tonumber(ARGV[3])

		if not current then
			-- First call ever for this client, force user
			redis.call("SET", KEYS[1], "0", "EX", ttl)
			return "user"
		end

		if detected == "user" then
			redis.call("SET", KEYS[1], "0", "EX", ttl)
			return "user"
		end

		-- Detected is agent
		local count = redis.call("INCR", KEYS[1])
		redis.call("EXPIRE", KEYS[1], ttl)

		if count > max_agents then
			-- Exceeded limit, force user and reset
			redis.call("SET", KEYS[1], "0", "EX", ttl)
			return "user"
		end

		return "agent"
	`

	res, err := s.client.Eval(ctx, script, []string{key}, detected, s.maxConsecutiveAgents, int(s.ttl.Seconds())).Result()
	if err != nil {
		return detected, err
	}

	return res.(string), nil
}

// InMemoryInitiatorStore is a fallback for when Redis is unavailable.
// It is thread-safe and implements simple TTL-based eviction to prevent memory leaks.
type InMemoryInitiatorStore struct {
	mu                   sync.Mutex
	counts               map[string]initiatorState
	maxConsecutiveAgents int
	ttl                  time.Duration
	stopCleanup          chan struct{}
}

type initiatorState struct {
	count  int
	lastAt time.Time
}

func NewInMemoryInitiatorStore() *InMemoryInitiatorStore {
	s := &InMemoryInitiatorStore{
		counts:               make(map[string]initiatorState),
		maxConsecutiveAgents: 10,
		ttl:                  24 * time.Hour,
		stopCleanup:          make(chan struct{}),
	}
	go s.cleanupLoop()
	return s
}

// Close stops the background cleanup loop.
func (s *InMemoryInitiatorStore) Close() {
	close(s.stopCleanup)
}

func (s *InMemoryInitiatorStore) cleanupLoop() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			for id, state := range s.counts {
				if now.Sub(state.lastAt) > s.ttl {
					delete(s.counts, id)
				}
			}
			s.mu.Unlock()
		case <-s.stopCleanup:
			return
		}
	}
}

func (s *InMemoryInitiatorStore) GetAndRecord(ctx context.Context, clientID string, detected string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, exists := s.counts[clientID]
	if !exists {
		// First call ever for this client, force user
		s.counts[clientID] = initiatorState{count: 0, lastAt: time.Now()}
		return "user", nil
	}

	if detected == "user" {
		s.counts[clientID] = initiatorState{count: 0, lastAt: time.Now()}
		return "user", nil
	}

	// Detected is agent
	newCount := state.count + 1
	if newCount > s.maxConsecutiveAgents {
		// Exceeded limit, force user and reset
		s.counts[clientID] = initiatorState{count: 0, lastAt: time.Now()}
		return "user", nil
	}

	s.counts[clientID] = initiatorState{count: newCount, lastAt: time.Now()}
	return "agent", nil
}
