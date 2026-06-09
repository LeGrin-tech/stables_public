package routing

import (
	"sync"
	"time"

	"github.com/stables-dev/stables/gateway/internal/notify"
)

// Circuit breaker states (v1 parity: circuit-breaker.js).
const (
	StateClosed   = "CLOSED"
	StateOpen     = "OPEN"
	StateHalfOpen = "HALF_OPEN"
)

const (
	failureThreshold    = 5               // consecutive failures → OPEN
	recoveryTimeout     = 1 * time.Minute // OPEN → HALF_OPEN probe window (transient failures)
	hardRecoveryTimeout = 5 * time.Minute // OPEN → HALF_OPEN probe window (hard/auth failures)
	successThreshold    = 1               // successes in HALF_OPEN → CLOSED
)

type providerBreaker struct {
	State           string
	Failures        int
	Successes       int
	LastFailure     time.Time
	LastStateChange time.Time
	// hardFailed is true when the circuit was opened via RecordHardFailure
	// (auth error, org-access block). These failures are persistent and require
	// a longer recovery window (hardRecoveryTimeout) before a probe is allowed.
	hardFailed bool
	// probing is true while exactly one request is in-flight as a recovery probe.
	// All other concurrent callers see the circuit as OPEN until the probe resolves.
	// This prevents thundering-herd on shared-provider recovery: without this guard,
	// every concurrent request would be allowed through the moment the recovery
	// timeout elapses, overwhelming a provider that is still fragile.
	probing bool
}

// CircuitBreaker tracks per-provider failure state with 3-state transitions.
type CircuitBreaker struct {
	mu        sync.Mutex
	providers map[string]*providerBreaker
	notifier  notify.Notifier
}

// NewCircuitBreaker creates a new circuit breaker with an optional notifier.
// Pass notify.NoopNotifier{} when no alerting is needed.
func NewCircuitBreaker(n notify.Notifier) *CircuitBreaker {
	if n == nil {
		n = notify.NoopNotifier{}
	}
	return &CircuitBreaker{
		providers: make(map[string]*providerBreaker),
		notifier:  n,
	}
}

// getOrCreate returns an existing provider breaker or creates a new closed one.
func (cb *CircuitBreaker) getOrCreate(name string) *providerBreaker {
	p, ok := cb.providers[name]
	if ok {
		return p
	}
	p = &providerBreaker{
		State:           StateClosed,
		LastStateChange: time.Now(),
	}
	cb.providers[name] = p
	return p
}

// reopenFromHalfOpen moves the breaker from HALF_OPEN back to OPEN after a failure.
// Clears the probing flag so the next recovery cycle starts fresh.
func (p *providerBreaker) reopenFromHalfOpen() {
	p.State = StateOpen
	p.LastStateChange = time.Now()
	p.probing = false
}

// enterHalfOpen transitions the breaker from OPEN to HALF_OPEN after recovery timeout.
// The successes counter is reset so recovery can be measured from a clean slate.
func (p *providerBreaker) enterHalfOpen() {
	p.State = StateHalfOpen
	p.LastStateChange = time.Now()
	p.Successes = 0
	p.probing = false
}

// transitionToClosed moves the breaker to CLOSED, resetting all counters.
func (p *providerBreaker) transitionToClosed() {
	p.State = StateClosed
	p.LastStateChange = time.Now()
	p.Failures = 0
	p.Successes = 0
	p.probing = false
	p.hardFailed = false // clear so next failure uses short timeout
}

// IsAvailable returns true if the provider can accept requests.
//
// OPEN → HALF_OPEN transitions happen automatically when the recovery timeout elapses.
// In HALF_OPEN, only one concurrent request is allowed through as a recovery probe
// (probing=true). All other concurrent callers receive false until the probe resolves
// via RecordSuccess or RecordFailure. This prevents thundering-herd on shared-provider
// recovery under concurrent traffic.
//
// Unknown states are treated as closed (fail-open) for resilience.
func (cb *CircuitBreaker) IsAvailable(name string) bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	p := cb.getOrCreate(name)

	switch p.State {
	case StateClosed:
		return true
	case StateOpen:
		timeout := recoveryTimeout
		if p.hardFailed {
			timeout = hardRecoveryTimeout
		}
		if time.Since(p.LastStateChange) >= timeout {
			p.enterHalfOpen()
			// First caller after timeout becomes the probe.
			p.probing = true
			return true
		}
		return false
	case StateHalfOpen:
		// Allow through only if no probe is currently in-flight.
		if p.probing {
			return false
		}
		p.probing = true
		return true
	default:
		// Fail-open for any unrecognized state.
		return true
	}
}

// RecordSuccess records a successful request.
// In HALF_OPEN, enough consecutive successes close the circuit.
// In CLOSED, any success resets the failure counter.
func (cb *CircuitBreaker) RecordSuccess(name string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	p := cb.getOrCreate(name)

	switch p.State {
	case StateHalfOpen:
		p.probing = false
		p.Successes++
		if p.Successes >= successThreshold {
			p.transitionToClosed()
		}
	case StateClosed:
		p.Failures = 0
	default:
		// No-op for OPEN or unrecognized states.
	}
}

// RecordFailure records a failed request.
// In HALF_OPEN, any failure immediately reopens the circuit.
// In CLOSED, enough consecutive failures open the circuit.
func (cb *CircuitBreaker) RecordFailure(name string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	p := cb.getOrCreate(name)
	p.LastFailure = time.Now()

	switch p.State {
	case StateHalfOpen:
		p.reopenFromHalfOpen()
	case StateClosed:
		p.Failures++
		if p.Failures >= failureThreshold {
			p.State = StateOpen
			p.LastStateChange = time.Now()
		}
	default:
		// No-op for OPEN or unrecognized states.
	}
}

// RecordHardFailure immediately opens the circuit for a provider, bypassing the
// failure threshold counter. Use this for errors that indicate a persistent
// provider-level failure that will not self-heal: auth failures (401/403) and
// org-access blocks (e.g. Meridian "organization does not have access to Claude").
//
// Unlike RecordFailure, a single hard failure is sufficient to protect all
// subsequent users from being routed to a provider that cannot serve them.
//
// reason is a short human-readable description used in operator notifications
// (e.g. "auth_failed_401", "org_access_block").
func (cb *CircuitBreaker) RecordHardFailure(name, reason string) {
	cb.mu.Lock()

	p := cb.getOrCreate(name)
	p.LastFailure = time.Now()

	var notify bool
	switch p.State {
	case StateClosed, StateHalfOpen:
		p.State = StateOpen
		p.LastStateChange = time.Now()
		p.probing = false
		p.hardFailed = true
		notify = true // new OPEN transition — alert operator
	default:
		// Already OPEN — mark as hard-failed so the longer timeout applies.
		// Do not re-alert: operator was already notified on the first transition.
		p.hardFailed = true
	}

	timeout := hardRecoveryTimeout
	notifier := cb.notifier
	cb.mu.Unlock()

	if notify {
		notifier.HardFailure(name, reason, int(timeout.Seconds()))
	}
}

// GetState returns the current state for a provider.
func (cb *CircuitBreaker) GetState(name string) string {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.getOrCreate(name).State
}
