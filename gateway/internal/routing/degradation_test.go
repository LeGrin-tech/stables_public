package routing

import (
	"testing"
	"time"
)

// Test: all providers disabled → empty candidates
func TestDegradation_AllDisabled(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
		{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
	}}

	disabled := NewDisabledSet()
	disabled.Disable("claude-max")
	disabled.Disable("openai-pro-1")

	status := NewCompositeStatus(&mockStatus{statuses: map[string]string{"claude-max": "healthy", "openai-pro-1": "healthy"}}, NewQuotaTracker(0), disabled)
	engine := NewEngine(cfg, status)

	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 0 {
		t.Errorf("expected 0 candidates when all disabled, got %d", len(candidates))
	}
}

// Test: all providers unhealthy → empty candidates
func TestDegradation_AllUnhealthy(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
		{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
	}}

	status := NewCompositeStatus(&mockStatus{statuses: map[string]string{"claude-max": "error", "openai-pro-1": "error"}}, NewQuotaTracker(0), NewDisabledSet())
	engine := NewEngine(cfg, status)

	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 0 {
		t.Errorf("expected 0 candidates when all unhealthy, got %d", len(candidates))
	}
}

// Test: subscription down → falls back to API provider (with PaidFallback)
func TestDegradation_SubscriptionDownFallsToAPI(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
		{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
	}}

	status := NewCompositeStatus(
		&mockStatus{statuses: map[string]string{"claude-max": "error", "anthropic": "healthy"}},
		NewQuotaTracker(0),
		NewDisabledSet(),
	)
	engine := NewEngine(cfg, status)

	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514", PaidFallback: true})
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate (API fallback), got %d", len(candidates))
	}
	if candidates[0].Name != "anthropic" {
		t.Errorf("expected anthropic as fallback, got %s", candidates[0].Name)
	}
}

// Test: no paid fallback when PaidFallback is false
func TestDegradation_NoPaidFallback(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
		{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
	}}

	status := NewCompositeStatus(
		&mockStatus{statuses: map[string]string{"claude-max": "error", "anthropic": "healthy"}},
		NewQuotaTracker(0),
		NewDisabledSet(),
	)
	engine := NewEngine(cfg, status)

	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514", PaidFallback: false})
	if len(candidates) != 0 {
		t.Errorf("expected 0 candidates when PaidFallback=false and sub is down, got %d", len(candidates))
	}
}

// Test: quota exhausted provider skipped
func TestDegradation_QuotaExhaustedSkipped(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
		{Name: "copilot", Type: TypeSubscription, ModelFamily: "claude"},
	}}

	qt := NewQuotaTracker(5 * time.Hour)
	qt.MarkExhausted("claude-max", "429 from upstream")

	status := NewCompositeStatus(
		&mockStatus{statuses: map[string]string{"claude-max": "healthy", "copilot": "healthy"}},
		qt,
		NewDisabledSet(),
	)
	engine := NewEngine(cfg, status)

	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate (copilot), got %d", len(candidates))
	}
	if candidates[0].Name != "copilot" {
		t.Errorf("expected copilot, got %s", candidates[0].Name)
	}
}

// Test: re-enabled provider becomes available again
func TestDegradation_ReenableProvider(t *testing.T) {
	cfg := Config{PriorityChain: []ProviderEntry{
		{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
	}}

	disabled := NewDisabledSet()
	disabled.Disable("claude-max")

	status := NewCompositeStatus(
		&mockStatus{statuses: map[string]string{"claude-max": "healthy"}},
		NewQuotaTracker(0),
		disabled,
	)
	engine := NewEngine(cfg, status)

	// Disabled → no candidates
	if len(engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})) != 0 {
		t.Error("expected 0 candidates while disabled")
	}

	// Re-enable → available
	disabled.Enable("claude-max")
	candidates := engine.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 1 {
		t.Errorf("expected 1 candidate after re-enable, got %d", len(candidates))
	}
}

type mockStatus struct {
	statuses map[string]string
}

func (m *mockStatus) ProviderStatus(name string) string {
	if s, ok := m.statuses[name]; ok {
		return s
	}
	return "unknown"
}
