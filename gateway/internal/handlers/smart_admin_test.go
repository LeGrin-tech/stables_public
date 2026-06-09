package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestSmartAdminHandler_Config(t *testing.T) {
	config := models.DefaultSmartConfig()
	h := NewSmartAdminHandler(nil, config)

	req := httptest.NewRequest("GET", "/admin/smart/config", nil)
	w := httptest.NewRecorder()

	h.Config(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var resp models.SmartConfig
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if !resp.Enabled {
		t.Error("config should be enabled")
	}
	if resp.DefaultStrategy != "cheap-first" {
		t.Errorf("default_strategy = %q, want cheap-first", resp.DefaultStrategy)
	}
	// Registry must list every known strategy (GA + planned) so the
	// dashboard surfaces them as experiment toggles. GA strategies are
	// Enabled=true by default; planned strategies are Enabled=false until
	// their dispatch path is wired.
	expectedStatuses := map[string]string{
		"cheap-first":          "ga",
		"advisory":             "ga",
		"subscription-first":   "planned",
		"complexity-cascade":   "planned",
		"language-normalise":   "planned",
		"parallel-judge":       "beta",
		"smart_tiny":           "beta",
		"tool-first":           "planned",
		"cost-capped":          "planned",
		"context-size":         "planned",
		"speculative-prefetch": "planned",
	}
	if len(resp.Strategies) != len(expectedStatuses) {
		t.Errorf("got %d strategies, want %d", len(resp.Strategies), len(expectedStatuses))
	}

	seen := map[string]bool{}
	for _, s := range resp.Strategies {
		wantStatus, known := expectedStatuses[s.Name]
		if !known {
			t.Errorf("unexpected strategy in default registry: %q", s.Name)
			continue
		}
		seen[s.Name] = true
		if s.Status != wantStatus {
			t.Errorf("%s: status = %q, want %q", s.Name, s.Status, wantStatus)
		}
		if (wantStatus == "ga" || wantStatus == "beta") && !s.Enabled {
			t.Errorf("%s: %s strategy should be Enabled", s.Name, wantStatus)
		}
		if wantStatus == "planned" && s.Enabled {
			t.Errorf("%s: planned strategy should start disabled", s.Name)
		}
		if s.PaidFallback && s.Name != "subscription-first" {
			t.Errorf("%s: paid_fallback should be false by default", s.Name)
		}
	}
	for name := range expectedStatuses {
		if !seen[name] {
			t.Errorf("missing strategy in default registry: %q", name)
		}
	}
}

func TestSmartAdminHandler_UpdateStrategy(t *testing.T) {
	config := models.DefaultSmartConfig()
	h := NewSmartAdminHandler(nil, config)

	// Disable advisory
	body := `{"enabled": false}`
	req := httptest.NewRequest("PUT", "/admin/smart/strategies/advisory", strings.NewReader(body))
	req.SetPathValue("name", "advisory")
	w := httptest.NewRecorder()
	h.UpdateStrategy(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	// Verify advisory is now disabled
	cfg := h.GetConfig()
	for _, s := range cfg.Strategies {
		if s.Name == "advisory" && s.Enabled {
			t.Error("advisory should be disabled after update")
		}
	}
}

func TestSmartAdminHandler_UpdateStrategy_NotFound(t *testing.T) {
	config := models.DefaultSmartConfig()
	h := NewSmartAdminHandler(nil, config)

	body := `{"enabled": true}`
	req := httptest.NewRequest("PUT", "/admin/smart/strategies/nonexistent", strings.NewReader(body))
	req.SetPathValue("name", "nonexistent")
	w := httptest.NewRecorder()
	h.UpdateStrategy(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestSmartAdminHandler_UpdateStrategy_BadBody(t *testing.T) {
	config := models.DefaultSmartConfig()
	h := NewSmartAdminHandler(nil, config)

	req := httptest.NewRequest("PUT", "/admin/smart/strategies/advisory", strings.NewReader("{}"))
	req.SetPathValue("name", "advisory")
	w := httptest.NewRecorder()
	h.UpdateStrategy(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (no fields)", w.Code)
	}
}

func TestDefaultSmartConfig_Invariants(t *testing.T) {
	c := models.DefaultSmartConfig()
	if c.DefaultStrategy != "cheap-first" {
		t.Errorf("DefaultStrategy = %q, want cheap-first", c.DefaultStrategy)
	}
	found := false
	for _, s := range c.Strategies {
		if s.Name == c.DefaultStrategy {
			found = true
			if !s.Enabled {
				t.Error("default strategy must be enabled")
			}
		}
	}
	if !found {
		t.Error("default strategy not found in strategies list")
	}
}

func TestSmartAdminHandler_Test(t *testing.T) {
	h := NewSmartAdminHandler(nil, models.DefaultSmartConfig())
	req := httptest.NewRequest("POST", "/admin/smart/test", strings.NewReader(`{"message":"Please analyze this architecture step by step"}`))
	w := httptest.NewRecorder()

	h.Test(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp SmartTestResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp.Advisory.Complexity == "" {
		t.Fatal("advisory complexity should be populated")
	}
	if resp.TinyModel == nil || !strings.Contains(resp.TinyModel.Reason, "Simulated from advisory") {
		t.Fatalf("tiny_model = %+v, want simulated result", resp.TinyModel)
	}
	if resp.Judge == nil || resp.Judge.WinnerIndex != 0 {
		t.Fatalf("judge = %+v, want simulated primary winner", resp.Judge)
	}
}

func TestSmartAdminHandler_TestBadBody(t *testing.T) {
	h := NewSmartAdminHandler(nil, models.DefaultSmartConfig())
	req := httptest.NewRequest("POST", "/admin/smart/test", strings.NewReader(`not-json`))
	w := httptest.NewRecorder()

	h.Test(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}
