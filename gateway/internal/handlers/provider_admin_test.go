package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// S1192: deduplicate repeated string literals
const (
	testProviderName      = "claude-max"
	testProviderNameOther = "openai-pro-1"
	testStatusUnchecked   = "unchecked"
)

// stubSubProvider implements providers.SubProvider for testing.
type stubSubProvider struct {
	name string
}

func (s *stubSubProvider) Name() string { return s.name }
func (s *stubSubProvider) IsPaid() bool { return false }
func (s *stubSubProvider) Health(ctx context.Context) providers.HealthStatus {
	return providers.HealthStatus{Status: "healthy"}
}
func (s *stubSubProvider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	return nil, nil
}
func (s *stubSubProvider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}

func setupProviderAdmin() (*ProviderAdminHandler, *routing.DisabledSet) {
	reg := providers.NewRegistry()
	reg.Register(&stubSubProvider{name: testProviderName})
	reg.Register(&stubSubProvider{name: "openai-pro-1"})

	mon := health.NewMonitor(reg, 1*time.Hour) // long interval, won't fire during test
	quota := routing.NewQuotaTracker(5 * time.Hour)
	disabled := routing.NewDisabledSet()

	h := NewProviderAdminHandler(reg, mon, quota, disabled)
	return h, disabled
}

func TestProviderAdmin_ListAll(t *testing.T) {
	h, _ := setupProviderAdmin()
	req := httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	w := httptest.NewRecorder()
	h.ListProviders(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var result []ProviderStatusResponse
	json.Unmarshal(w.Body.Bytes(), &result)
	if len(result) != 2 {
		t.Errorf("expected 2 providers, got %d", len(result))
	}
}

func TestProviderAdmin_EnableDisable(t *testing.T) {
	h, disabled := setupProviderAdmin()

	// Disable
	req := httptest.NewRequest(http.MethodPost, "/admin/providers/claude-max/disable", nil)
	req.SetPathValue("id", testProviderName)
	w := httptest.NewRecorder()
	h.DisableProvider(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("disable: expected 200, got %d", w.Code)
	}
	if !disabled.IsDisabled(testProviderName) {
		t.Error("expected claude-max to be disabled")
	}

	// Enable
	req2 := httptest.NewRequest(http.MethodPost, "/admin/providers/claude-max/enable", nil)
	req2.SetPathValue("id", testProviderName)
	w2 := httptest.NewRecorder()
	h.EnableProvider(w2, req2)

	if w2.Code != http.StatusOK {
		t.Fatalf("enable: expected 200, got %d", w2.Code)
	}
	if disabled.IsDisabled(testProviderName) {
		t.Error("expected claude-max to be enabled")
	}
}

func TestProviderAdmin_DisableNotFound(t *testing.T) {
	h, _ := setupProviderAdmin()

	req := httptest.NewRequest(http.MethodPost, "/admin/providers/nonexistent/disable", nil)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()
	h.DisableProvider(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestProviderAdmin_TokenStatus(t *testing.T) {
	h, _ := setupProviderAdmin()
	req := httptest.NewRequest(http.MethodGet, "/admin/tokens/status", nil)
	w := httptest.NewRecorder()
	h.TokenStatus(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var result map[string]providers.HealthStatus
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 providers, got %d", len(result))
	}
	// Monitor hasn't run, so statuses should be "unchecked"
	for name, s := range result {
		if s.Status != testStatusUnchecked {
			t.Errorf("%s: expected unchecked, got %s", name, s.Status)
		}
	}
}

func TestProviderAdmin_ResetQuota(t *testing.T) {
	h, _ := setupProviderAdmin()

	req := httptest.NewRequest(http.MethodPost, "/admin/providers/claude-max/reset-quota", nil)
	req.SetPathValue("id", testProviderName)
	w := httptest.NewRecorder()
	h.ResetQuota(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("reset-quota: expected 200, got %d", w.Code)
	}

	body, _ := io.ReadAll(w.Body)
	var result map[string]string
	json.Unmarshal(body, &result)
	if result["status"] != "quota_reset" {
		t.Errorf("expected quota_reset status, got %s", result["status"])
	}
}

func TestGetProvider_Success(t *testing.T) {
	h, _ := setupProviderAdmin()
	req := httptest.NewRequest(http.MethodGet, "/admin/providers/claude-max", nil)
	req.SetPathValue("id", testProviderName)
	w := httptest.NewRecorder()

	h.GetProvider(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var result ProviderStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Name != testProviderName {
		t.Errorf("name = %q, want claude-max", result.Name)
	}
}

func TestGetProvider_NotFound(t *testing.T) {
	h, _ := setupProviderAdmin()
	req := httptest.NewRequest(http.MethodGet, "/admin/providers/nonexistent", nil)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()

	h.GetProvider(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

// SECTION: 7d — stale status classification

// stubHealthMonitor is a minimal mock for testing stale token logic.
type stubHealthMonitor struct {
	statuses map[string]providers.HealthStatus
}

func (m *stubHealthMonitor) Status(name string) (providers.HealthStatus, bool) {
	s, ok := m.statuses[name]
	return s, ok
}

func (m *stubHealthMonitor) ProviderStatus(name string) string {
	s, ok := m.statuses[name]
	if !ok {
		return "unconfigured"
	}
	return s.Status
}

// staleMonitorAdapter wraps stubHealthMonitor so its Status method is visible to the handler's monitor interface.
type staleMonitorAdapter struct {
	*stubHealthMonitor
}

func TestTokenStatus_StaleClassification(t *testing.T) {
	// Verify the threshold constant is 5 minutes as documented.
	if tokenStaleThreshold != 5*time.Minute {
		t.Errorf("tokenStaleThreshold = %v, want 5m", tokenStaleThreshold)
	}
}

func TestTokenStatus_StaleOk(t *testing.T) {
	// Handler with a monitor that returns Status=ok but LastChecked > 5 minutes ago.
	reg := providers.NewRegistry()
	reg.Register(&stubSubProvider{name: "stale-provider"})

	quota := routing.NewQuotaTracker(5 * time.Hour)
	disabled := routing.NewDisabledSet()

	mon := &staleMonitorAdapter{
		stubHealthMonitor: &stubHealthMonitor{
			statuses: map[string]providers.HealthStatus{
				"stale-provider": {
					Status:      "ok",
					LastChecked: time.Now().Add(-(tokenStaleThreshold + 1*time.Minute)),
				},
			},
		},
	}

	h := NewProviderAdminHandler(reg, mon, quota, disabled)

	req := httptest.NewRequest(http.MethodGet, "/admin/tokens/status", nil)
	w := httptest.NewRecorder()
	h.TokenStatus(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var result map[string]providers.HealthStatus
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	s, ok := result["stale-provider"]
	if !ok {
		t.Fatal("stale-provider missing from result")
	}
	if s.Status != "stale" {
		t.Errorf("stale-provider: expected stale, got %s", s.Status)
	}
}

func TestTokenStatus_NonStaleOk(t *testing.T) {
	// Handler with Status=ok and recent LastChecked — should stay "ok", not become stale.
	reg := providers.NewRegistry()
	reg.Register(&stubSubProvider{name: "fresh-provider"})

	quota := routing.NewQuotaTracker(5 * time.Hour)
	disabled := routing.NewDisabledSet()

	mon := &staleMonitorAdapter{
		stubHealthMonitor: &stubHealthMonitor{
			statuses: map[string]providers.HealthStatus{
				"fresh-provider": {
					Status:      "ok",
					LastChecked: time.Now(), // recent — won't be stale
				},
			},
		},
	}

	h := NewProviderAdminHandler(reg, mon, quota, disabled)

	req := httptest.NewRequest(http.MethodGet, "/admin/tokens/status", nil)
	w := httptest.NewRecorder()
	h.TokenStatus(w, req)

	var result map[string]providers.HealthStatus
	json.Unmarshal(w.Body.Bytes(), &result)
	s := result["fresh-provider"]
	if s.Status != "ok" {
		t.Errorf("fresh-provider: expected ok, got %s", s.Status)
	}
}

func TestTokenStatus_TerminalFailureNotPromoted(t *testing.T) {
	// A terminal failure status (e.g., auth_expired) should NOT be promoted to stale
	// even if LastChecked is old — only "ok" is promoted.
	reg := providers.NewRegistry()
	reg.Register(&stubSubProvider{name: "failed-provider"})

	quota := routing.NewQuotaTracker(5 * time.Hour)
	disabled := routing.NewDisabledSet()

	mon := &staleMonitorAdapter{
		stubHealthMonitor: &stubHealthMonitor{
			statuses: map[string]providers.HealthStatus{
				"failed-provider": {
					Status:      "auth_expired",
					LastChecked: time.Now().Add(-(tokenStaleThreshold + 1*time.Minute)),
				},
			},
		},
	}

	h := NewProviderAdminHandler(reg, mon, quota, disabled)

	req := httptest.NewRequest(http.MethodGet, "/admin/tokens/status", nil)
	w := httptest.NewRecorder()
	h.TokenStatus(w, req)

	var result map[string]providers.HealthStatus
	json.Unmarshal(w.Body.Bytes(), &result)
	s := result["failed-provider"]
	if s.Status == "stale" {
		t.Errorf("failed-provider: should NOT be promoted to stale, got stale")
	}
}

// SECTION: 7e — not-found branches for EnableProvider and ResetQuota

func TestEnableProvider_NotFound(t *testing.T) {
	h, _ := setupProviderAdmin()

	req := httptest.NewRequest(http.MethodPost, "/admin/providers/nonexistent/enable", nil)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()
	h.EnableProvider(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
	var body map[string]string
	json.Unmarshal(w.Body.Bytes(), &body)
	if body["error"] != "provider not found" {
		t.Errorf("expected 'provider not found', got %q", body["error"])
	}
}

func TestResetQuota_NotFound(t *testing.T) {
	h, _ := setupProviderAdmin()

	req := httptest.NewRequest(http.MethodPost, "/admin/providers/nonexistent/reset-quota", nil)
	req.SetPathValue("id", "nonexistent")
	w := httptest.NewRecorder()
	h.ResetQuota(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
	var body map[string]string
	json.Unmarshal(w.Body.Bytes(), &body)
	if body["error"] != "provider not found" {
		t.Errorf("expected 'provider not found', got %q", body["error"])
	}
}
