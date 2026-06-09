package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// ---------------------------------------------------------------------------
// gpt-image-2 structural compatibility tests
//
// These tests verify that gpt-image-2 is structurally compatible with the
// existing Bifrost image generation path (RawRequestBody passthrough) WITHOUT
// live OpenAI API verification. The goal is offline proof only.
//
// Planned-only proof per planning:
//   - Bifrost image path uses RawRequestBody / byte fidelity for arbitrary body
//   - gpt-image-2 is NOT exposed in supported model catalog/cost
//   - live direct OpenAI verification is blocked by organization verification
//   - Codex/Copilot image_generation rejection already covered by existing tests
// ---------------------------------------------------------------------------

// mockBifrostImageGatewayForGPTImage2 captures the last image generation request.
type mockBifrostImageGatewayForGPTImage2 struct {
	lastReq   *schemas.BifrostImageGenerationRequest
	lastCtx   *schemas.BifrostContext
	resp      *schemas.BifrostImageGenerationResponse
	respErr   *schemas.BifrostError
	callCount int
}

func (m *mockBifrostImageGatewayForGPTImage2) SpeechRequest(ctx *schemas.BifrostContext, req *schemas.BifrostSpeechRequest) (*schemas.BifrostSpeechResponse, *schemas.BifrostError) {
	return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "not implemented"}}
}

func (m *mockBifrostImageGatewayForGPTImage2) TranscriptionRequest(ctx *schemas.BifrostContext, req *schemas.BifrostTranscriptionRequest) (*schemas.BifrostTranscriptionResponse, *schemas.BifrostError) {
	return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "not implemented"}}
}

func (m *mockBifrostImageGatewayForGPTImage2) EmbeddingRequest(ctx *schemas.BifrostContext, req *schemas.BifrostEmbeddingRequest) (*schemas.BifrostEmbeddingResponse, *schemas.BifrostError) {
	return nil, &schemas.BifrostError{Error: &schemas.ErrorField{Message: "not implemented"}}
}

func (m *mockBifrostImageGatewayForGPTImage2) ImageGenerationRequest(ctx *schemas.BifrostContext, req *schemas.BifrostImageGenerationRequest) (*schemas.BifrostImageGenerationResponse, *schemas.BifrostError) {
	m.callCount++
	m.lastCtx = ctx
	m.lastReq = req
	return m.resp, m.respErr
}

// TestGPTImage2_RawRequestBodyPassthrough verifies that a gpt-image-2 request
// is passed through to Bifrost with exact byte fidelity (RawRequestBody).
// This is the core structural compatibility test.
func TestGPTImage2_RawRequestBodyPassthrough(t *testing.T) {
	mockGw := &mockBifrostImageGatewayForGPTImage2{
		resp: &schemas.BifrostImageGenerationResponse{Model: "gpt-image-2"},
	}
	bh := NewBifrostHelper(mockGw, nil)

	// Simulate a gpt-image-2 request body (arbitrary format)
	gptImage2Body := `{"model":"gpt-image-2","prompt":"a sunset over mountains","size":"1024x1024","n":1}`

	bifrostCtx := schemas.NewBifrostContext(nil, time.Now().Add(120*time.Second))
	bifrostCtx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)
	bifrostReq := &schemas.BifrostImageGenerationRequest{
		Provider:       "openai",
		Model:          "gpt-image-2",
		RawRequestBody: []byte(gptImage2Body),
	}

	resp, bifrostErr := bh.CallImageGeneration(bifrostCtx, bifrostReq)

	// Verify Bifrost was called exactly once
	if mockGw.callCount != 1 {
		t.Errorf("Bifrost call count = %d, want 1", mockGw.callCount)
	}

	// Verify request was captured
	if mockGw.lastReq == nil {
		t.Fatal("Bifrost request was not captured")
	}

	// Verify Provider = openai
	if mockGw.lastReq.Provider != "openai" {
		t.Errorf("Provider = %q, want openai", mockGw.lastReq.Provider)
	}

	// Verify Model = gpt-image-2
	if mockGw.lastReq.Model != "gpt-image-2" {
		t.Errorf("Model = %q, want gpt-image-2", mockGw.lastReq.Model)
	}

	// Verify RawRequestBody contains exact bytes
	if mockGw.lastReq.RawRequestBody == nil {
		t.Fatal("RawRequestBody is nil, want exact request bytes")
	}
	if string(mockGw.lastReq.RawRequestBody) != gptImage2Body {
		t.Errorf("RawRequestBody = %q, want %q", string(mockGw.lastReq.RawRequestBody), gptImage2Body)
	}

	// Verify success response
	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp.Model != "gpt-image-2" {
		t.Errorf("response Model = %q, want gpt-image-2", resp.Model)
	}
}

// TestGPTImage2_BifrostSuccessResponse verifies that a successful Bifrost
// response for gpt-image-2 is passed through correctly.
func TestGPTImage2_BifrostSuccessResponse(t *testing.T) {
	mockGw := &mockBifrostImageGatewayForGPTImage2{
		resp: &schemas.BifrostImageGenerationResponse{
			Model:   "gpt-image-2",
			Created: 1234567890,
		},
	}
	bh := NewBifrostHelper(mockGw, nil)

	gptImage2Body := `{"model":"gpt-image-2","prompt":"a sunset"}`
	bifrostCtx := schemas.NewBifrostContext(nil, time.Now().Add(120*time.Second))
	bifrostCtx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)
	bifrostReq := &schemas.BifrostImageGenerationRequest{
		Provider:       "openai",
		Model:          "gpt-image-2",
		RawRequestBody: []byte(gptImage2Body),
	}

	resp, bifrostErr := bh.CallImageGeneration(bifrostCtx, bifrostReq)

	if bifrostErr != nil {
		t.Errorf("expected nil error, got %v", bifrostErr)
	}
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp.Model != "gpt-image-2" {
		t.Errorf("Model = %q, want gpt-image-2", resp.Model)
	}
}

// TestGPTImage2_BifrostErrorResponse verifies that a Bifrost error for
// gpt-image-2 is propagated correctly.
func TestGPTImage2_BifrostErrorResponse(t *testing.T) {
	mockGw := &mockBifrostImageGatewayForGPTImage2{
		respErr: &schemas.BifrostError{
			StatusCode: intPtr(500),
			Error:      &schemas.ErrorField{Message: "upstream failure"},
		},
	}
	bh := NewBifrostHelper(mockGw, nil)

	gptImage2Body := `{"model":"gpt-image-2","prompt":"a sunset"}`
	bifrostCtx := schemas.NewBifrostContext(nil, time.Now().Add(120*time.Second))
	bifrostCtx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)
	bifrostReq := &schemas.BifrostImageGenerationRequest{
		Provider:       "openai",
		Model:          "gpt-image-2",
		RawRequestBody: []byte(gptImage2Body),
	}

	resp, bifrostErr := bh.CallImageGeneration(bifrostCtx, bifrostReq)

	if resp != nil {
		t.Errorf("expected nil response on error, got %v", resp)
	}
	if bifrostErr == nil {
		t.Fatal("expected non-nil error")
	}
	if bifrostErr.Error.Message != "upstream failure" {
		t.Errorf("error message = %q, want %q", bifrostErr.Error.Message, "upstream failure")
	}
}

// ---------------------------------------------------------------------------
// gpt-image-2 non-exposure tests
//
// These tests verify that gpt-image-2 is NOT exposed in:
//   - Model catalog (BuildCatalog / ListModels)
//   - Cost estimation (EstimateCostUSD)
//
// Per planning: adding gpt-image-2 cost row would be dishonest since
// per-image pricing is not representable in token-only ModelCost schema.
// ---------------------------------------------------------------------------

// TestGPTImage2_NotInModelCatalog_LegacyFormat verifies that gpt-image-2
// does not appear in the legacy model list format.
func TestGPTImage2_NotInModelCatalog_LegacyFormat(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models?format=legacy", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp struct {
		Data []ModelEntry `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)

	for _, m := range resp.Data {
		if m.ID == "openai/gpt-image-2" {
			t.Errorf("gpt-image-2 should NOT be in catalog, found: %s", m.ID)
		}
	}
}

// TestGPTImage2_NotInModelCatalog_CatalogFormat verifies that gpt-image-2
// does not appear in the structured catalog format.
func TestGPTImage2_NotInModelCatalog_CatalogFormat(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()
	ListModels(w, req)

	var resp ModelCatalogResponse
	json.Unmarshal(w.Body.Bytes(), &resp)

	if _, ok := resp.Data.Models["openai/gpt-image-2"]; ok {
		t.Error("gpt-image-2 should NOT be in catalog models section")
	}
}

// TestGPTImage2_EstimateCostUSD_ReturnsZero verifies that token cost estimation
// remains zero for gpt-image-2 while live/account verification is blocked.
func TestGPTImage2_EstimateCostUSD_ReturnsZero(t *testing.T) {
	cost := models.EstimateCostUSD("openai", "gpt-image-2", 1000, 500)
	if cost != 0 {
		t.Errorf("EstimateCostUSD(openai, gpt-image-2, ...) = %f, want 0 while support gate is blocked", cost)
	}
}

// TestGPTImage2_ModelCosts_NotPresent verifies that gpt-image-2 is not
// in the BuildCatalog output.
func TestGPTImage2_ModelCosts_NotPresent(t *testing.T) {
	catalog := BuildCatalog()
	if _, ok := catalog.Models["openai/gpt-image-2"]; ok {
		t.Error("openai/gpt-image-2 should not be in BuildCatalog output")
	}
}

// ---------------------------------------------------------------------------
// Codex/Copilot image_generation rejection already verified
// (covered by existing tests in modality_provider_preflight_test.go:
//  - TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Copilot
//  - TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Codex
//  - TestRejectUnsupportedModality_ImageGen_Copilot_Rejects
//  - TestRejectUnsupportedModality_ImageGen_OpenAI_Allows
// These tests already PASS, confirming codex/copilot are rejected.
// ---------------------------------------------------------------------------

func TestGPTImage2_CodexCopilotImageGenerationRemainUnsupported(t *testing.T) {
	for _, provider := range []string{providerCodex, providerCopilot} {
		if routing.SupportsModality(provider, "image_generation") {
			t.Errorf("%s must not support image_generation", provider)
		}
		for _, model := range ModelCatalog {
			if model.OwnedBy == provider && strings.Contains(model.ID, "image") {
				t.Errorf("%s must not expose image model %q", provider, model.ID)
			}
		}
	}
}

// TestGPTImage2_InvalidJSON_Returns400 verifies that malformed JSON returns
// 400 before reaching Bifrost.
func TestGPTImage2_InvalidJSON_Returns400(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := strings.NewReader(`{bad json}`)
	req := httptest.NewRequest("POST", "/v1/images/generations", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for invalid JSON", w.Code)
	}

	if !strings.Contains(w.Body.String(), "invalid JSON") {
		t.Errorf("error should contain 'invalid JSON', got: %s", w.Body.String())
	}
}

// TestGPTImage2_MissingModel_Returns400 verifies that missing model field
// returns 400 before reaching Bifrost.
func TestGPTImage2_MissingModel_Returns400(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := strings.NewReader(`{"prompt":"a cat"}`)
	req := httptest.NewRequest("POST", "/v1/images/generations", body)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for missing model", w.Code)
	}

	if !strings.Contains(w.Body.String(), "model is required") {
		t.Errorf("error should contain 'model is required', got: %s", w.Body.String())
	}
}

// TestGPTImage2_ResolveModalityProvider_DefaultsToOpenAI verifies that
// gpt-image-2 without explicit provider resolves to openai via resolveModalityProvider.
func TestGPTImage2_ResolveModalityProvider_DefaultsToOpenAI(t *testing.T) {
	provider := resolveModalityProvider("", "gpt-image-2", "image_generation")
	if provider != schemas.OpenAI {
		t.Errorf("resolveModalityProvider(..., gpt-image-2, image_generation) = %q, want openai", provider)
	}
}
