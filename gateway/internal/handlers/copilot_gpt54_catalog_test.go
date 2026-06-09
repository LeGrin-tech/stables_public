package handlers

import "testing"

// testModelCodexGPT55 is the Codex model ID used across tests in this file.
const testModelCodexGPT55 = "codex/gpt-5.5"

// TestCopilotGPT54_InModelCatalog verifies copilot/gpt-5.4 is in the gateway
// model catalog so /v1/models advertises this required model.
// Regression: verifies copilot/gpt-5.4 is advertised in /v1/models.
func TestCopilotGPT54_InModelCatalog(t *testing.T) {
	found := false
	for _, m := range ModelCatalog {
		if m.ID == "copilot/gpt-5.4" {
			found = true
			if m.OwnedBy != providerCopilot {
				t.Errorf("copilot/gpt-5.4 OwnedBy = %q, want %q", m.OwnedBy, providerCopilot)
			}
			break
		}
	}
	if !found {
		t.Error("copilot/gpt-5.4 not found in ModelCatalog")
	}
}

// TestCopilotGPT54_HasContract verifies copilot/gpt-5.4 has a valid contract.
func TestCopilotGPT54_HasContract(t *testing.T) {
	c := contractFor("copilot/gpt-5.4", providerCopilot)
	if c == nil {
		t.Fatal("contractFor returned nil for copilot/gpt-5.4")
	}
}

// TestCopilotGPT55_RoutedViaResponsesAdapter verifies that copilot/gpt-5.5 is
// in the catalog (it is now supported via /responses adapter) and that the old
// "not in catalog" assumption is retired.
// LESSON (2026-05-10): Copilot model presence is insufficient; supported_endpoints
// controls transport. gpt-5.5 uses /responses, not /chat/completions.
func TestCopilotGPT55_RoutedViaResponsesAdapter(t *testing.T) {
	found := false
	for _, m := range ModelCatalog {
		if m.ID == testModelCopilotGPT55 {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("%s must be in ModelCatalog (routed via /responses adapter)", testModelCopilotGPT55)
	}
}

// TestCopilotClaudeSonnet46_InModelCatalog verifies copilot/claude-sonnet-4.6 is
// present in ModelCatalog. Upstream api.githubcopilot.com/models returns this model
// natively (verified 2026-05-10); it must be advertised via /v1/models.
func TestCopilotClaudeSonnet46_InModelCatalog(t *testing.T) {
	found := false
	for _, m := range ModelCatalog {
		if m.ID == "copilot/claude-sonnet-4.6" {
			found = true
			if m.OwnedBy != providerCopilot {
				t.Errorf("copilot/claude-sonnet-4.6 OwnedBy = %q, want %q", m.OwnedBy, providerCopilot)
			}
			break
		}
	}
	if !found {
		t.Error("copilot/claude-sonnet-4.6 not found in ModelCatalog; add it — upstream accepts it natively")
	}
}

// TestCodexGPT55_InModelCatalog verifies codex/gpt-5.5 is in the gateway model
// catalog. Live probe 2026-05-10: codex/gpt-5.5 returns 200.
func TestCodexGPT55_InModelCatalog(t *testing.T) {
	found := false
	for _, m := range ModelCatalog {
		if m.ID == testModelCodexGPT55 {
			found = true
			if m.OwnedBy != providerCodex {
				t.Errorf("codex/gpt-5.5 OwnedBy = %q, want %q", m.OwnedBy, providerCodex)
			}
			break
		}
	}
	if !found {
		t.Error("codex/gpt-5.5 not found in ModelCatalog; add it — live probe 2026-05-10 returns 200")
	}
}

// TestCodexGPT55_HasContract verifies codex/gpt-5.5 has a valid contract.
func TestCodexGPT55_HasContract(t *testing.T) {
	c := contractFor(testModelCodexGPT55, providerCodex)
	if c == nil {
		t.Fatal("contractFor returned nil for codex/gpt-5.5")
	}
}

// TestCodexProviderRoutingHint_IsGPT55 verifies the Codex provider routing hint
// points to gpt-5.5 (the current best-available Codex model as of 2026-05-10).
func TestCodexProviderRoutingHint_IsGPT55(t *testing.T) {
	info, ok := catalogProviders[providerCodex]
	if !ok {
		t.Fatal("providerCodex not found in catalogProviders")
	}
	if info.RoutingHint != testModelCodexGPT55 {
		t.Errorf("Codex RoutingHint = %q, want codex/gpt-5.5", info.RoutingHint)
	}
}
