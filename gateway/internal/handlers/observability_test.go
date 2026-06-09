package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestObservabilityHandler_ProviderMatrix(t *testing.T) {
	h := NewObservabilityHandler(nil)
	req := httptest.NewRequest("GET", "/admin/observability/providers", nil)
	w := httptest.NewRecorder()

	h.ProviderMatrix(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var resp map[string][]providerMeta
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	providers := resp["providers"]
	if len(providers) != 10 {
		t.Errorf("got %d providers, want 10", len(providers))
	}

	// Verify a known provider
	found := false
	for _, p := range providers {
		if p.Name == "openai" {
			found = true
			if !p.ToolCalls {
				t.Error("openai should support tool_calls")
			}
			if p.BillingMode != "openai_api" {
				t.Errorf("openai billing_mode = %q, want openai_api", p.BillingMode)
			}
			if p.CostTruthSource != "local_estimate" {
				t.Errorf("openai cost_truth_source = %q, want local_estimate", p.CostTruthSource)
			}
		}
	}
	if !found {
		t.Error("openai not found in provider matrix")
	}
}

func TestObservabilityHandler_ProviderUsage_MissingID(t *testing.T) {
	h := NewObservabilityHandler(nil)
	req := httptest.NewRequest("GET", "/admin/providers//usage", nil)
	w := httptest.NewRecorder()

	h.ProviderUsage(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestProviderTransport_MeridianExplicit(t *testing.T) {
	// C-011: Meridian dependency must be explicit and visible
	if providerTransport["claude-max"] != "meridian-sidecar" {
		t.Errorf("claude-max transport = %q, want meridian-sidecar", providerTransport["claude-max"])
	}
	if providerTransport["meridian"] != "meridian-sidecar" {
		t.Errorf("meridian transport = %q, want meridian-sidecar", providerTransport["meridian"])
	}
	// API providers must use bifrost-api
	for _, p := range []string{"openai", "gemini", "openrouter", "anthropic"} {
		if providerTransport[p] != "bifrost-api" {
			t.Errorf("%s transport = %q, want bifrost-api", p, providerTransport[p])
		}
	}
	// All known providers must have a transport
	for _, p := range knownProviders {
		if providerTransport[p] == "" {
			t.Errorf("provider %q missing from providerTransport map", p)
		}
	}
}

func TestProviderMatrix_IncludesTransport(t *testing.T) {
	h := NewObservabilityHandler(nil)
	req := httptest.NewRequest("GET", "/admin/observability/providers", nil)
	w := httptest.NewRecorder()
	h.ProviderMatrix(w, req)

	var resp map[string][]providerMeta
	json.Unmarshal(w.Body.Bytes(), &resp)

	for _, p := range resp["providers"] {
		if p.Name == "claude-max" && p.Transport != "meridian-sidecar" {
			t.Errorf("claude-max transport in matrix = %q, want meridian-sidecar", p.Transport)
		}
	}
}

// SECTION: Bedrock per-model observability truth tests

// TestProviderMatrix_BedrockHasModelCapabilities verifies that the provider matrix
// exposes per-model capability breakdown for Bedrock, not just the conservative default.
func TestProviderMatrix_BedrockHasModelCapabilities(t *testing.T) {
	h := NewObservabilityHandler(nil)
	req := httptest.NewRequest("GET", "/admin/observability/providers", nil)
	w := httptest.NewRecorder()
	h.ProviderMatrix(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var resp map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	var providers []bedrockAwareProviderMeta
	if err := json.Unmarshal(resp["providers"], &providers); err != nil {
		t.Fatalf("cannot unmarshal providers: %v", err)
	}

	var bedrock *bedrockAwareProviderMeta
	for i := range providers {
		if providers[i].Name == "bedrock" {
			bedrock = &providers[i]
			break
		}
	}
	if bedrock == nil {
		t.Fatal("bedrock not found in provider matrix")
	}

	// The matrix must expose per-model capabilities for Bedrock.
	if len(bedrock.ModelCapabilities) == 0 {
		t.Error("bedrock entry must include model_capabilities map (got empty)")
	}

	// Claude models must show ToolCalls=true (not the conservative provider default).
	for _, alias := range []string{"claude-opus-4.7", "claude-sonnet-4.6", "claude-haiku-4.5"} {
		mc, ok := bedrock.ModelCapabilities[alias]
		if !ok {
			t.Errorf("model_capabilities missing alias %q", alias)
			continue
		}
		if !mc.ToolCalls {
			t.Errorf("model_capabilities[%q].tool_calls = false, want true (Claude on Bedrock supports tool calls)", alias)
		}
		if !mc.Vision {
			t.Errorf("model_capabilities[%q].vision = false, want true", alias)
		}
	}

	// Haiku must NOT have Thinking=true.
	if mc, ok := bedrock.ModelCapabilities["claude-haiku-4.5"]; ok {
		if mc.Thinking {
			t.Error("claude-haiku-4.5 thinking must be false (Bedrock rejects budget_tokens for Haiku)")
		}
	}

	// Nova Micro, Lite, and 2 Lite must show ToolCalls=false.
	// Nova Pro supports tool calls (P10.78) — excluded from this check.
	for _, alias := range []string{"nova-micro", "nova-lite", "nova-2-lite"} {
		mc, ok := bedrock.ModelCapabilities[alias]
		if !ok {
			t.Errorf("model_capabilities missing alias %q", alias)
			continue
		}
		if mc.ToolCalls {
			t.Errorf("model_capabilities[%q].tool_calls = true, want false (Nova Micro/Lite tool calls blocked)", alias)
		}
	}
	// Nova Pro must show ToolCalls=true.
	if mc, ok := bedrock.ModelCapabilities["nova-pro"]; !ok {
		t.Error("model_capabilities missing alias \"nova-pro\"")
	} else if !mc.ToolCalls {
		t.Error("model_capabilities[\"nova-pro\"].tool_calls = false, want true (Nova Pro supports tools via Converse API)")
	}
}

// TestBedrockModelsEndpoint verifies the dedicated Bedrock model breakdown endpoint.
func TestBedrockModelsEndpoint(t *testing.T) {
	h := NewObservabilityHandler(nil)
	req := httptest.NewRequest("GET", "/admin/observability/providers/bedrock/models", nil)
	w := httptest.NewRecorder()
	h.BedrockModels(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var resp bedrockModelsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if len(resp.Models) == 0 {
		t.Fatal("models list must not be empty")
	}

	// All 7 known aliases must be present.
	aliases := map[string]bool{}
	for _, m := range resp.Models {
		aliases[m.Alias] = true
	}
	for _, want := range []string{
		"claude-opus-4.7", "claude-sonnet-4.6", "claude-haiku-4.5",
		"nova-micro", "nova-lite", "nova-pro", "nova-2-lite",
	} {
		if !aliases[want] {
			t.Errorf("alias %q missing from bedrock models endpoint", want)
		}
	}
}

// bedrockAwareProviderMeta extends providerMeta with per-model capabilities for Bedrock.
type bedrockAwareProviderMeta struct {
	providerMeta
	ModelCapabilities map[string]modelCapabilityEntry `json:"model_capabilities,omitempty"`
}

// modelCapabilityEntry is the per-model capability row in the Bedrock breakdown.
type modelCapabilityEntry struct {
	ToolCalls bool `json:"tool_calls"`
	Streaming bool `json:"streaming"`
	Vision    bool `json:"vision"`
	Thinking  bool `json:"thinking"`
}

// bedrockModelsResponse is the response shape for /admin/observability/providers/bedrock/models.
type bedrockModelsResponse struct {
	Provider string            `json:"provider"`
	Models   []bedrockModelRow `json:"models"`
}

// bedrockModelRow is one row in the Bedrock model breakdown.
type bedrockModelRow struct {
	Alias     string `json:"alias"`
	ToolCalls bool   `json:"tool_calls"`
	Streaming bool   `json:"streaming"`
	Vision    bool   `json:"vision"`
	Thinking  bool   `json:"thinking"`
}

func TestKnownProviders_AllCovered(t *testing.T) {
	expected := map[string]bool{
		"anthropic": true, "meridian": true, "claude-max": true,
		"codex": true, "copilot": true, "opencode": true,
		"openai": true, "gemini": true, "openrouter": true, "bedrock": true,
	}
	for _, p := range knownProviders {
		if !expected[p] {
			t.Errorf("unexpected provider in knownProviders: %q", p)
		}
		delete(expected, p)
	}
	for p := range expected {
		t.Errorf("missing provider from knownProviders: %q", p)
	}
}
