package routing

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCircuitBreaker_StartsAvailable(t *testing.T) {
	cb := NewCircuitBreaker(nil)
	if !cb.IsAvailable("p1") {
		t.Error("unknown provider should be available")
	}
	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q, want CLOSED", s)
	}
}

func TestCircuitBreaker_OpensAfterThreshold(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// 4 failures: still closed
	for i := 0; i < 4; i++ {
		cb.RecordFailure("p1")
	}
	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q after 4 failures, want CLOSED", s)
	}

	// 5th failure: opens
	cb.RecordFailure("p1")
	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q after 5 failures, want OPEN", s)
	}

	// Should not be available when open
	if cb.IsAvailable("p1") {
		t.Error("OPEN provider should not be available")
	}
}

func TestCircuitBreaker_SuccessResetsFailures(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	for i := 0; i < 4; i++ {
		cb.RecordFailure("p1")
	}
	cb.RecordSuccess("p1") // resets
	for i := 0; i < 4; i++ {
		cb.RecordFailure("p1")
	}

	// Only 4 consecutive failures after reset — still closed
	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q, want CLOSED (success reset failures)", s)
	}
}

func TestCircuitBreaker_HalfOpenRecovery(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// Open the circuit
	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	if s := cb.GetState("p1"); s != StateOpen {
		t.Fatalf("expected OPEN, got %s", s)
	}

	// Simulate recovery timeout elapsed
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// IsAvailable should transition to HALF_OPEN
	if !cb.IsAvailable("p1") {
		t.Error("should be available after recovery timeout")
	}
	if s := cb.GetState("p1"); s != StateHalfOpen {
		t.Errorf("state = %q, want HALF_OPEN", s)
	}

	// 1 success should close it
	cb.RecordSuccess("p1")
	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q after 1 success, want CLOSED", s)
	}
}

func TestCircuitBreaker_HalfOpenFailureReopens(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// Open then recover to half-open
	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()
	cb.IsAvailable("p1") // triggers HALF_OPEN

	// Failure in HALF_OPEN → back to OPEN
	cb.RecordFailure("p1")
	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q after HALF_OPEN failure, want OPEN", s)
	}
}

func TestCircuitBreaker_PerProvider(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// Open p1
	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}

	// p2 should be unaffected
	if !cb.IsAvailable("p2") {
		t.Error("p2 should be available independently")
	}
	if cb.IsAvailable("p1") {
		t.Error("p1 should be unavailable")
	}
}

// TestCircuitBreaker_HalfOpen_SingleProbe verifies that only one concurrent caller
// is allowed through in HALF_OPEN state. All other concurrent callers must see
// the circuit as unavailable until the probe resolves.
// This prevents thundering-herd on shared-provider recovery.
func TestCircuitBreaker_HalfOpen_SingleProbe(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// Open the circuit
	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}

	// Advance time past recovery timeout
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// Simulate 10 concurrent callers hitting IsAvailable at the same time.
	// Exactly 1 should get true (the probe); the rest should get false.
	const concurrency = 10
	var allowed int32
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			if cb.IsAvailable("p1") {
				atomic.AddInt32(&allowed, 1)
			}
		}()
	}
	wg.Wait()

	if allowed != 1 {
		t.Errorf("concurrent IsAvailable in HALF_OPEN: %d callers allowed through, want exactly 1", allowed)
	}
}

// TestCircuitBreaker_HalfOpen_ProbeSuccessUnblocksNext verifies that after the
// probe succeeds (RecordSuccess), the next caller is allowed through for the
// second probe needed to close the circuit.
func TestCircuitBreaker_HalfOpen_ProbeSuccessUnblocksNext(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// First probe
	if !cb.IsAvailable("p1") {
		t.Fatal("first caller should be allowed as probe")
	}
	// While probe is in-flight, second caller must be blocked
	if cb.IsAvailable("p1") {
		t.Error("second concurrent caller should be blocked while probe is in-flight")
	}

	// Probe succeeds — probing flag clears
	cb.RecordSuccess("p1")

	// Now it should be CLOSED (successThreshold=1)
	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q after %d successes, want CLOSED", s, successThreshold)
	}
}

// TestCircuitBreaker_HalfOpen_ProbeFailureReopensAndUnblocks verifies that when
// the probe fails, the circuit reopens and subsequent callers see OPEN (not stuck
// in a probing=true deadlock).
func TestCircuitBreaker_HalfOpen_ProbeFailureReopensAndUnblocks(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// Probe allowed
	if !cb.IsAvailable("p1") {
		t.Fatal("probe should be allowed")
	}

	// Probe fails → circuit reopens, probing cleared
	cb.RecordFailure("p1")

	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q after probe failure, want OPEN", s)
	}

	// Subsequent callers must see OPEN (not stuck behind probing=true)
	if cb.IsAvailable("p1") {
		t.Error("circuit should be OPEN after probe failure, not available")
	}
}

// TestCircuitBreaker_RecordHardFailure_ImmediatelyOpens verifies that a single
// hard failure (auth error, org-access block) immediately opens the circuit
// without requiring failureThreshold consecutive failures.
// This is the key cross-user protection: one user's hard failure protects all
// subsequent users from being routed to a provider that cannot serve them.
func TestCircuitBreaker_RecordHardFailure_ImmediatelyOpens(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	// Single hard failure must open immediately (no threshold needed)
	cb.RecordHardFailure("p1", "auth_failed")

	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q after RecordHardFailure, want OPEN immediately", s)
	}
	if cb.IsAvailable("p1") {
		t.Error("provider should be unavailable immediately after hard failure")
	}
}

// TestCircuitBreaker_RecordHardFailure_InHalfOpen_Reopens verifies that a hard
// failure during HALF_OPEN recovery also immediately reopens the circuit.
func TestCircuitBreaker_RecordHardFailure_InHalfOpen_Reopens(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()
	cb.IsAvailable("p1") // transitions to HALF_OPEN

	cb.RecordHardFailure("p1", "auth_failed")

	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q after hard failure in HALF_OPEN, want OPEN", s)
	}
}

// TestCircuitBreaker_HardFailed_UsesLongerRecoveryTimeout verifies that a
// provider opened via RecordHardFailure does NOT recover after the short
// recoveryTimeout (2 min) but DOES recover after hardRecoveryTimeout (10 min).
func TestCircuitBreaker_HardFailed_UsesLongerRecoveryTimeout(t *testing.T) {
	cb := NewCircuitBreaker(nil)
	cb.RecordHardFailure("p1", "auth_failed")

	// Simulate 3 minutes elapsed — past short timeout, before hard timeout.
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// Must still be OPEN (hard failure lockout not yet expired).
	if cb.IsAvailable("p1") {
		t.Error("provider should still be OPEN 3 min after hard failure, want locked out until hardRecoveryTimeout")
	}
	if s := cb.GetState("p1"); s != StateOpen {
		t.Errorf("state = %q, want OPEN at 3 min mark", s)
	}
}

// TestCircuitBreaker_HardFailed_RecoveryAfterHardTimeout verifies that a
// hard-failed provider transitions to HALF_OPEN after hardRecoveryTimeout.
func TestCircuitBreaker_HardFailed_RecoveryAfterHardTimeout(t *testing.T) {
	cb := NewCircuitBreaker(nil)
	cb.RecordHardFailure("p1", "auth_failed")

	// Simulate 11 minutes elapsed — past hardRecoveryTimeout.
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-11 * time.Minute)
	cb.mu.Unlock()

	// Must be available now (HALF_OPEN probe allowed).
	if !cb.IsAvailable("p1") {
		t.Error("provider should be HALF_OPEN after hardRecoveryTimeout elapsed")
	}
	if s := cb.GetState("p1"); s != StateHalfOpen {
		t.Errorf("state = %q, want HALF_OPEN at 11 min mark", s)
	}
}

// TestCircuitBreaker_TransientFailed_StillUsesShortTimeout verifies that a
// provider opened via threshold RecordFailure still recovers after 2 min
// (not locked to the longer hard timeout).
func TestCircuitBreaker_TransientFailed_StillUsesShortTimeout(t *testing.T) {
	cb := NewCircuitBreaker(nil)

	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}

	// Simulate 3 minutes elapsed — past short timeout.
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	// Must be available (transient failure, short timeout applies).
	if !cb.IsAvailable("p1") {
		t.Error("transient-failed provider should be HALF_OPEN after recoveryTimeout (2 min)")
	}
	if s := cb.GetState("p1"); s != StateHalfOpen {
		t.Errorf("state = %q, want HALF_OPEN at 3 min mark for transient failure", s)
	}
}

// TestCircuitBreaker_HardFailed_ClearedOnSuccess verifies that after a
// successful probe, hardFailed is cleared so the next failure uses the
// short timeout again.
func TestCircuitBreaker_HardFailed_ClearedOnSuccess(t *testing.T) {
	cb := NewCircuitBreaker(nil)
	cb.RecordHardFailure("p1", "auth_failed")

	// Advance past hard timeout → HALF_OPEN.
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-11 * time.Minute)
	cb.mu.Unlock()
	cb.IsAvailable("p1") // → HALF_OPEN

	// One success → CLOSED, hardFailed cleared.
	cb.RecordSuccess("p1")

	if s := cb.GetState("p1"); s != StateClosed {
		t.Errorf("state = %q after recovery successes, want CLOSED", s)
	}

	// Now a transient failure run should use short timeout.
	for i := 0; i < failureThreshold; i++ {
		cb.RecordFailure("p1")
	}
	cb.mu.Lock()
	cb.providers["p1"].LastStateChange = time.Now().Add(-3 * time.Minute)
	cb.mu.Unlock()

	if !cb.IsAvailable("p1") {
		t.Error("after hard-fail cleared, transient failure should recover after short timeout")
	}
}
