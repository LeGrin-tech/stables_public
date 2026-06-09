package routing

import "sync"

// ProviderSemaphore caps the number of concurrent in-flight requests per provider.
//
// This prevents a single degraded provider from monopolising goroutines and
// connection pool slots when it is slow (e.g. timing out at 30 s). Without a
// cap, a provider that hangs on every request will accumulate unbounded
// in-flight goroutines until the process runs out of memory or file descriptors.
//
// The semaphore is non-blocking: TryAcquire returns false immediately when the
// limit is reached, allowing the caller to skip the provider and try the next
// one in the fallback chain. This is intentionally different from a blocking
// semaphore — we want fast fallback, not queuing.
//
// Default limit: 100 concurrent requests per provider. This was increased
// from 20 to support high-throughput clients and modern multi-agent systems
// without artificial throttling, while still providing a safety valve.
const DefaultMaxConcurrency = 100

// ProviderSemaphore is safe for concurrent use.
type ProviderSemaphore struct {
	max      int
	mu       sync.Mutex
	channels map[string]chan struct{}
}

// NewProviderSemaphore creates a semaphore with the given per-provider limit.
// Pass DefaultMaxConcurrency unless you have a specific reason to override.
func NewProviderSemaphore(max int) *ProviderSemaphore {
	if max <= 0 {
		max = DefaultMaxConcurrency
	}
	return &ProviderSemaphore{
		max:      max,
		channels: make(map[string]chan struct{}),
	}
}

// getOrCreate returns the buffered channel for a provider, creating it on first use.
// Must be called with ps.mu held.
func (ps *ProviderSemaphore) getOrCreate(name string) chan struct{} {
	ch, ok := ps.channels[name]
	if !ok {
		ch = make(chan struct{}, ps.max)
		ps.channels[name] = ch
	}
	return ch
}

// TryAcquire attempts to acquire a slot for the named provider.
// Returns true if a slot was acquired (caller must call Release when done).
// Returns false immediately if the provider is at its concurrency limit.
func (ps *ProviderSemaphore) TryAcquire(name string) bool {
	ps.mu.Lock()
	ch := ps.getOrCreate(name)
	ps.mu.Unlock()

	select {
	case ch <- struct{}{}:
		return true
	default:
		return false
	}
}

// Release returns a slot for the named provider.
// Must be called exactly once for each successful TryAcquire.
func (ps *ProviderSemaphore) Release(name string) {
	ps.mu.Lock()
	ch := ps.getOrCreate(name)
	ps.mu.Unlock()

	select {
	case <-ch:
	default:
		// Should never happen if TryAcquire/Release are paired correctly.
		// Defensive no-op to avoid panic.
	}
}

// InFlight returns the current number of in-flight requests for a provider.
// Intended for metrics and tests only.
func (ps *ProviderSemaphore) InFlight(name string) int {
	ps.mu.Lock()
	ch := ps.getOrCreate(name)
	ps.mu.Unlock()
	return len(ch)
}
