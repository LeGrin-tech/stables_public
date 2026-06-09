package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestGPT55_InModelCatalog tests that openai/gpt-5.5 exists in the model catalog.
// RED: This test FAILS before models.go is updated with gpt-5.5 entry.
func TestGPT55_InModelCatalog_LegacyFormat(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp struct {
		Data []ModelEntry `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	found := false
	for _, m := range resp.Data {
		if m.ID == "openai/gpt-5.5" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("openai/gpt-5.5 not found in model catalog (RED: catalog entry missing)")
	}
}

// TestGPT55_InModelCatalog_CatalogFormat tests that openai/gpt-5.5 exists in the structured catalog.
// RED: This test FAILS before models.go is updated with gpt-5.5 entry.
func TestGPT55_InModelCatalog_CatalogFormat(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	model, ok := resp.Data.Models["openai/gpt-5.5"]
	if !ok {
		t.Errorf("openai/gpt-5.5 not found in catalog models (RED: catalog entry missing)")
		return
	}

	// Verify it belongs to openai provider
	if model.Provider != providerOpenAI {
		t.Errorf("openai/gpt-5.5 provider = %q, want %q", model.Provider, providerOpenAI)
	}

	// Verify capabilities include chat
	hasChat := false
	for _, cap := range model.Capabilities {
		if cap == "chat" {
			hasChat = true
			break
		}
	}
	if !hasChat {
		t.Errorf("openai/gpt-5.5 capabilities = %v, want to include 'chat'", model.Capabilities)
	}
}

// TestGPT55_HasContract tests that gpt-5.5 has a valid OpenAI contract.
// RED: This test FAILS before contractFor is updated with gpt-5.5.
func TestGPT55_HasContract(t *testing.T) {
	c := contractFor("openai/gpt-5.5", providerOpenAI)
	if c == nil {
		t.Fatal("contractFor returned nil for openai/gpt-5.5 (RED: contract missing)")
	}
	if c.Protocol != protocolOpenAI {
		t.Errorf("openai/gpt-5.5 protocol = %q, want %q", c.Protocol, protocolOpenAI)
	}
	if c.Endpoint != endpointChatCompletions {
		t.Errorf("openai/gpt-5.5 endpoint = %q, want %q", c.Endpoint, endpointChatCompletions)
	}
}

// TestGPT55_OwnedByOpenAI tests that gpt-5.5 is marked as owned by openai provider.
// RED: This test FAILS before ModelCatalog is updated.
func TestGPT55_OwnedByOpenAI(t *testing.T) {
	for _, m := range ModelCatalog {
		if m.ID == "openai/gpt-5.5" {
			if m.OwnedBy != providerOpenAI {
				t.Errorf("openai/gpt-5.5 owned_by = %q, want %q", m.OwnedBy, providerOpenAI)
			}
			return
		}
	}
	t.Errorf("openai/gpt-5.5 not in ModelCatalog (RED: entry missing)")
}

// TestGPT55_Capabilities tests that gpt-5.5 capabilities include chat (and likely tools, vision, thinking for OpenAI).
// RED: This test FAILS before ModelCatalog is updated.
func TestGPT55_Capabilities(t *testing.T) {
	caps := capabilitiesFor("openai/gpt-5.5")
	has := map[string]bool{}
	for _, c := range caps {
		has[c] = true
	}
	if !has["chat"] {
		t.Errorf("openai/gpt-5.5 should have chat capability (RED: capabilities missing)")
	}
}

// TestGPT55_NotDuplicate tests that adding gpt-5.5 doesn't create duplicates.
// RED: This test ensures no duplicate entries exist.
func TestGPT55_NotDuplicate(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range ModelCatalog {
		if seen[m.ID] {
			t.Errorf("duplicate model ID in catalog: %q", m.ID)
		}
		seen[m.ID] = true
	}
}

// TestGPT55_RequestType tests that gpt-5.5 uses OpenAI request type.
// RED: This test FAILS before BuildCatalog is updated.
func TestGPT55_RequestType(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	model, ok := resp.Data.Models["openai/gpt-5.5"]
	if !ok {
		t.Fatal("openai/gpt-5.5 not in catalog (RED: entry missing)")
	}

	if model.RequestType != requestTypeOpenAI {
		t.Errorf("openai/gpt-5.5 request_type = %q, want %q (RED: request type missing)", model.RequestType, requestTypeOpenAI)
	}
	if model.ResponseType != responseTypeOpenAI {
		t.Errorf("openai/gpt-5.5 response_type = %q, want %q (RED: response type missing)", model.ResponseType, responseTypeOpenAI)
	}
}
