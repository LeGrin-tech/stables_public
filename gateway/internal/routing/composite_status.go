package routing

// CompositeStatus combines health monitoring, quota tracking, circuit breaker, and manual disable into a single StatusChecker.
type CompositeStatus struct {
	health   StatusChecker
	quota    *QuotaTracker
	breaker  *CircuitBreaker
	disabled *DisabledSet
}

// NewCompositeStatus creates a status checker that merges health, quota, circuit breaker, and disabled state.
func NewCompositeStatus(health StatusChecker, quota *QuotaTracker, disabled ...*DisabledSet) *CompositeStatus {
	c := &CompositeStatus{health: health, quota: quota}
	if len(disabled) > 0 {
		c.disabled = disabled[0]
	}
	return c
}

// SetCircuitBreaker attaches a circuit breaker for failure-based availability.
func (c *CompositeStatus) SetCircuitBreaker(cb *CircuitBreaker) {
	c.breaker = cb
}

// ProviderStatus returns the effective status, checking disabled > circuit breaker > health > quota.
func (c *CompositeStatus) ProviderStatus(name string) string {
	// Manual disable takes highest priority
	if c.disabled != nil && c.disabled.IsDisabled(name) {
		return "disabled"
	}

	// Circuit breaker: OPEN providers are unavailable
	if c.breaker != nil && !c.breaker.IsAvailable(name) {
		return "circuit_open"
	}

	// Guard: if no health monitor is configured, treat provider as healthy.
	if c.health == nil {
		if c.quota != nil && !c.quota.HasQuota(name) {
			return "quota_exhausted"
		}
		return "ok"
	}

	healthStatus := c.health.ProviderStatus(name)

	// If health says unavailable, that takes priority
	if unavailableStatuses[healthStatus] {
		return healthStatus
	}

	// If healthy but quota exhausted, report exhausted
	if c.quota != nil && !c.quota.HasQuota(name) {
		return "quota_exhausted"
	}

	return healthStatus
}
