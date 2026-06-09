package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
)

// S1192: provider name literals extracted to named constants.
const (
	claudeProviderKey = "claude-api"
	openaiProviderKey = "openai-api"
)

func TestHealthResponseFormat(t *testing.T) {
	// Isolate from ambient env so providers show "unconfigured".
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	// No monitor set → no key providers → expect 503 per new contract.
	setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	healthHandler(w, req)

	// New contract: 503 when no key providers are healthy.
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 (no key providers), got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %s", ct)
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if resp.Status != "degraded" {
		t.Errorf("status = %q, want %q", resp.Status, "degraded")
	}
	if resp.Version != "0.1.0" {
		t.Errorf("version = %q, want %q", resp.Version, "0.1.0")
	}
	if resp.Timestamp == "" {
		t.Error("timestamp is empty")
	}
	if _, err := time.Parse(time.RFC3339, resp.Timestamp); err != nil {
		t.Errorf("timestamp not RFC3339: %v", err)
	}

	// API providers always present as unconfigured baseline
	for _, p := range []string{claudeProviderKey, openaiProviderKey} {
		ps, ok := resp.Providers[p]
		if !ok {
			t.Errorf("missing provider %q", p)
			continue
		}
		if ps.Status != "unconfigured" {
			t.Errorf("provider %q status = %q, want %q", p, ps.Status, "unconfigured")
		}
	}

	if resp.Database.Status == "" {
		t.Error("database status is empty")
	}
}

func TestHealthUptimeCalculation(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	req1 := httptest.NewRequest(http.MethodGet, "/health", nil)
	w1 := httptest.NewRecorder()
	healthHandler(w1, req1)

	var resp1 HealthResponse
	json.Unmarshal(w1.Body.Bytes(), &resp1)

	time.Sleep(10 * time.Millisecond)

	req2 := httptest.NewRequest(http.MethodGet, "/health", nil)
	w2 := httptest.NewRecorder()
	healthHandler(w2, req2)

	var resp2 HealthResponse
	json.Unmarshal(w2.Body.Bytes(), &resp2)

	if resp2.UptimeSeconds <= resp1.UptimeSeconds {
		t.Errorf("uptime did not increase: %f -> %f", resp1.UptimeSeconds, resp2.UptimeSeconds)
	}
}

func TestHealthProviderStatusEnum(t *testing.T) {
	// Isolate from ambient env so enum check is deterministic.
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	var resp HealthResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for name, ps := range resp.Providers {
		if !ValidProviderStatuses[ps.Status] {
			t.Errorf("provider %q has invalid status %q", name, ps.Status)
		}
	}
}

func TestHealthBifrostStatus(t *testing.T) {
	// Without gateway set, Bifrost should show as not initialized
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	setGateway(nil)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	var resp HealthResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Bifrost.Initialized {
		t.Error("bifrost should not be initialized without gateway")
	}
}

// TestHealthProviderConfiguredFromEnv verifies that when ANTHROPIC_API_KEY is set,
// the claude-api provider shows "configured" status instead of "unconfigured".
func TestHealthProviderConfiguredFromEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-anthropic-key")
	t.Setenv("OPENAI_API_KEY", "")
	// Provide a healthy key provider so the gate passes.
	mon := buildMonitorWithStatuses(map[string]string{"codex": "healthy"})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	ps, ok := resp.Providers[claudeProviderKey]
	if !ok {
		t.Fatal("claude-api provider missing from response")
	}
	if ps.Status != "configured" {
		t.Errorf("claude-api status = %q, want %q", ps.Status, "configured")
	}
	if ps.AuthState != "ok" {
		t.Errorf("claude-api auth_state = %q, want %q", ps.AuthState, "ok")
	}
}

// TestHealthOpenAIProviderConfiguredFromEnv verifies that when OPENAI_API_KEY is set,
// the openai-api provider shows "configured" status.
func TestHealthOpenAIProviderConfiguredFromEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "test-openai-key")
	// Provide a healthy key provider so the gate passes.
	mon := buildMonitorWithStatuses(map[string]string{"copilot": "healthy"})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	ps, ok := resp.Providers[openaiProviderKey]
	if !ok {
		t.Fatal("openai-api provider missing from response")
	}
	if ps.Status != "configured" {
		t.Errorf("openai-api status = %q, want %q", ps.Status, "configured")
	}
	if ps.AuthState != "ok" {
		t.Errorf("openai-api auth_state = %q, want %q", ps.AuthState, "ok")
	}
}

// TestHealthBothProvidersConfigured verifies both providers can be configured simultaneously.
func TestHealthBothProvidersConfigured(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-anthropic-key")
	t.Setenv("OPENAI_API_KEY", "test-openai-key")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	var resp HealthResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Providers[claudeProviderKey].Status != "configured" {
		t.Error("claude-api should be configured")
	}
	if resp.Providers[openaiProviderKey].Status != "configured" {
		t.Error("openai-api should be configured")
	}
}

// TestHealthProviderUnconfiguredWhenEnvCleared verifies that unsetting the env var
// returns the provider to "unconfigured" status.
func TestHealthProviderUnconfiguredWhenEnvCleared(t *testing.T) {
	// Use t.Setenv (empty) so Go restores the original value after the test.
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	var resp HealthResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Providers[claudeProviderKey].Status != "unconfigured" {
		t.Errorf("claude-api status = %q, want unconfigured", resp.Providers[claudeProviderKey].Status)
	}
	if resp.Providers[openaiProviderKey].Status != "unconfigured" {
		t.Errorf("openai-api status = %q, want unconfigured", resp.Providers[openaiProviderKey].Status)
	}
}

// SECTION: Key provider gate tests

// mockKeyProvider is a minimal SubProvider for gate tests.
type mockKeyProvider struct {
	name     string
	statusFn func(ctx context.Context) providers.HealthStatus
}

func (m *mockKeyProvider) Name() string { return m.name }
func (m *mockKeyProvider) IsPaid() bool { return false }
func (m *mockKeyProvider) Health(ctx context.Context) providers.HealthStatus {
	return m.statusFn(ctx)
}
func (m *mockKeyProvider) Execute(context.Context, []byte) (*providers.ProxyResponse, error) {
	return nil, nil
}
func (m *mockKeyProvider) ExecuteStream(context.Context, []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}

// buildMonitorWithStatuses creates a Monitor pre-seeded with the given statuses.
func buildMonitorWithStatuses(statuses map[string]string) *health.Monitor {
	reg := providers.NewRegistry()
	for name, status := range statuses {
		s := status // capture
		reg.Register(&mockKeyProvider{
			name: name,
			statusFn: func(_ context.Context) providers.HealthStatus {
				return providers.HealthStatus{Status: s}
			},
		})
	}
	mon := health.NewMonitor(reg, time.Hour) // long interval — we drive manually
	mon.RunChecks()                          // seed statuses synchronously
	return mon
}

// TestHealthGate_503WhenNeitherKeyProviderHealthy verifies that /health returns 503
// when both codex and copilot are unhealthy/unconfigured.
func TestHealthGate_503WhenNeitherKeyProviderHealthy(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	mon := buildMonitorWithStatuses(map[string]string{
		"codex":   "unconfigured",
		"copilot": "unconfigured",
	})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", w.Code)
	}

	var resp HealthResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Status != "degraded" {
		t.Errorf("status = %q, want %q", resp.Status, "degraded")
	}
}

// TestHealthGate_200WhenCodexHealthy verifies that /health returns 200 when codex is healthy.
func TestHealthGate_200WhenCodexHealthy(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	mon := buildMonitorWithStatuses(map[string]string{
		"codex":   "healthy",
		"copilot": "unconfigured",
	})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp HealthResponse
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Status != "ok" {
		t.Errorf("status = %q, want %q", resp.Status, "ok")
	}
}

// TestHealthGate_200WhenCopilotHealthy verifies that /health returns 200 when copilot is healthy.
func TestHealthGate_200WhenCopilotHealthy(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	mon := buildMonitorWithStatuses(map[string]string{
		"codex":   "error",
		"copilot": "healthy",
	})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

// TestHealthGate_503WhenMonitorNil verifies that /health returns 503 when no monitor is set.
func TestHealthGate_503WhenMonitorNil(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when no monitor, got %d", w.Code)
	}
}

// TestHealthGate_200WhenBothKeyProvidersHealthy verifies 200 when both are healthy.
func TestHealthGate_200WhenBothKeyProvidersHealthy(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")

	mon := buildMonitorWithStatuses(map[string]string{
		"codex":   "healthy",
		"copilot": "healthy",
	})
	setHealthMonitor(mon)
	defer setHealthMonitor(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	healthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}
