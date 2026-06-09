package handlers

import "testing"

// testModelCopilotGPT55 is the model ID used across tests in this file.
const testModelCopilotGPT55 = "copilot/gpt-5.5"

// LESSON (2026-05-10): Copilot model presence in GET /models is insufficient.
// `supported_endpoints` controls transport. gpt-5.5 is only accessible via
// /responses, NOT /chat/completions. Always check supported_endpoints before
// routing a new Copilot model to /chat/completions.

// TestCopilotGPT55_InModelCatalog verifies copilot/gpt-5.5 is in the gateway
// model catalog. Live verification 2026-05-10: gpt-5.5 is enabled in Copilot
// CAPI GET /models with supported_endpoints=["/responses"]. Routed via /responses
// adapter, NOT /chat/completions.
func TestCopilotGPT55_InModelCatalog(t *testing.T) {
	found := false
	for _, m := range ModelCatalog {
		if m.ID == testModelCopilotGPT55 {
			found = true
			if m.OwnedBy != providerCopilot {
				t.Errorf("%s OwnedBy = %q, want %q", testModelCopilotGPT55, m.OwnedBy, providerCopilot)
			}
			break
		}
	}
	if !found {
		t.Errorf("%s not found in ModelCatalog; add it — upstream supports it via /responses endpoint", testModelCopilotGPT55)
	}
}

// TestCopilotGPT55_HasContract verifies copilot/gpt-5.5 has a valid contract.
func TestCopilotGPT55_HasContract(t *testing.T) {
	c := contractFor(testModelCopilotGPT55, providerCopilot)
	if c == nil {
		t.Fatalf("contractFor returned nil for %s", testModelCopilotGPT55)
	}
}
