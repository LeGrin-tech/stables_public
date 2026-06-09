package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestListModels_ReturnsListObject(t *testing.T) {
	// Legacy format test - use ?format=legacy
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	var object string
	if err := json.Unmarshal(resp["object"], &object); err != nil {
		t.Fatalf("missing object field: %v", err)
	}
	if object != "list" {
		t.Errorf("object = %q, want 'list'", object)
	}

	var data []ModelEntry
	if err := json.Unmarshal(resp["data"], &data); err != nil {
		t.Fatalf("invalid data array: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("expected non-empty data array")
	}
}

func TestListModels_AllEntriesHaveModelObject(t *testing.T) {
	// Legacy format test - use ?format=legacy
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp struct {
		Data []ModelEntry `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)

	for _, m := range resp.Data {
		if m.Object != objectModel {
			t.Errorf("model %q has object=%q, want 'model'", m.ID, m.Object)
		}
		if m.OwnedBy == "" {
			t.Errorf("model %q has empty owned_by", m.ID)
		}
		if len(m.Capabilities) == 0 {
			t.Errorf("model %q has empty capabilities", m.ID)
		}
	}
}

func TestListModels_AllRequiredProviders(t *testing.T) {
	// Legacy format test - use ?format=legacy
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp struct {
		Data []ModelEntry `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)

	providers := map[string]bool{}
	for _, m := range resp.Data {
		providers[m.OwnedBy] = true
	}

	required := []string{providerCodex, providerOpenAI, providerClaudeMax, providerAnthropic, providerGemini, providerCopilot, providerOpenCode, providerOpenRouter, providerBedrock}
	for _, p := range required {
		if !providers[p] {
			t.Errorf("missing required provider %q in model catalog", p)
		}
	}
}

func TestCapabilitiesFor_KnownProvider(t *testing.T) {
	caps := capabilitiesFor("claude-max")
	has := map[string]bool{}
	for _, c := range caps {
		has[c] = true
	}
	if !has["chat"] {
		t.Error("claude-max should have chat capability")
	}
	if !has["tools"] {
		t.Error("claude-max should have tools capability")
	}
	if !has["vision"] {
		t.Error("claude-max should have vision capability")
	}
	if !has["thinking"] {
		t.Error("claude-max should have thinking capability")
	}
}

func TestCapabilitiesFor_UnknownProvider(t *testing.T) {
	caps := capabilitiesFor("unknown")
	if len(caps) != 1 || caps[0] != capabilityChat {
		t.Errorf("unknown provider capabilities = %v, want [chat]", caps)
	}
}

func TestCapabilitiesFor_Router(t *testing.T) {
	caps := capabilitiesFor("router")
	if len(caps) != 1 || caps[0] != "routing" {
		t.Errorf("router capabilities = %v, want [routing]", caps)
	}
}

func TestContractFor_OpenAIProvider(t *testing.T) {
	c := contractFor("openai/gpt-4o", providerOpenAI)
	if c.Protocol != protocolOpenAI {
		t.Errorf("protocol = %q, want 'openai'", c.Protocol)
	}
	if c.Endpoint != endpointChatCompletions {
		t.Errorf("endpoint = %q, want '/v1/chat/completions'", c.Endpoint)
	}
	if c.SpecialFields != nil {
		t.Errorf("expected nil special_fields for openai")
	}
}

func TestContractFor_BedrockProvider(t *testing.T) {
	c := contractFor("bedrock/claude-opus-4.7", providerBedrock)
	if c.Protocol != protocolOpenAI {
		t.Errorf("protocol = %q, want 'openai'", c.Protocol)
	}
}

func TestContractFor_AnthropicProvider(t *testing.T) {
	c := contractFor("anthropic/claude-sonnet-4-6", providerAnthropic)
	if c.Protocol != protocolAnthropic {
		t.Errorf("protocol = %q, want 'anthropic'", c.Protocol)
	}
}

func TestContractFor_ClaudeMaxProvider(t *testing.T) {
	c := contractFor("claude-max/claude-sonnet-4-6", providerClaudeMax)
	if c.Protocol != protocolAnthropic {
		t.Errorf("protocol = %q, want 'anthropic'", c.Protocol)
	}
}

func TestContractFor_MiniMaxSpecialFields(t *testing.T) {
	c := contractFor("opencode/minimax-m2.5", "opencode")
	if c.Protocol != "anthropic" {
		t.Errorf("protocol = %q, want 'anthropic'", c.Protocol)
	}
	if c.SpecialFields == nil {
		t.Fatal("expected special_fields for minimax")
	}
	if c.SpecialFields.TemperatureClamp == nil {
		t.Fatal("expected temperature_clamp for minimax")
	}
	if (*c.SpecialFields.TemperatureClamp)[0] != 0.01 || (*c.SpecialFields.TemperatureClamp)[1] != 1.0 {
		t.Errorf("temperature_clamp = %v, want [0.01, 1.0]", *c.SpecialFields.TemperatureClamp)
	}
}

func TestContractFor_CodexSpecialFields(t *testing.T) {
	c := contractFor("codex/gpt-5.4", providerCodex)
	if c.SpecialFields == nil {
		t.Fatal("expected special_fields for codex")
	}
	if len(c.SpecialFields.RejectParams) != 1 || c.SpecialFields.RejectParams[0] != "temperature" {
		t.Errorf("reject_params = %v, want ['temperature']", c.SpecialFields.RejectParams)
	}
}

func TestContractFor_CopilotSpecialFields(t *testing.T) {
	// Use a valid copilot model (gpt-5 was removed from catalog in hotfix 2026-05-10).
	c := contractFor("copilot/gpt-5.4", providerCopilot)
	if c.SpecialFields == nil {
		t.Fatal("expected special_fields for copilot")
	}
	if c.SpecialFields.MaxTokensField != "max_completion_tokens" {
		t.Errorf("max_tokens_field = %q, want 'max_completion_tokens'", c.SpecialFields.MaxTokensField)
	}
}

// TestCatalog_CopilotGpt5Absent verifies copilot/gpt-5 is NOT in the static catalog.
// gpt-5 is not in the upstream Copilot /models endpoint and must not be advertised.
func TestCatalog_CopilotGpt5Absent(t *testing.T) {
	for _, m := range ModelCatalog {
		if m.ID == "copilot/gpt-5" {
			t.Errorf("copilot/gpt-5 found in static catalog but is not valid upstream; remove it")
		}
	}
}

// TestCatalog_CopilotOpusVersions verifies copilot/claude-opus-4.7 is in catalog
// and copilot/claude-opus-4.6 (invalid upstream) is absent.
func TestCatalog_CopilotOpusVersions(t *testing.T) {
	has47, has46, has45 := false, false, false
	for _, m := range ModelCatalog {
		if m.ID == "copilot/claude-opus-4.7" {
			has47 = true
		}
		if m.ID == "copilot/claude-opus-4.6" {
			has46 = true
		}
		if m.ID == "copilot/claude-opus-4.5" {
			has45 = true
		}
	}
	if !has47 {
		t.Error("copilot/claude-opus-4.7 missing from static catalog; add it")
	}
	if has46 {
		t.Error("copilot/claude-opus-4.6 found in static catalog but is not valid upstream; remove it")
	}
	if !has45 {
		t.Error("copilot/claude-opus-4.5 missing from static catalog; upstream /models returns it natively")
	}
}

// TestCatalog_CopilotHaiku45Present verifies copilot/claude-haiku-4.5 is in the catalog
// (native in upstream api.githubcopilot.com/models as of 2026-05-10).
func TestCatalog_CopilotHaiku45Present(t *testing.T) {
	for _, m := range ModelCatalog {
		if m.ID == "copilot/claude-haiku-4.5" {
			if m.OwnedBy != providerCopilot {
				t.Errorf("copilot/claude-haiku-4.5 OwnedBy = %q, want %q", m.OwnedBy, providerCopilot)
			}
			return
		}
	}
	t.Error("copilot/claude-haiku-4.5 missing from static catalog; upstream /models returns it natively")
}

func TestContractFor_RouterSpecialFields(t *testing.T) {
	c := contractFor("router/auto", providerRouter)
	if c.SpecialFields == nil {
		t.Fatal("expected special_fields for router")
	}
	if !c.SpecialFields.ModelIsPseudo {
		t.Error("expected model_is_pseudo = true for router")
	}
}

func TestContractFor_RequestResponseExamples(t *testing.T) {
	c := contractFor("openai/gpt-4o", "openai")
	if c.RequestExample == nil {
		t.Fatal("expected request_example")
	}
	if c.ResponseExample == nil {
		t.Fatal("expected response_example")
	}
	// Verify it's JSON-serializable
	_, err := json.Marshal(c.RequestExample)
	if err != nil {
		t.Fatalf("request_example not JSON-serializable: %v", err)
	}
	_, err = json.Marshal(c.ResponseExample)
	if err != nil {
		t.Fatalf("response_example not JSON-serializable: %v", err)
	}
}

func TestListModels_AllEntriesHaveContract(t *testing.T) {
	// Legacy format test - use ?format=legacy
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp struct {
		Data []ModelEntry `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)

	for _, m := range resp.Data {
		modality := modalityFor(m.ID)
		if modality != "" {
			// Non-chat models (embeddings/STT/TTS) must NOT have a chat contract.
			if m.Contract != nil {
				t.Errorf("model %q (modality=%s) should have nil contract, got %+v", m.ID, modality, m.Contract)
			}
			// Capabilities must reflect modality, not chat/tools/vision.
			for _, cap := range m.Capabilities {
				if cap == capabilityChat || cap == "tools" || cap == "vision" || cap == "thinking" {
					t.Errorf("model %q (modality=%s) has chat capability %q in legacy output", m.ID, modality, cap)
				}
			}
			continue
		}
		// Chat models must have a valid contract.
		if m.Contract == nil {
			t.Errorf("model %q missing contract", m.ID)
			continue
		}
		if m.Contract.Protocol != protocolOpenAI && m.Contract.Protocol != protocolAnthropic {
			t.Errorf("model %q has invalid protocol %q", m.ID, m.Contract.Protocol)
		}
		if m.Contract.Endpoint != endpointChatCompletions {
			t.Errorf("model %q has endpoint %q, want '/v1/chat/completions'", m.ID, m.Contract.Endpoint)
		}
	}
}

// --- New catalog format tests ---

func TestListModels_CatalogFormat_Default(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp ModelCatalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if resp.Object != "catalog" {
		t.Errorf("object = %q, want 'catalog'", resp.Object)
	}
}

func TestListModels_CatalogFormat_HasAllSections(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Data.RequestTypes == nil {
		t.Error("missing request_types section")
	}
	if resp.Data.ResponseTypes == nil {
		t.Error("missing response_types section")
	}
	if resp.Data.Providers == nil {
		t.Error("missing providers section")
	}
	if resp.Data.Models == nil {
		t.Error("missing models section")
	}
}

func TestListModels_CatalogFormat_RequestTypesNotEmpty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if len(resp.Data.RequestTypes) == 0 {
		t.Error("request_types should not be empty")
	}
}

func TestListModels_CatalogFormat_ResponseTypesNotEmpty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if len(resp.Data.ResponseTypes) == 0 {
		t.Error("response_types should not be empty")
	}
}

func TestListModels_CatalogFormat_ProvidersNotEmpty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if len(resp.Data.Providers) == 0 {
		t.Error("providers should not be empty")
	}
}

func TestListModels_CatalogFormat_AllRequiredProvidersPresent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	required := []string{providerCodex, providerOpenAI, providerClaudeMax, providerAnthropic, providerGemini, providerCopilot, providerOpenCode, providerOpenRouter, providerBedrock, providerRouter}
	for _, p := range required {
		if _, ok := resp.Data.Providers[p]; !ok {
			t.Errorf("missing required provider %q in catalog", p)
		}
	}
}

func TestListModels_CatalogFormat_AllModelsReferenceValidTypes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for id, model := range resp.Data.Models {
		if model.RequestType == "" {
			t.Errorf("model %q has empty request_type", id)
		} else if _, ok := resp.Data.RequestTypes[model.RequestType]; !ok {
			t.Errorf("model %q references unknown request_type %q", id, model.RequestType)
		}

		if model.ResponseType == "" {
			t.Errorf("model %q has empty response_type", id)
		} else if _, ok := resp.Data.ResponseTypes[model.ResponseType]; !ok {
			t.Errorf("model %q references unknown response_type %q", id, model.ResponseType)
		}

		if model.Provider == "" {
			t.Errorf("model %q has empty provider", id)
		} else if _, ok := resp.Data.Providers[model.Provider]; !ok {
			t.Errorf("model %q references unknown provider %q", id, model.Provider)
		}
	}
}

func TestListModels_CatalogFormat_ModelCountMatchesCatalog(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if len(resp.Data.Models) == 0 {
		t.Error("models section should not be empty")
	}
	if len(resp.Data.Models) != len(ModelCatalog) {
		t.Errorf("catalog has %d models, want %d", len(resp.Data.Models), len(ModelCatalog))
	}
}

func TestListModels_CatalogFormat_ProviderRoutingHint(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	// Router provider should have routing hint
	if router, ok := resp.Data.Providers[providerRouter]; ok {
		if router.RoutingHint == "" {
			t.Error("router provider should have routing_hint")
		}
	} else {
		t.Error("router provider missing from catalog")
	}
}

func TestListModels_CatalogFormat_ProviderEndpointInstructions(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for id, provider := range resp.Data.Providers {
		if provider.EndpointInstructions == "" {
			t.Errorf("provider %q missing endpoint_instructions", id)
		}
	}
}

func TestListModels_LegacyFormat_WithQueryParam(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	var object string
	if err := json.Unmarshal(resp["object"], &object); err != nil {
		t.Fatalf("missing object field: %v", err)
	}
	if object != "list" {
		t.Errorf("legacy format object = %q, want 'list'", object)
	}

	// Legacy format should have flat data array
	if _, ok := resp["data"]; !ok {
		t.Error("legacy format should have flat data array")
	}
}

func TestListModels_CatalogFormat_RouterModelsHaveSpecialFields(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	routerModels := []string{"router/auto", "router/mini", "router/free", "router/smart"}
	for _, id := range routerModels {
		model, ok := resp.Data.Models[id]
		if !ok {
			t.Errorf("router model %q missing from catalog", id)
			continue
		}
		if model.SpecialFields == nil {
			t.Errorf("router model %q should have special_fields", id)
		} else if !model.SpecialFields.ModelIsPseudo {
			t.Errorf("router model %q should have model_is_pseudo=true", id)
		}
	}
}

func TestListModels_CatalogFormat_MiniMaxModelsHaveTemperatureClamp(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	// Find minimax models
	for id, model := range resp.Data.Models {
		if model.Provider == providerMiniMax || (len(id) > 8 && id[:8] == "opencode" && len(id) > 9 && id[9:16] == "minimax") {
			if model.SpecialFields == nil {
				t.Errorf("minimax model %q should have special_fields", id)
				continue
			}
			if model.SpecialFields.TemperatureClamp == nil {
				t.Errorf("minimax model %q should have temperature_clamp", id)
			}
		}
	}
}

func TestListModels_CatalogFormat_PricePlaceholderPresent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for id, model := range resp.Data.Models {
		if model.PricePlaceholder == nil {
			t.Errorf("model %q missing price_placeholder (static placeholder required)", id)
		}
	}
}

func TestListModels_CatalogFormat_AvailabilityField(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for id, model := range resp.Data.Models {
		if model.Availability == "" {
			t.Errorf("model %q missing availability field", id)
		}
	}
}

func TestListModels_CatalogFormat_ReferentialIntegrity_CrossCheck(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	// Every request_type referenced by a model must exist
	referencedRequestTypes := make(map[string]bool)
	referencedResponseTypes := make(map[string]bool)
	referencedProviders := make(map[string]bool)

	for id, model := range resp.Data.Models {
		if model.RequestType != "" {
			referencedRequestTypes[model.RequestType] = true
		}
		if model.ResponseType != "" {
			referencedResponseTypes[model.ResponseType] = true
		}
		if model.Provider != "" {
			referencedProviders[model.Provider] = true
		}
		_ = id // silence unused
	}

	for rt := range referencedRequestTypes {
		if _, ok := resp.Data.RequestTypes[rt]; !ok {
			t.Errorf("referenced request_type %q does not exist", rt)
		}
	}
	for rt := range referencedResponseTypes {
		if _, ok := resp.Data.ResponseTypes[rt]; !ok {
			t.Errorf("referenced response_type %q does not exist", rt)
		}
	}
	for p := range referencedProviders {
		if _, ok := resp.Data.Providers[p]; !ok {
			t.Errorf("referenced provider %q does not exist", p)
		}
	}
}

func TestListModels_CatalogFormat_StaticPlaceholderForAvgResponse(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	for id, model := range resp.Data.Models {
		// avg_response_ms should be null (placeholder for future dynamic metrics)
		if model.AvgResponseMs != nil {
			t.Errorf("model %q avg_response_ms should be null placeholder, got %v", id, *model.AvgResponseMs)
		}
	}
}

// ---------------------------------------------------------------------------
// Regression tests — OpenAI embeddings catalog
// ---------------------------------------------------------------------------

// TestModelCatalog_ContainsOpenAIEmbeddingModels asserts that the three canonical
// OpenAI embedding models are present in ModelCatalog with OwnedBy == "openai".
//
// Regression: verifies the three canonical OpenAI embedding models are present.
func TestModelCatalog_ContainsOpenAIEmbeddingModels(t *testing.T) {
	want := []string{
		"openai/text-embedding-3-small",
		"openai/text-embedding-3-large",
		"openai/text-embedding-ada-002",
	}

	index := make(map[string]ModelEntry, len(ModelCatalog))
	for _, m := range ModelCatalog {
		index[m.ID] = m
	}

	for _, id := range want {
		m, ok := index[id]
		if !ok {
			t.Errorf("ModelCatalog missing embedding model %q", id)
			continue
		}
		if m.OwnedBy != providerOpenAI {
			t.Errorf("model %q OwnedBy = %q, want %q", id, m.OwnedBy, providerOpenAI)
		}
	}
}

// TestBuildCatalog_OpenAIEmbeddingsHaveEmbeddingRequestResponseTypes asserts that
// BuildCatalog() returns catalog entries for the three OpenAI embedding models
// with non-empty request_type and response_type fields.
//
// Regression: verifies BuildCatalog returns entries with request/response types.
func TestBuildCatalog_OpenAIEmbeddingsHaveEmbeddingRequestResponseTypes(t *testing.T) {
	catalog := BuildCatalog()

	embeddingModels := []string{
		"openai/text-embedding-3-small",
		"openai/text-embedding-3-large",
		"openai/text-embedding-ada-002",
	}

	for _, id := range embeddingModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing embedding model %q in catalog.Models", id)
			continue
		}
		if entry.RequestType == "" {
			t.Errorf("model %q has empty request_type", id)
		}
		if entry.ResponseType == "" {
			t.Errorf("model %q has empty response_type", id)
		}
	}
}

// TestProviderModelMatrix_EmbeddingsSection reads docs/schema/provider-model-matrix.yaml
// and asserts that:
//   - an "embeddings" top-level key exists
//   - POST /v1/embeddings is documented under it
//   - openai is listed as supported
//   - codex and copilot are listed as unsupported
//
// Regression: verifies the embeddings section exists in provider-model-matrix.yaml.
func TestProviderModelMatrix_EmbeddingsSection(t *testing.T) {
	// Path relative to the repo root; tests run from the package directory.
	// Walk up to find the file.
	matrixPath := "../../../docs/schema/provider-model-matrix.yaml"

	data, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatalf("cannot read provider-model-matrix.yaml: %v", err)
	}

	// Parse into a generic map so we don't need a rigid schema struct.
	var matrix map[string]interface{}
	if err := yaml.Unmarshal(data, &matrix); err != nil {
		t.Fatalf("cannot parse provider-model-matrix.yaml: %v", err)
	}

	embeddingsRaw, ok := matrix["embeddings"]
	if !ok {
		t.Fatal("provider-model-matrix.yaml missing top-level 'embeddings' key")
	}

	embeddings, ok := embeddingsRaw.(map[string]interface{})
	if !ok {
		t.Fatalf("'embeddings' key is not a map, got %T", embeddingsRaw)
	}

	// Assert POST /v1/embeddings is documented.
	endpoint, _ := embeddings["endpoint"].(string)
	if endpoint != "POST /v1/embeddings" {
		t.Errorf("embeddings.endpoint = %q, want %q", endpoint, "POST /v1/embeddings")
	}

	// Assert openai is listed as supported.
	supportedRaw, hasSup := embeddings["supported_providers"]
	if !hasSup {
		t.Fatal("embeddings section missing 'supported_providers' key")
	}
	supported := toStringSlice(supportedRaw)
	if !containsStr(supported, "openai") {
		t.Errorf("embeddings.supported_providers does not contain 'openai', got %v", supported)
	}

	// Assert codex and copilot are listed as unsupported.
	unsupportedRaw, hasUnsup := embeddings["unsupported_providers"]
	if !hasUnsup {
		t.Fatal("embeddings section missing 'unsupported_providers' key")
	}
	unsupported := toStringSlice(unsupportedRaw)
	for _, p := range []string{"codex", "copilot"} {
		if !containsStr(unsupported, p) {
			t.Errorf("embeddings.unsupported_providers does not contain %q, got %v", p, unsupported)
		}
	}
}

// toStringSlice converts an interface{} (expected []interface{} of strings) to []string.
func toStringSlice(v interface{}) []string {
	raw, ok := v.([]interface{})
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// containsStr reports whether slice contains s.
func containsStr(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Regression tests — OpenAI STT catalog
// ---------------------------------------------------------------------------

// TestModelCatalog_ContainsOpenAISTTModels asserts that the three canonical
// OpenAI STT models are present in ModelCatalog with OwnedBy == "openai".
//
// Regression: verifies the three canonical OpenAI STT models are present.
func TestModelCatalog_ContainsOpenAISTTModels(t *testing.T) {
	want := []string{
		"openai/whisper-1",
		"openai/gpt-4o-transcribe",
		"openai/gpt-4o-mini-transcribe",
	}

	index := make(map[string]ModelEntry, len(ModelCatalog))
	for _, m := range ModelCatalog {
		index[m.ID] = m
	}

	for _, id := range want {
		m, ok := index[id]
		if !ok {
			t.Errorf("ModelCatalog missing STT model %q", id)
			continue
		}
		if m.OwnedBy != providerOpenAI {
			t.Errorf("model %q OwnedBy = %q, want %q", id, m.OwnedBy, providerOpenAI)
		}
	}
}

// TestBuildCatalog_OpenAISTTModelsUseTranscriptionRequestResponseTypes asserts
// that BuildCatalog() returns catalog entries for the three OpenAI STT models
// with non-empty request_type, response_type, and provider == "openai".
//
// Regression: verifies BuildCatalog returns entries with request/response types.
func TestBuildCatalog_OpenAISTTModelsUseTranscriptionRequestResponseTypes(t *testing.T) {
	catalog := BuildCatalog()

	sttModels := []string{
		"openai/whisper-1",
		"openai/gpt-4o-transcribe",
		"openai/gpt-4o-mini-transcribe",
	}

	for _, id := range sttModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing STT model %q in catalog.Models", id)
			continue
		}
		if entry.RequestType == "" {
			t.Errorf("model %q has empty request_type", id)
		}
		if entry.ResponseType == "" {
			t.Errorf("model %q has empty response_type", id)
		}
		if entry.Provider != providerOpenAI {
			t.Errorf("model %q provider = %q, want %q", id, entry.Provider, providerOpenAI)
		}
	}
}

// TestListModels_CatalogFormat_OpenAISTTModelsPresent asserts that GET /v1/models
// returns a catalog response containing all three OpenAI STT model IDs.
//
// Regression: verifies GET /v1/models returns all three OpenAI STT model IDs.
func TestListModels_CatalogFormat_OpenAISTTModelsPresent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp ModelCatalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	sttModels := []string{
		"openai/whisper-1",
		"openai/gpt-4o-transcribe",
		"openai/gpt-4o-mini-transcribe",
	}

	for _, id := range sttModels {
		if _, ok := resp.Data.Models[id]; !ok {
			t.Errorf("GET /v1/models catalog missing STT model %q", id)
		}
	}
}

// TestProviderModelMatrix_STTSection reads docs/schema/provider-model-matrix.yaml
// and asserts that:
//   - a top-level "stt" key exists
//   - endpoint == "POST /v1/audio/transcriptions"
//   - supported_providers includes "openai"
//   - unsupported_providers includes "codex" and "copilot"
//
// Regression: verifies the stt section exists in provider-model-matrix.yaml.
func TestProviderModelMatrix_STTSection(t *testing.T) {
	matrixPath := "../../../docs/schema/provider-model-matrix.yaml"

	data, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatalf("cannot read provider-model-matrix.yaml: %v", err)
	}

	var matrix map[string]interface{}
	if err := yaml.Unmarshal(data, &matrix); err != nil {
		t.Fatalf("cannot parse provider-model-matrix.yaml: %v", err)
	}

	sttRaw, ok := matrix["stt"]
	if !ok {
		t.Fatal("provider-model-matrix.yaml missing top-level 'stt' key")
	}

	stt, ok := sttRaw.(map[string]interface{})
	if !ok {
		t.Fatalf("'stt' key is not a map, got %T", sttRaw)
	}

	// Assert POST /v1/audio/transcriptions is documented.
	endpoint, _ := stt["endpoint"].(string)
	if endpoint != "POST /v1/audio/transcriptions" {
		t.Errorf("stt.endpoint = %q, want %q", endpoint, "POST /v1/audio/transcriptions")
	}

	// Assert openai is listed as supported.
	supportedRaw, hasSup := stt["supported_providers"]
	if !hasSup {
		t.Fatal("stt section missing 'supported_providers' key")
	}
	supported := toStringSlice(supportedRaw)
	if !containsStr(supported, "openai") {
		t.Errorf("stt.supported_providers does not contain 'openai', got %v", supported)
	}

	// Assert codex and copilot are listed as unsupported.
	unsupportedRaw, hasUnsup := stt["unsupported_providers"]
	if !hasUnsup {
		t.Fatal("stt section missing 'unsupported_providers' key")
	}
	unsupported := toStringSlice(unsupportedRaw)
	for _, p := range []string{"codex", "copilot"} {
		if !containsStr(unsupported, p) {
			t.Errorf("stt.unsupported_providers does not contain %q, got %v", p, unsupported)
		}
	}
}

// TestModelCatalog_NoCodexCopilotSTTEntries asserts that neither codex nor copilot
// have any STT models (whisper / transcribe) in ModelCatalog.
//
// Intentional: codex/copilot STT is not supported.
func TestModelCatalog_NoCodexCopilotSTTEntries(t *testing.T) {
	for _, m := range ModelCatalog {
		if m.OwnedBy != providerCodex && m.OwnedBy != providerCopilot {
			continue
		}
		id := m.ID
		for _, keyword := range []string{"whisper", "transcribe"} {
			if len(id) >= len(keyword) {
				for i := 0; i <= len(id)-len(keyword); i++ {
					if id[i:i+len(keyword)] == keyword {
						t.Errorf("provider %q should not have STT model %q (keyword %q)", m.OwnedBy, id, keyword)
					}
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Regression tests — Non-chat models must not expose chat capabilities
// ---------------------------------------------------------------------------

// TestCatalog_EmbeddingModelsDoNotHaveChatCapabilities asserts that embedding
// models in the catalog do NOT advertise "chat", "tools", "vision", or "thinking".
func TestCatalog_EmbeddingModelsDoNotHaveChatCapabilities(t *testing.T) {
	catalog := BuildCatalog()

	embeddingModels := []string{
		"openai/text-embedding-3-small",
		"openai/text-embedding-3-large",
		"openai/text-embedding-ada-002",
	}

	chatCaps := []string{"chat", "tools", "vision", "thinking"}

	for _, id := range embeddingModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing embedding model %q", id)
			continue
		}
		capSet := make(map[string]bool)
		for _, c := range entry.Capabilities {
			capSet[c] = true
		}
		for _, bad := range chatCaps {
			if capSet[bad] {
				t.Errorf("embedding model %q must not have capability %q", id, bad)
			}
		}
		if !capSet["embeddings"] {
			t.Errorf("embedding model %q must have capability 'embeddings'", id)
		}
	}
}

// TestCatalog_STTModelsDoNotHaveChatCapabilities asserts that STT/transcription
// models in the catalog do NOT advertise "chat", "tools", "vision", or "thinking".
func TestCatalog_STTModelsDoNotHaveChatCapabilities(t *testing.T) {
	catalog := BuildCatalog()

	sttModels := []string{
		"openai/whisper-1",
		"openai/gpt-4o-transcribe",
		"openai/gpt-4o-mini-transcribe",
	}

	chatCaps := []string{"chat", "tools", "vision", "thinking"}

	for _, id := range sttModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing STT model %q", id)
			continue
		}
		capSet := make(map[string]bool)
		for _, c := range entry.Capabilities {
			capSet[c] = true
		}
		for _, bad := range chatCaps {
			if capSet[bad] {
				t.Errorf("STT model %q must not have capability %q", id, bad)
			}
		}
		if !capSet["stt"] {
			t.Errorf("STT model %q must have capability 'stt'", id)
		}
	}
}

// TestCatalog_TTSModelsDoNotHaveChatCapabilities asserts that TTS models in the
// catalog do NOT advertise "chat", "tools", "vision", or "thinking".
func TestCatalog_TTSModelsDoNotHaveChatCapabilities(t *testing.T) {
	catalog := BuildCatalog()

	ttsModels := []string{
		"openai/tts-1",
		"openai/tts-1-hd",
		"openai/gpt-4o-mini-tts",
	}

	chatCaps := []string{"chat", "tools", "vision", "thinking"}

	for _, id := range ttsModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing TTS model %q", id)
			continue
		}
		capSet := make(map[string]bool)
		for _, c := range entry.Capabilities {
			capSet[c] = true
		}
		for _, bad := range chatCaps {
			if capSet[bad] {
				t.Errorf("TTS model %q must not have capability %q", id, bad)
			}
		}
		if !capSet["tts"] {
			t.Errorf("TTS model %q must have capability 'tts'", id)
		}
	}
}

// TestCatalog_EmbeddingModelsHaveEmbeddingRequestType asserts that embedding
// models reference an embedding-specific request_type (not chat_completions_*).
func TestCatalog_EmbeddingModelsHaveEmbeddingRequestType(t *testing.T) {
	catalog := BuildCatalog()

	embeddingModels := []string{
		"openai/text-embedding-3-small",
		"openai/text-embedding-3-large",
		"openai/text-embedding-ada-002",
	}

	for _, id := range embeddingModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing embedding model %q", id)
			continue
		}
		if entry.RequestType == requestTypeOpenAI || entry.RequestType == requestTypeAnthropic {
			t.Errorf("embedding model %q must not use chat request_type %q", id, entry.RequestType)
		}
		if entry.RequestType != requestTypeEmbeddings {
			t.Errorf("embedding model %q request_type = %q, want %q", id, entry.RequestType, requestTypeEmbeddings)
		}
	}
}

// TestCatalog_STTModelsHaveTranscriptionRequestType asserts that STT models
// reference a transcription-specific request_type (not chat_completions_*).
func TestCatalog_STTModelsHaveTranscriptionRequestType(t *testing.T) {
	catalog := BuildCatalog()

	sttModels := []string{
		"openai/whisper-1",
		"openai/gpt-4o-transcribe",
		"openai/gpt-4o-mini-transcribe",
	}

	for _, id := range sttModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing STT model %q", id)
			continue
		}
		if entry.RequestType == requestTypeOpenAI || entry.RequestType == requestTypeAnthropic {
			t.Errorf("STT model %q must not use chat request_type %q", id, entry.RequestType)
		}
		if entry.RequestType != requestTypeTranscription {
			t.Errorf("STT model %q request_type = %q, want %q", id, entry.RequestType, requestTypeTranscription)
		}
	}
}

// TestCatalog_TTSModelsHaveSpeechRequestType asserts that TTS models reference
// a speech-specific request_type (not chat_completions_*).
func TestCatalog_TTSModelsHaveSpeechRequestType(t *testing.T) {
	catalog := BuildCatalog()

	ttsModels := []string{
		"openai/tts-1",
		"openai/tts-1-hd",
		"openai/gpt-4o-mini-tts",
	}

	for _, id := range ttsModels {
		entry, ok := catalog.Models[id]
		if !ok {
			t.Errorf("BuildCatalog() missing TTS model %q", id)
			continue
		}
		if entry.RequestType == requestTypeOpenAI || entry.RequestType == requestTypeAnthropic {
			t.Errorf("TTS model %q must not use chat request_type %q", id, entry.RequestType)
		}
		if entry.RequestType != requestTypeSpeech {
			t.Errorf("TTS model %q request_type = %q, want %q", id, entry.RequestType, requestTypeSpeech)
		}
	}
}

// TestAliasTranscriptionModel_Whisper1StaysDirect asserts that whisper-1 is
// preserved as-is (direct model stays direct — no silent upgrade).
func TestAliasTranscriptionModel_Whisper1StaysDirect(t *testing.T) {
	got := aliasTranscriptionModel("whisper-1")
	if got != "whisper-1" {
		t.Errorf("aliasTranscriptionModel(\"whisper-1\") = %q, want \"whisper-1\" (direct stays direct)", got)
	}
}
