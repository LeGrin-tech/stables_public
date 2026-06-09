package routing

import (
	"sync"
	"testing"
)

func TestProviderSemaphore_TryAcquire_Basic(t *testing.T) {
	ps := NewProviderSemaphore(2)

	if !ps.TryAcquire("p1") {
		t.Fatal("first acquire should succeed")
	}
	if !ps.TryAcquire("p1") {
		t.Fatal("second acquire should succeed (limit=2)")
	}
	if ps.TryAcquire("p1") {
		t.Fatal("third acquire should fail (limit=2 reached)")
	}
}

func TestProviderSemaphore_Release_FreesSlot(t *testing.T) {
	ps := NewProviderSemaphore(1)

	if !ps.TryAcquire("p1") {
		t.Fatal("first acquire should succeed")
	}
	if ps.TryAcquire("p1") {
		t.Fatal("second acquire should fail (limit=1)")
	}

	ps.Release("p1")

	if !ps.TryAcquire("p1") {
		t.Fatal("acquire after release should succeed")
	}
}

func TestProviderSemaphore_IndependentPerProvider(t *testing.T) {
	ps := NewProviderSemaphore(1)

	if !ps.TryAcquire("p1") {
		t.Fatal("p1 acquire should succeed")
	}
	// p1 is at limit, but p2 should be independent
	if !ps.TryAcquire("p2") {
		t.Fatal("p2 acquire should succeed independently of p1")
	}
	if ps.TryAcquire("p1") {
		t.Fatal("p1 second acquire should fail")
	}
	if ps.TryAcquire("p2") {
		t.Fatal("p2 second acquire should fail")
	}
}

func TestProviderSemaphore_InFlight(t *testing.T) {
	ps := NewProviderSemaphore(5)

	if ps.InFlight("p1") != 0 {
		t.Fatalf("expected 0 in-flight, got %d", ps.InFlight("p1"))
	}

	ps.TryAcquire("p1")
	ps.TryAcquire("p1")

	if ps.InFlight("p1") != 2 {
		t.Fatalf("expected 2 in-flight, got %d", ps.InFlight("p1"))
	}

	ps.Release("p1")

	if ps.InFlight("p1") != 1 {
		t.Fatalf("expected 1 in-flight after release, got %d", ps.InFlight("p1"))
	}
}

func TestProviderSemaphore_DefaultMax(t *testing.T) {
	// max <= 0 should use DefaultMaxConcurrency
	ps := NewProviderSemaphore(0)

	for i := 0; i < DefaultMaxConcurrency; i++ {
		if !ps.TryAcquire("p1") {
			t.Fatalf("acquire %d should succeed (default max=%d)", i+1, DefaultMaxConcurrency)
		}
	}
	if ps.TryAcquire("p1") {
		t.Fatalf("acquire %d should fail (default max=%d reached)", DefaultMaxConcurrency+1, DefaultMaxConcurrency)
	}
}

func TestProviderSemaphore_ConcurrentSafe(t *testing.T) {
	const limit = 5
	const goroutines = 50

	ps := NewProviderSemaphore(limit)

	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		maxSeen int
	)

	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			if ps.TryAcquire("p1") {
				current := ps.InFlight("p1")
				mu.Lock()
				if current > maxSeen {
					maxSeen = current
				}
				mu.Unlock()
				ps.Release("p1")
			}
		}()
	}
	wg.Wait()

	if maxSeen > limit {
		t.Fatalf("concurrency limit violated: saw %d in-flight, limit=%d", maxSeen, limit)
	}
	if ps.InFlight("p1") != 0 {
		t.Fatalf("expected 0 in-flight after all goroutines done, got %d", ps.InFlight("p1"))
	}
}

func TestProviderSemaphore_Release_Idempotent_NoopOnEmpty(t *testing.T) {
	ps := NewProviderSemaphore(2)
	// Release without acquire should not panic (defensive no-op)
	ps.Release("p1")
	// Should still be able to acquire normally
	if !ps.TryAcquire("p1") {
		t.Fatal("acquire after spurious release should succeed")
	}
}
