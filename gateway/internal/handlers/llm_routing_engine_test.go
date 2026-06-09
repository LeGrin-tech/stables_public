package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	auth "github.com/stables-dev/stables/gateway/plugins/auth"
)

// newMockRegistry creates a *providers.Registry containing the given SubProviders.
func newMockRegistry(subProviders ...providers.SubProvider) *providers.Registry {
	reg := providers.NewRegistry()
	for _, p := range subProviders {
		reg.Register(p)
	}
	return reg
}

// mockSubProvider is a minimal SubProvider for testing.
type mockSubProvider struct {
	name   string
	isPaid bool
	execFn func(ctx context.Context, body []byte) (*providers.ProxyResponse, error)
}

func (m *mockSubProvider) Name() string { return m.name }
func (m *mockSubProvider) IsPaid() bool { return m.isPaid }
func (m *mockSubProvider) Health(ctx context.Context) providers.HealthStatus {
	return providers.HealthStatus{}
}
func (m *mockSubProvider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	if m.execFn != nil {
		return m.execFn(ctx, body)
	}
	return nil, nil
}
func (m *mockSubProvider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}

type partialEngineStreamBody struct {
	data []byte
	read bool
}

func (p *partialEngineStreamBody) Read(buf []byte) (int, error) {
	if p.read {
		return 0, io.ErrUnexpectedEOF
	}
	p.read = true
	n := copy(buf, p.data)
	return n, io.ErrUnexpectedEOF
}

func (p *partialEngineStreamBody) Close() error { return nil }

type flusherRecorderEngine struct{ *httptest.ResponseRecorder }

func (f *flusherRecorderEngine) Flush() {}

// SECTION: handleExhaustedCandidates tests

func TestHandleExhaustedCandidates_ToolSkippedOnly(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.handleExhaustedCandidates(w, []string{}, []string{"provider-a", "provider-b"})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	if got := w.Header().Get("X-Tool-Skip"); got != "provider-a,provider-b" {
		t.Errorf("X-Tool-Skip = %q, want %q", got, "provider-a,provider-b")
	}
	// No X-Providers-Tried when fallbackChain is empty
	if got := w.Header().Get("X-Providers-Tried"); got != "" {
		t.Errorf("X-Providers-Tried = %q, want empty", got)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj == nil {
		t.Fatal("expected error object in response")
	}
	if msg := errObj["message"].(string); msg != "no tool-compatible providers available" {
		t.Errorf("message = %q, want %q", msg, "no tool-compatible providers available")
	}
}

func TestWriteSubProviderStream_UnexpectedEOF_WritesDoneAndLogs(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_engine_partial")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &partialEngineStreamBody{data: []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n")},
		Provider:   "copilot",
	}

	h.writeSubProviderStream(ctx, w, resp, "copilot/claude-sonnet-4.6", "copilot", "11111111-1111-1111-1111-111111111111", time.Now())

	body := w.Body.String()
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("expected graceful [DONE] terminator, got body=%q", body)
	}
	if !strings.Contains(logBuf.String(), "incomplete_chunked_read") {
		t.Fatalf("expected stream log to include incomplete_chunked_read, got %q", logBuf.String())
	}
}

func TestHandleExhaustedCandidates_FallbackChainPresent(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.handleExhaustedCandidates(w, []string{"openai", "anthropic"}, []string{})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	// X-Tool-Skip not set when engineToolSkipped is empty
	if got := w.Header().Get("X-Tool-Skip"); got != "" {
		t.Errorf("X-Tool-Skip = %q, want empty", got)
	}
	if got := w.Header().Get("X-Providers-Tried"); got != "openai,anthropic" {
		t.Errorf("X-Providers-Tried = %q, want %q", got, "openai,anthropic")
	}

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if msg := errObj["message"].(string); msg != "all providers failed" {
		t.Errorf("message = %q, want %q", msg, "all providers failed")
	}
}

func TestHandleExhaustedCandidates_BothToolSkippedAndFallbackChain(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	// When both are non-empty, first condition is false (fallbackChain != 0),
	// so we fall through to set X-Providers-Tried and return "all providers failed"
	h.handleExhaustedCandidates(w, []string{"openai"}, []string{"provider-x"})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	// X-Tool-Skip NOT set because first condition requires fallbackChain==0
	if got := w.Header().Get("X-Tool-Skip"); got != "" {
		t.Errorf("X-Tool-Skip = %q, want empty (first if requires fallbackChain==0)", got)
	}
	// X-Providers-Tried IS set because second condition is true
	if got := w.Header().Get("X-Providers-Tried"); got != "openai" {
		t.Errorf("X-Providers-Tried = %q, want %q", got, "openai")
	}

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if msg := errObj["message"].(string); msg != "all providers failed" {
		t.Errorf("message = %q, want %q", msg, "all providers failed")
	}
}

func TestHandleExhaustedCandidates_EmptyBoth(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.handleExhaustedCandidates(w, []string{}, []string{})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	if got := w.Header().Get("X-Tool-Skip"); got != "" {
		t.Errorf("X-Tool-Skip = %q, want empty", got)
	}
	if got := w.Header().Get("X-Providers-Tried"); got != "" {
		t.Errorf("X-Providers-Tried = %q, want empty", got)
	}

	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if msg := errObj["message"].(string); msg != "all providers failed" {
		t.Errorf("message = %q, want %q", msg, "all providers failed")
	}
}

// SECTION: commitFallbackHeaders tests

func TestCommitFallbackHeaders_WithToolSkipped(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.commitFallbackHeaders(w, []string{"openai", "anthropic"}, []string{"claude-tool"})

	if got := w.Header().Get("X-Tool-Skip"); got != "claude-tool" {
		t.Errorf("X-Tool-Skip = %q, want %q", got, "claude-tool")
	}
	// X-Fallback-Chain set because chain length > 1
	if got := w.Header().Get("X-Fallback-Chain"); got != "openai,anthropic" {
		t.Errorf("X-Fallback-Chain = %q, want %q", got, "openai,anthropic")
	}
}

func TestCommitFallbackHeaders_NoToolSkipped(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.commitFallbackHeaders(w, []string{"openai", "anthropic"}, []string{})

	// X-Tool-Skip not set when engineToolSkipped is empty
	if got := w.Header().Get("X-Tool-Skip"); got != "" {
		t.Errorf("X-Tool-Skip = %q, want empty", got)
	}
	// X-Fallback-Chain set because chain length > 1
	if got := w.Header().Get("X-Fallback-Chain"); got != "openai,anthropic" {
		t.Errorf("X-Fallback-Chain = %q, want %q", got, "openai,anthropic")
	}
}

func TestCommitFallbackHeaders_SingleItemChain(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	// Single-item chain should NOT set X-Fallback-Chain (len > 1 check in setFallbackHeaders)
	h.commitFallbackHeaders(w, []string{"openai"}, []string{"claude-tool"})

	if got := w.Header().Get("X-Tool-Skip"); got != "claude-tool" {
		t.Errorf("X-Tool-Skip = %q, want %q", got, "claude-tool")
	}
	if got := w.Header().Get("X-Fallback-Chain"); got != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty (single item)", got)
	}
}

func TestCommitFallbackHeaders_EmptyBoth(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()

	h.commitFallbackHeaders(w, []string{}, []string{})

	// No headers set when both are empty
	if got := w.Header().Get("X-Tool-Skip"); got != "" {
		t.Errorf("X-Tool-Skip = %q, want empty", got)
	}
	if got := w.Header().Get("X-Fallback-Chain"); got != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty", got)
	}
}

// SECTION: prepareCandidateRequest tests

func TestPrepareCandidateRequest_MessagesOperation(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		mode:     routing.ModeDirect,
		strategy: "",
		meta:     chatCompletionMeta{Model: "gpt-4o"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 0)

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.Operation != "messages" {
		t.Errorf("Operation = %q, want messages", um.Operation)
	}
	if um.IntegrationPath != "bifrost_api" {
		t.Errorf("IntegrationPath = %q, want bifrost_api", um.IntegrationPath)
	}
}

func TestPrepareCandidateRequest_ChatCompletionsOperation(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		mode:     routing.ModeDirect,
		strategy: "",
		meta:     chatCompletionMeta{Model: "gpt-4o"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 0)

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.Operation != "chat.completions" {
		t.Errorf("Operation = %q, want chat.completions", um.Operation)
	}
}

func TestPrepareCandidateRequest_SubscriptionIntegrationPath(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	ctx := &attemptContext{
		mode:     routing.ModeSmart,
		strategy: routing.StrategyAdvisory,
		meta:     chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 0)

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.IntegrationPath != "subscription_plugin" {
		t.Errorf("IntegrationPath = %q, want subscription_plugin", um.IntegrationPath)
	}
	if um.RouterMode != "smart" {
		t.Errorf("RouterMode = %q, want smart", um.RouterMode)
	}
	if um.SmartStrategy != "advisory" {
		t.Errorf("SmartStrategy = %q, want advisory", um.SmartStrategy)
	}
}

func TestPrepareCandidateRequest_APIIntegrationPath(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		mode:     routing.ModeDirect,
		strategy: "",
		meta:     chatCompletionMeta{Model: "gpt-4o"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 0)

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.IntegrationPath != "bifrost_api" {
		t.Errorf("IntegrationPath = %q, want bifrost_api", um.IntegrationPath)
	}
}

func TestPrepareCandidateRequest_MetadataFields(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "anthropic", Type: routing.TypeAPI}
	ctx := &attemptContext{
		mode:          routing.ModeSmart,
		strategy:      routing.StrategyCheapFirst,
		toolUse:       true,
		toolCount:     2,
		toolChoice:    "auto",
		fallbackChain: []string{"openai"},
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 1) // index 1

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.RouterMode != "smart" {
		t.Errorf("RouterMode = %q, want smart", um.RouterMode)
	}
	if um.SmartStrategy != "cheap-first" {
		t.Errorf("SmartStrategy = %q, want cheap-first", um.SmartStrategy)
	}
	if !um.HasToolUse {
		t.Error("HasToolUse = false, want true")
	}
	if um.ToolCallCount != 2 {
		t.Errorf("ToolCallCount = %d, want 2", um.ToolCallCount)
	}
	if um.ToolChoice != "auto" {
		t.Errorf("ToolChoice = %q, want auto", um.ToolChoice)
	}
	if um.ModelRouted != "claude-3-5-sonnet-20241022" {
		t.Errorf("ModelRouted = %q, want claude-3-5-sonnet-20241022", um.ModelRouted)
	}
	if len(um.FallbackChain) != 1 || um.FallbackChain[0] != "openai" {
		t.Errorf("FallbackChain = %v, want [openai]", um.FallbackChain)
	}
	if um.AttemptSeq != 2 { // index + 1
		t.Errorf("AttemptSeq = %d, want 2", um.AttemptSeq)
	}
}

func TestPrepareCandidateRequest_SemanticFallbackObservabilityJSONIsRuntimeJSON(t *testing.T) {
	h := &LLMHandler{}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "minimax", Type: routing.TypeAPI}
	ctx := &attemptContext{
		fallbackChain: []string{"copilot", "minimax"},
		meta:          chatCompletionMeta{Model: "minimax/minimax-m2.5"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 1)
	um := got.Context().Value(usageMetadataKey).(usageMetadata)

	if um.ProviderObservabilityJSON != `{"fallback_kind":"semantic_substitution"}` {
		t.Fatalf("ProviderObservabilityJSON = %q, want runtime JSON", um.ProviderObservabilityJSON)
	}
	if !json.Valid([]byte(um.ProviderObservabilityJSON)) {
		t.Fatalf("ProviderObservabilityJSON is not valid JSON: %q", um.ProviderObservabilityJSON)
	}
}

func TestApplyAdvisoryUsageMetadata_SetsTypedFieldsAndSafeJSON(t *testing.T) {
	um := usageMetadata{}
	advisory := routing.AdvisoryRecommendation{
		Classification: routing.AdvisoryClassification{
			Complexity:   routing.ComplexityReasoning,
			Score:        0.72,
			Reason:       "reasoning markers detected",
			MessageCount: 2,
			TokenHint:    120,
		},
		RecommendedProvider:      "opencode",
		RecommendedModel:         "minimax/minimax-m2.5",
		CandidateCount:           2,
		IncompatibleSkippedCount: 1,
		IncompatibleSkipped:      []string{"codex"},
	}

	applyAdvisoryUsageMetadata(&um, advisory, "copilot", "copilot/claude-sonnet-4.6")

	if um.AdvisoryComplexity != "reasoning" || um.AdvisoryScore != 0.72 {
		t.Fatalf("typed advisory complexity/score = %q/%f", um.AdvisoryComplexity, um.AdvisoryScore)
	}
	if um.AdvisoryRecommendedProvider != "opencode" || um.AdvisoryRecommendedModel != "minimax/minimax-m2.5" {
		t.Fatalf("typed advisory recommendation = %q/%q", um.AdvisoryRecommendedProvider, um.AdvisoryRecommendedModel)
	}
	if um.AdvisoryIncompatibleSkippedCount != 1 {
		t.Fatalf("typed incompatible skipped = %d, want 1", um.AdvisoryIncompatibleSkippedCount)
	}
	if !json.Valid([]byte(um.ProviderObservabilityJSON)) {
		t.Fatalf("ProviderObservabilityJSON invalid: %q", um.ProviderObservabilityJSON)
	}
	if strings.Contains(um.ProviderObservabilityJSON, "Please") {
		t.Fatalf("ProviderObservabilityJSON contains raw prompt: %q", um.ProviderObservabilityJSON)
	}
}

// SECTION: trySubscriptionProvider early-return tests

func TestTrySubscriptionProvider_NonSubscriptionType(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		meta:       chatCompletionMeta{Model: "gpt-4o"},
		body:       []byte(`{}`),
		candidates: []routing.ProviderEntry{candidate},
	}

	got := h.trySubscriptionProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false for non-subscription type")
	}
}

func TestTrySubscriptionProvider_NilRegistry(t *testing.T) {
	h := &LLMHandler{} // registry is nil
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	ctx := &attemptContext{
		meta:       chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:       []byte(`{}`),
		candidates: []routing.ProviderEntry{candidate},
	}

	got := h.trySubscriptionProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when registry is nil")
	}
}

func TestTrySubscriptionProvider_RegistryGetNil(t *testing.T) {
	h := &LLMHandler{}
	// Empty registry returns nil for any Get call
	h.registry = providers.NewRegistry()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	ctx := &attemptContext{
		meta:       chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:       []byte(`{}`),
		candidates: []routing.ProviderEntry{candidate},
	}

	got := h.trySubscriptionProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when registry.Get returns nil")
	}
}

// SECTION: tryBYOKProvider early-return tests

func TestTryBYOKProvider_NilResolver(t *testing.T) {
	h := &LLMHandler{} // byokResolver is nil
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		meta:       chatCompletionMeta{Model: "gpt-4o"},
		body:       []byte(`{}`),
		candidates: []routing.ProviderEntry{candidate},
	}

	got := h.tryBYOKProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when byokResolver is nil")
	}
}

// SECTION: attemptCandidate tool-use skip branch tests

func TestAttemptCandidate_ToolUseSkipsUnsupported(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "copilot", Type: routing.TypeSubscription}
	ctx := &attemptContext{
		toolUse:       true, // request has tool calls
		toolCount:     1,
		toolChoice:    "auto",
		fallbackChain: []string{},
		engineSkipped: []string{},
		candidates:    []routing.ProviderEntry{candidate},
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:          []byte(`{}`),
	}

	h.attemptCandidate(w, r, ctx, candidate, 0)

	// copilot supports tool calls (per capabilities map), so it is NOT skipped.
	// It is added to fallbackChain and routed via Bifrost.
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "copilot" {
		t.Errorf("fallbackChain = %v, want [copilot]", ctx.fallbackChain)
	}
	if len(ctx.engineSkipped) != 0 {
		t.Errorf("engineSkipped = %v, want empty", ctx.engineSkipped)
	}
	if ctx.stopped {
		t.Error("stopped = true, want false (routed via Bifrost, not stopped)")
	}
}

func TestAttemptCandidate_ToolUseSkipsMultipleUnsupported(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "copilot", Type: routing.TypeSubscription}
	ctx := &attemptContext{
		toolUse:       true,
		toolCount:     2,
		toolChoice:    "auto",
		fallbackChain: []string{"openai"},
		engineSkipped: []string{},
		candidates:    []routing.ProviderEntry{candidate},
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:          []byte(`{}`),
	}

	h.attemptCandidate(w, r, ctx, candidate, 1)

	// copilot supports tool calls (per capabilities map), so it is NOT skipped.
	// Previous chain entries preserved, copilot appended to fallbackChain.
	if len(ctx.fallbackChain) != 2 {
		t.Errorf("fallbackChain len = %d, want 2", len(ctx.fallbackChain))
	}
	if ctx.fallbackChain[0] != "openai" || ctx.fallbackChain[1] != "copilot" {
		t.Errorf("fallbackChain = %v, want [openai, copilot]", ctx.fallbackChain)
	}
	if len(ctx.engineSkipped) != 0 {
		t.Errorf("engineSkipped = %v, want empty", ctx.engineSkipped)
	}
}

// SECTION: tryCandidates integration tests

func TestTryCandidates_AllSkipped_ExhaustedWithToolSkip(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)

	// Both candidates don't support tool calls (not in ProviderCapabilities map,
	// so SupportsToolCalls returns false by strict default policy).
	candidates := []routing.ProviderEntry{
		{Name: "copilot-free", Type: routing.TypeSubscription},
		{Name: "gemini-free", Type: routing.TypeSubscription},
	}

	h.tryCandidates(w, r, []byte(`{"tool_use": true}`), chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}, candidates, routing.ModeSmart, routing.StrategyAdvisory, true)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	if got := w.Header().Get("X-Tool-Skip"); got != "copilot-free,gemini-free" {
		t.Errorf("X-Tool-Skip = %q, want %q", got, "copilot-free,gemini-free")
	}
}

func TestTryCandidates_AllFail_ExhaustedWithProvidersTried(t *testing.T) {
	h := &LLMHandler{}
	// Empty registry returns nil provider so all subscription attempts fail immediately
	h.registry = providers.NewRegistry()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)

	candidates := []routing.ProviderEntry{
		{Name: "claude-max", Type: routing.TypeSubscription},
		{Name: "openai-pro", Type: routing.TypeSubscription},
	}

	h.tryCandidates(w, r, []byte(`{}`), chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}, candidates, routing.ModeSmart, routing.StrategyAdvisory, false)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
	// Both candidates were added to fallback chain despite failing
	if got := w.Header().Get("X-Providers-Tried"); got != "claude-max,openai-pro" {
		t.Errorf("X-Providers-Tried = %q, want %q", got, "claude-max,openai-pro")
	}
}

func TestRouteRequest_DirectCodexGPT55NeverAttemptsMiniMax(t *testing.T) {
	minimaxExecuted := false
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{PriorityChain: []routing.ProviderEntry{
		{Name: "codex", Type: routing.TypeSubscription, ModelFamily: "openai"},
		{Name: "minimax", Type: routing.TypeAPI, ModelFamily: "minimax"},
	}}, newMockStatusChecker([]string{"codex", "minimax"}))
	h.registry = newMockRegistry(
		&mockSubProvider{name: "codex", execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return nil, context.DeadlineExceeded
		}},
		&mockSubProvider{name: "minimax", isPaid: true, execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			minimaxExecuted = true
			return &providers.ProxyResponse{StatusCode: 200, Body: []byte(`{}`), Provider: "minimax"}, nil
		}},
	)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	h.routeRequest(w, r, []byte(`{"model":"codex/gpt-5.5"}`), chatCompletionMeta{Model: "codex/gpt-5.5"})

	if minimaxExecuted {
		t.Fatal("direct codex/gpt-5.5 attempted incompatible MiniMax fallback")
	}
}

func TestChatCompletion_LegacyNoEngineDirectMiniMaxGPT55DoesNotInvokeMiniMax(t *testing.T) {
	minimaxExecuted := false
	h := &LLMHandler{registry: newMockRegistry(&mockSubProvider{
		name:   "minimax",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			minimaxExecuted = true
			return &providers.ProxyResponse{StatusCode: http.StatusOK, Body: []byte(`{}`), Provider: "minimax"}, nil
		},
	})}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"minimax/gpt-5.5","messages":[{"role":"user","content":"hi"}]}`))
	h.ChatCompletion(w, req)

	if minimaxExecuted {
		t.Fatal("legacy no-engine minimax/gpt-5.5 invoked incompatible MiniMax provider")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestMessages_LegacyNoEngineDirectMiniMaxGPT55DoesNotInvokeMiniMax(t *testing.T) {
	minimaxExecuted := false
	h := &LLMHandler{registry: newMockRegistry(&mockSubProvider{
		name:   "minimax",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			minimaxExecuted = true
			return &providers.ProxyResponse{StatusCode: http.StatusOK, Body: []byte(`{}`), Provider: "minimax"}, nil
		},
	})}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"minimax/gpt-5.5","messages":[{"role":"user","content":"hi"}]}`))
	h.Messages(w, req)

	if minimaxExecuted {
		t.Fatal("legacy no-engine messages minimax/gpt-5.5 invoked incompatible MiniMax provider")
	}
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

// SECTION: trySubscriptionProvider success/failure branch tests

func TestTrySubscriptionProvider_Success(t *testing.T) {
	h := &LLMHandler{}
	sub := &mockSubProvider{
		name:   "claude-max",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: 200,
				Body:       []byte(`{"choices":[{"message":{"content":"success"}}]}`),
				Headers:    http.Header{},
			}, nil
		},
	}
	h.registry = newMockRegistry(sub)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	// Simulate what attemptCandidate does before calling trySubscriptionProvider:
	// 1. Add candidate to fallbackChain
	ctx.fallbackChain = append(ctx.fallbackChain, candidate.Name)
	// 2. Build enriched request
	attemptReq := h.prepareCandidateRequest(r, candidate, ctx, 0)

	got := h.trySubscriptionProvider(w, attemptReq, candidate, ctx, 0)

	if !got {
		t.Error("expected true when subscription provider succeeds")
	}
	if !ctx.stopped {
		t.Error("expected stopped=true on success")
	}
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "claude-max" {
		t.Errorf("fallbackChain = %v, want [claude-max]", ctx.fallbackChain)
	}
}

func TestTrySubscriptionProvider_FailureRecordsFallbackAttempt(t *testing.T) {
	h := &LLMHandler{}
	sub := &mockSubProvider{
		name:   "claude-max",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			// Return a timeout error which is fallback-eligible per providers.ClassifyError
			return nil, context.DeadlineExceeded
		},
	}
	h.registry = newMockRegistry(sub)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	// Two candidates - index 0 is NOT the last, so fallback-eligible errors return false
	candidates := []routing.ProviderEntry{
		candidate,
		{Name: "openai-pro", Type: routing.TypeSubscription},
	}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	// Simulate what attemptCandidate does before calling trySubscriptionProvider:
	// 1. Add candidate to fallbackChain
	ctx.fallbackChain = append(ctx.fallbackChain, candidate.Name)
	// 2. Build enriched request
	attemptReq := h.prepareCandidateRequest(r, candidate, ctx, 0)

	// index 0 is not last (len=2), so fallback-eligible errors return false
	got := h.trySubscriptionProvider(w, attemptReq, candidate, ctx, 0)

	if got {
		t.Error("expected false when subscription provider fails (not last, fallback-eligible)")
	}
	if ctx.stopped {
		t.Error("expected stopped=false on failure (not last)")
	}
	// fallbackChain already contains candidate from setup above
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "claude-max" {
		t.Errorf("fallbackChain = %v, want [claude-max]", ctx.fallbackChain)
	}
}

// SECTION: attemptCandidate API Bifrost path tests

func TestAttemptCandidate_APIRoutedViaBifrost(t *testing.T) {
	// API type goes directly to Bifrost (not subscription provider).
	// With empty registry and nil byokResolver, it falls through to Bifrost.
	// Since we can't easily mock routeViaBifrost, we verify the fallbackChain
	// is populated correctly (which happens before Bifrost is called).
	h := &LLMHandler{}
	h.registry = providers.NewRegistry() // empty registry

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	// API type doesn't try subscription provider, goes directly to Bifrost after BYOK
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		toolUse:       false,
		candidates:    []routing.ProviderEntry{candidate},
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	h.attemptCandidate(w, r, ctx, candidate, 0)

	// openai is added to fallback chain even though BYOK fails and Bifrost is called
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "openai" {
		t.Errorf("fallbackChain = %v, want [openai]", ctx.fallbackChain)
	}
	// API type doesn't check registry, so fallbackChain is set before Bifrost call
}

// SECTION: Bifrost double-write regression tests

// TestAttemptCandidate_BifrostSetsStoppedFlag is a regression test for the
// double-write bug: when the Bifrost path is taken, ctx.stopped must be set
// so tryCandidates does not call handleExhaustedCandidates afterwards.
func TestAttemptCandidate_BifrostSetsStoppedFlag(t *testing.T) {
	h := &LLMHandler{}
	h.registry = providers.NewRegistry() // empty — forces Bifrost path

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    []routing.ProviderEntry{candidate},
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	h.attemptCandidate(w, r, ctx, candidate, 0)

	// After Bifrost path, ctx.stopped must be true to prevent double-write.
	if !ctx.stopped {
		t.Error("ctx.stopped = false after Bifrost path; double-write bug would occur")
	}
}

// TestTryCandidates_BifrostNoConcatenatedError verifies that when the only
// candidate is an API type (Bifrost path), the response body is written exactly
// once — no concatenated JSON error objects.
func TestTryCandidates_BifrostNoConcatenatedError(t *testing.T) {
	h := &LLMHandler{}
	h.registry = providers.NewRegistry() // empty — forces Bifrost path

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)

	candidates := []routing.ProviderEntry{
		{Name: "openai", Type: routing.TypeAPI},
	}

	h.tryCandidates(w, r, []byte(`{}`), chatCompletionMeta{Model: "gpt-4o"}, candidates, routing.ModeDirect, "", false)

	body := w.Body.String()
	// A double-write produces two top-level JSON objects separated by a newline,
	// e.g. `{"error":{...}}\n{"error":{...}}\n`.
	// Count newline-separated non-empty lines; more than one means double-write.
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	if lines > 1 {
		t.Errorf("response body contains %d JSON lines (double-write bug): %q", lines, body)
	}
}

// SECTION: tryCandidates success-stop branch tests

func TestTryCandidates_SubscriptionSuccessStops(t *testing.T) {
	h := &LLMHandler{}
	sub := &mockSubProvider{
		name:   "claude-max",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: 200,
				Body:       []byte(`{"choices":[{"message":{"content":"success"}}]}`),
				Headers:    http.Header{},
			}, nil
		},
	}
	h.registry = newMockRegistry(sub)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)

	candidates := []routing.ProviderEntry{
		{Name: "claude-max", Type: routing.TypeSubscription},
		{Name: "openai-pro", Type: routing.TypeSubscription},
	}

	h.tryCandidates(w, r, []byte(`{}`), chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}, candidates, routing.ModeSmart, routing.StrategyAdvisory, false)

	// First candidate succeeds (200), so no exhausted response written
	if w.Code == http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200 (success)", w.Code)
	}
	// No X-Providers-Tried because first provider succeeded
	if got := w.Header().Get("X-Providers-Tried"); got != "" {
		t.Errorf("X-Providers-Tried = %q, want empty (succeeded on first)", got)
	}
}

func TestTryCandidates_FirstFailsSecondSucceeds(t *testing.T) {
	h := &LLMHandler{}
	failSub := &mockSubProvider{
		name:   "claude-max",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return nil, fmt.Errorf("provider error")
		},
	}
	successSub := &mockSubProvider{
		name:   "openai-pro",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: 200,
				Body:       []byte(`{"choices":[{"message":{"content":"success"}}]}`),
				Headers:    http.Header{},
			}, nil
		},
	}
	h.registry = newMockRegistry(failSub, successSub)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)

	candidates := []routing.ProviderEntry{
		{Name: "claude-max", Type: routing.TypeSubscription},
		{Name: "openai-pro", Type: routing.TypeSubscription},
	}

	h.tryCandidates(w, r, []byte(`{}`), chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}, candidates, routing.ModeSmart, routing.StrategyAdvisory, false)

	// Second candidate succeeds (200)
	if w.Code == http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200 (second provider succeeded)", w.Code)
	}
}

// SECTION: tryBYOKProvider branch tests

func TestTryBYOKProvider_ResolveReturnsNilCred_NoBinding(t *testing.T) {
	// byokResolver.Resolve returns (nil, nil) when no binding exists
	h := &LLMHandler{}
	mockStore := &mockBYOKStore{
		binding: nil, // no binding
		account: nil,
	}
	h.byokResolver = byok.NewResolver(mockStore)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	got := h.tryBYOKProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when BYOK resolve returns nil cred (no binding)")
	}
}

func TestTryBYOKProvider_ResolveReturnsError(t *testing.T) {
	// byokResolver.Resolve returns (nil, error) on lookup failure
	h := &LLMHandler{}
	mockStore := &mockBYOKStore{
		bindingErr: fmt.Errorf("store unavailable"),
	}
	h.byokResolver = byok.NewResolver(mockStore)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	got := h.tryBYOKProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when BYOK resolve returns error")
	}
}

func TestTryBYOKProvider_NewProxyProviderFails_UnknownProvider(t *testing.T) {
	// byok.NewProxyProvider fails for unknown provider (not in endpoint registry)
	h := &LLMHandler{}
	mockStore := &mockBYOKStore{
		binding: &models.ClientProviderBinding{
			ProviderAccountID: 1,
		},
		account: &models.ProviderAccount{
			ID:              1,
			IsActive:        true,
			EnvVarName:      "TEST_API_KEY",
			CredentialOwner: "client",
		},
	}
	h.byokResolver = byok.NewResolver(mockStore)
	t.Setenv("TEST_API_KEY", "test-key-008")

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	// "unknown-provider" is not in the BYOK endpoint registry
	candidate := routing.ProviderEntry{Name: "unknown-provider", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	got := h.tryBYOKProvider(w, r, candidate, ctx, 0)

	if got {
		t.Error("expected false when NewProxyProvider fails for unknown provider")
	}
}

func TestTryBYOKProvider_Success_SetsStoppedTrue(t *testing.T) {
	// BYOK resolve succeeds, proxy created, trySubProvider succeeds
	h := &LLMHandler{}
	mockStore := &mockBYOKStore{
		binding: &models.ClientProviderBinding{
			ProviderAccountID: 1,
		},
		account: &models.ProviderAccount{
			ID:              1,
			IsActive:        true,
			EnvVarName:      "TEST_API_KEY",
			CredentialOwner: "client",
		},
	}
	h.byokResolver = byok.NewResolver(mockStore)
	t.Setenv("TEST_API_KEY", "test-key-001")

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r = r.WithContext(auth.WithClient(r.Context(), &models.Client{ID: "11111111-1111-1111-1111-111111111111"}))
	// "openai" is in the BYOK endpoint registry
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	got := h.tryBYOKProvider(w, r, candidate, ctx, 0)

	if !got {
		t.Error("expected true when BYOK trySubProvider succeeds")
	}
	if !ctx.stopped {
		t.Error("expected stopped=true on success")
	}
	if w.Header().Get("X-BYOK") != "openai" {
		t.Errorf("X-BYOK = %q, want openai", w.Header().Get("X-BYOK"))
	}
	if w.Header().Get("X-BYOK-Owner") != "client" {
		t.Errorf("X-BYOK-Owner = %q, want client", w.Header().Get("X-BYOK-Owner"))
	}
}

// mockSmartConfigProvider is a minimal SmartConfigProvider for testing.
type mockSmartConfigProvider struct {
	cfg models.SmartConfig
}

func (m *mockSmartConfigProvider) GetConfig() models.SmartConfig {
	return m.cfg
}

// mockStatusChecker is a minimal StatusChecker for testing routing engine.
type mockStatusChecker struct {
	statuses map[string]string
}

func (m *mockStatusChecker) ProviderStatus(name string) string {
	if s, ok := m.statuses[name]; ok {
		return s
	}
	return "ok" // default to healthy status
}

func newMockStatusChecker(providers []string) *mockStatusChecker {
	statuses := make(map[string]string)
	for _, p := range providers {
		statuses[p] = "ok"
	}
	return &mockStatusChecker{statuses: statuses}
}

// SECTION: routeViaEngine integration tests

func TestRouteViaEngine_ModeSmartAdvisory_NoCandidates(t *testing.T) {
	// smart/advisory executes the baseline auto chain, not the engine priority chain.
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{PriorityChain: []routing.ProviderEntry{}}, &mockStatusChecker{statuses: map[string]string{}})
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{}`)

	// "smart/advisory" resolves to ModeSmart with StrategyAdvisory
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/advisory"})

	if got := w.Header().Get("X-Smart-Decision"); got != "recommendation-only" {
		t.Errorf("X-Smart-Decision = %q, want recommendation-only", got)
	}
	if got := w.Header().Get("X-Smart-Primary-Target"); got == "" {
		t.Errorf("X-Smart-Primary-Target not set, want baseline first target")
	}
}

func TestRouteViaEngine_ModeSmartAdvisory_WithCandidates_SetsAdvisoryHeaders(t *testing.T) {
	// When engine.SelectAll returns candidates in advisory mode,
	// routeViaEngine should set advisory complexity/score headers and X-Router-Mode
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "openai", Type: routing.TypeAPI},
			{Name: "anthropic", Type: routing.TypeSubscription},
		},
	}, newMockStatusChecker([]string{"openai", "anthropic"}))
	h.registry = providers.NewRegistry() // empty - causes all to fail via bifrost

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{"model":"smart/advisory"}`)

	// "smart/advisory" resolves to ModeSmart with StrategyAdvisory
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/advisory"})

	// Should set router mode and advisory headers
	if got := w.Header().Get("X-Router-Mode"); got != "smart" {
		t.Errorf("X-Router-Mode = %q, want smart", got)
	}
	if got := w.Header().Get("X-Advisory-Complexity"); got == "" {
		t.Errorf("X-Advisory-Complexity not set, expected non-empty")
	}
	if got := w.Header().Get("X-Advisory-Score"); got == "" {
		t.Errorf("X-Advisory-Score not set, expected non-empty")
	}
	if got := w.Header().Get("X-Smart-Confidence"); got != "approximate" {
		t.Errorf("X-Smart-Confidence = %q, want approximate", got)
	}
	// X-Smart-Primary-Target reflects the first candidate after advisory reordering
	// (may differ from original order)
	if got := w.Header().Get("X-Smart-Primary-Target"); got == "" {
		t.Errorf("X-Smart-Primary-Target not set, expected non-empty")
	}
}

func TestRouteViaEngine_ModeSmartAdvisory_RecommendationOnlyKeepsBaselineExecution(t *testing.T) {
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{PriorityChain: []routing.ProviderEntry{
		{Name: "copilot", Type: routing.TypeSubscription},
		{Name: "opencode", Type: routing.TypeSubscription},
	}}, newMockStatusChecker([]string{"copilot", "opencode"}))
	copilot := &fakeSubProvider{name: "copilot", respBody: []byte(`{"id":"ok"}`), respCode: 200, respProv: "copilot"}
	opencode := &fakeSubProvider{name: "opencode", respBody: []byte(`{"id":"wrong"}`), respCode: 200, respProv: "opencode"}
	h.registry = newMockRegistry(copilot, opencode)

	body := []byte(`{"model":"smart/advisory","messages":[{"role":"user","content":"Please think through step by step and then analyze architecture tradeoffs for a distributed database API"}]}`)
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body)))
	client := &models.Client{FallbackChain: []models.FallbackStep{
		{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
		{Provider: "opencode", Models: []string{"minimax/minimax-m2.5"}},
	}}
	r = r.WithContext(auth.WithClient(r.Context(), client))
	w := httptest.NewRecorder()

	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/advisory"})

	if got := w.Header().Get("X-Smart-Decision"); got != "recommendation-only" {
		t.Fatalf("X-Smart-Decision = %q, want recommendation-only", got)
	}
	if got := w.Header().Get("X-Smart-Primary-Target"); got != "copilot" {
		t.Fatalf("X-Smart-Primary-Target = %q, want actual baseline provider copilot", got)
	}
	if got := w.Header().Get("X-Advisory-Recommended-Provider"); got != "opencode" {
		t.Fatalf("X-Advisory-Recommended-Provider = %q, want opencode", got)
	}
	if got := w.Header().Get("X-Provider-Used"); got != "copilot" {
		t.Fatalf("X-Provider-Used = %q, want baseline execution provider copilot", got)
	}
	if copilot.routerMode != "smart" || copilot.smartStrategy != "advisory" {
		t.Fatalf("usage metadata mode/strategy = %q/%q, want smart/advisory", copilot.routerMode, copilot.smartStrategy)
	}
	if copilot.observabilityJSON == "" || !json.Valid([]byte(copilot.observabilityJSON)) {
		t.Fatalf("advisory observability JSON missing or invalid: %q", copilot.observabilityJSON)
	}
	if strings.Contains(copilot.observabilityJSON, "distributed database API") {
		t.Fatalf("advisory observability JSON persisted raw prompt: %s", copilot.observabilityJSON)
	}
}

func TestRouteViaEngine_ModeSmartCheapFirst_Disabled_DoesNotInvokeAdvisory(t *testing.T) {
	// When cheap-first is disabled via smartConfig, routeViaEngine should
	// fail that strategy rather than implicitly invoking smart/advisory.
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "openai-pro", Type: routing.TypeSubscription},
		},
	}, newMockStatusChecker([]string{"openai-pro"}))
	h.registry = providers.NewRegistry()
	h.smartConfig = &mockSmartConfigProvider{
		cfg: models.SmartConfig{
			Enabled:         true,
			DefaultStrategy: "cheap-first",
			Strategies: []models.StrategyConfig{
				{Name: "cheap-first", Enabled: false}, // DISABLED
				{Name: "advisory", Enabled: true},
			},
		},
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{}`)

	// "smart" resolves to ModeSmart with StrategyCheapFirst
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart"})

	// Should set headers indicating cheap-first was disabled.
	if got := w.Header().Get("X-Smart-Decision"); got != "cheap-first-disabled" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-disabled", got)
	}
	if got := w.Header().Get("X-Smart-Reason"); got != "strategy disabled in config" {
		t.Errorf("X-Smart-Reason = %q, want strategy disabled in config", got)
	}
	if got := w.Header().Get("X-Advisory-Complexity"); got != "" {
		t.Errorf("X-Advisory-Complexity = %q, want empty for disabled cheap-first", got)
	}
}

func TestRouteViaEngine_CMLForceModel_SetsModeDirect(t *testing.T) {
	// When X-CML-Force-Model is set, mode becomes ModeDirect
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "openai", Type: routing.TypeAPI},
		},
	}, newMockStatusChecker([]string{"openai"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set("X-CML-Force-Model", "gpt-4o")
	body := []byte(`{}`)

	h.routeRequest(w, r, body, chatCompletionMeta{Model: "any-model"})

	if got := w.Header().Get("X-CML-Force-Model-Applied"); got != "gpt-4o" {
		t.Errorf("X-CML-Force-Model-Applied = %q, want gpt-4o", got)
	}
}

func TestRouteViaEngine_CMLStrategy_OverridesStrategy(t *testing.T) {
	// When X-CML-Strategy is set in smart mode, it should be resolved and applied
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "openai", Type: routing.TypeAPI},
		},
	}, newMockStatusChecker([]string{"openai"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set("X-CML-Strategy", "advisory")
	body := []byte(`{}`)

	// "smart" resolves to ModeSmart with StrategyCheapFirst, but X-CML-Strategy overrides to advisory
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart"})

	if got := w.Header().Get("X-CML-Strategy-Applied"); got != "advisory" {
		t.Errorf("X-CML-Strategy-Applied = %q, want advisory", got)
	}
}

func TestRouteViaEngine_ModeAuto_ResolvesChain(t *testing.T) {
	// When model triggers ModeAuto, routeViaEngine should resolve chain and call routeViaChain
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "openai", Type: routing.TypeAPI},
		},
	}, newMockStatusChecker([]string{"openai"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	// "auto" model name resolves to ModeAuto
	body := []byte(`{}`)

	h.routeRequest(w, r, body, chatCompletionMeta{Model: "auto"})

	// Should set router mode header
	if got := w.Header().Get("X-Router-Mode"); got != "auto" {
		t.Errorf("X-Router-Mode = %q, want auto", got)
	}
}

func TestRouteViaEngine_ModeSmartAdvisory_AdvisoryDisabled(t *testing.T) {
	// When advisory strategy is disabled, explicit smart/advisory should execute
	// the baseline chain without advisory recommendation metadata.
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "copilot", Type: routing.TypeSubscription},
		},
	}, newMockStatusChecker([]string{"copilot"}))
	copilot := &fakeSubProvider{name: "copilot", respBody: []byte(`{"id":"ok"}`), respCode: 200, respProv: "copilot"}
	h.registry = newMockRegistry(copilot)
	h.smartConfig = &mockSmartConfigProvider{
		cfg: models.SmartConfig{
			Enabled:         true,
			DefaultStrategy: "advisory",
			Strategies: []models.StrategyConfig{
				{Name: "cheap-first", Enabled: true},
				{Name: "advisory", Enabled: false}, // DISABLED
			},
		},
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r = r.WithContext(auth.WithClient(r.Context(), &models.Client{FallbackChain: []models.FallbackStep{
		{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
	}}))
	body := []byte(`{}`)

	// "smart/advisory" resolves to ModeSmart with StrategyAdvisory
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/advisory"})

	if got := w.Header().Get("X-Smart-Decision"); got != "disabled-baseline" {
		t.Errorf("X-Smart-Decision = %q, want disabled-baseline", got)
	}
	if got := w.Header().Get("X-Smart-Reason"); got != "strategy disabled in config" {
		t.Errorf("X-Smart-Reason = %q, want strategy disabled in config", got)
	}
	if got := w.Header().Get("X-Provider-Used"); got != "copilot" {
		t.Errorf("X-Provider-Used = %q, want baseline provider copilot", got)
	}
	if got := w.Header().Get("X-Advisory-Recommended-Provider"); got != "" {
		t.Errorf("X-Advisory-Recommended-Provider = %q, want empty for disabled advisory", got)
	}
	if copilot.smartStrategy != "" || copilot.observabilityJSON != "" {
		t.Fatalf("disabled advisory metadata = strategy %q json %q, want no recommendation", copilot.smartStrategy, copilot.observabilityJSON)
	}
}

func TestRouteViaEngine_ModeSmartTiny_SetsAssessmentHeaders(t *testing.T) {
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "copilot", Type: routing.TypeSubscription},
			{Name: "claude-max", Type: routing.TypeSubscription},
		},
	}, newMockStatusChecker([]string{"copilot", "claude-max"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{"messages":[{"role":"user","content":"hello"}]}`)

	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/tiny"})

	if got := w.Header().Get("X-Router-Mode"); got != "smart" {
		t.Errorf("X-Router-Mode = %q, want smart", got)
	}
	if got := w.Header().Get("X-Smart-Strategy"); got != string(routing.StrategyTinyModel) {
		t.Errorf("X-Smart-Strategy = %q, want %q", got, routing.StrategyTinyModel)
	}
	if got := w.Header().Get("X-Smart-Strategy-Action"); got != "tiny-model-assessment" {
		t.Errorf("X-Smart-Strategy-Action = %q, want tiny-model-assessment", got)
	}
	if got := w.Header().Get("X-Smart-Primary-Target"); got == "" {
		t.Error("X-Smart-Primary-Target not set")
	}
}

func TestRouteViaEngine_ModeSmartParallel_UsesParallelJudgeFallback(t *testing.T) {
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "copilot", Type: routing.TypeSubscription},
			{Name: "claude-max", Type: routing.TypeSubscription},
		},
	}, newMockStatusChecker([]string{"copilot", "claude-max"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{"messages":[{"role":"user","content":"compare two paths"}]}`)

	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/parallel"})

	if got := w.Header().Get("X-Router-Mode"); got != "smart" {
		t.Errorf("X-Router-Mode = %q, want smart", got)
	}
	if got := w.Header().Get("X-Smart-Strategy"); got != string(routing.StrategyParallelJudge) {
		t.Errorf("X-Smart-Strategy = %q, want %q", got, routing.StrategyParallelJudge)
	}
	if got := w.Header().Get("X-Smart-Strategy-Action"); got != "parallel-judge" {
		t.Errorf("X-Smart-Strategy-Action = %q, want parallel-judge", got)
	}
	if got := w.Header().Get("X-Providers-Tried"); got != "copilot,claude-max" {
		t.Errorf("X-Providers-Tried = %q, want copilot,claude-max", got)
	}
}

func TestExtractUserMessageReturnsLastUserMessage(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"first"},{"role":"assistant","content":"middle"},{"role":"user","content":"last"}]}`)

	if got := extractUserMessage(body); got != "last" {
		t.Fatalf("extractUserMessage = %q, want last", got)
	}
}

func TestExtractUserMessageReturnsEmptyForInvalidOrMissingUser(t *testing.T) {
	for _, body := range [][]byte{[]byte(`not-json`), []byte(`{"messages":[{"role":"assistant","content":"only"}]}`)} {
		if got := extractUserMessage(body); got != "" {
			t.Fatalf("extractUserMessage(%q) = %q, want empty", body, got)
		}
	}
}

// SECTION: attemptCandidate subscription early-return branch tests

func TestAttemptCandidate_SubscriptionFailsWithFallbackEligibleError_ReturnsEarly(t *testing.T) {
	// When subscription provider fails with fallback-eligible error (not last candidate),
	// attemptCandidate returns early without trying BYOK or Bifrost.
	h := &LLMHandler{}
	// Registry with a failing subscription provider
	h.registry = providers.NewRegistry()
	h.registry.Register(&failingSubProvider{
		name: "claude-max",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "claude-max", Type: routing.TypeSubscription}
	candidates := []routing.ProviderEntry{
		candidate,
		{Name: "openai-pro", Type: routing.TypeSubscription},
	}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"},
		body:          []byte(`{}`),
		toolUse:       false,
		candidates:    candidates,
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	h.attemptCandidate(w, r, ctx, candidate, 0)

	// candidate added to fallbackChain
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "claude-max" {
		t.Errorf("fallbackChain = %v, want [claude-max]", ctx.fallbackChain)
	}
	// Not stopped - loop should continue to next candidate
	if ctx.stopped {
		t.Error("expected stopped=false (should continue to next candidate)")
	}
	// BYOK was not attempted (nil resolver) and Bifrost was not called
	// because subscription type returns early after failing sub provider
}

// SECTION: ModeDirect PaidFallback fix tests

func TestRouteViaEngine_ModeDirect_TypeAPI_IsAllowed(t *testing.T) {
	// Regression: direct requests to TypeAPI providers (e.g. minimax/M2.7-highspeed)
	// must not be filtered out by the PaidFallback=false guard.
	// When mode==ModeDirect, PaidFallback must be set to true so TypeAPI providers are included.
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			// Only a TypeAPI provider — no subscription available.
			{Name: "opencode", Type: routing.TypeAPI, ModelFamily: "minimax"},
		},
	}, newMockStatusChecker([]string{"opencode"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{}`)

	// "minimax/M2.7-highspeed" resolves to ModeDirect
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "minimax/M2.7-highspeed"})

	// Must NOT return 503 — the TypeAPI provider should be reachable in direct mode.
	// (It will fail at Bifrost level with no real key, but the routing layer must not block it.)
	if w.Code == http.StatusServiceUnavailable {
		body := w.Body.String()
		if body == `{"error":"no available providers"}` || body == "{\"error\":\"no available providers\"}\n" {
			t.Errorf("direct mode to TypeAPI provider returned 503 no available providers — PaidFallback fix not applied")
		}
	}
	// X-Router-Mode must be set to "direct"
	if got := w.Header().Get("X-Router-Mode"); got != "direct" {
		t.Errorf("X-Router-Mode = %q, want direct", got)
	}
}

func TestRouteViaEngine_ModeSmartAdvisory_TypeAPI_StillBlocked(t *testing.T) {
	// Invariant: smart/advisory must NOT enable PaidFallback or execute the TypeAPI engine chain.
	h := &LLMHandler{}
	h.engine = routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			// Only TypeAPI — no subscription.
			{Name: "openai", Type: routing.TypeAPI, ModelFamily: "openai"},
		},
	}, newMockStatusChecker([]string{"openai"}))
	h.registry = providers.NewRegistry()

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	body := []byte(`{}`)

	// "smart/advisory" resolves to ModeSmart + StrategyAdvisory; PaidFallback must stay false.
	h.routeRequest(w, r, body, chatCompletionMeta{Model: "smart/advisory"})

	if got := w.Header().Get("X-Smart-Decision"); got != "recommendation-only" {
		t.Errorf("X-Smart-Decision = %q, want recommendation-only", got)
	}
	if got := w.Header().Get("X-Smart-Primary-Target"); got == "openai" {
		t.Errorf("X-Smart-Primary-Target = %q, want baseline chain target, not TypeAPI engine provider", got)
	}
}

// SECTION: Registry-backed TypeAPI provider (minimax) regression tests

// TestTrySubscriptionProvider_TypeAPI_InRegistry_UsesRegistryPath verifies that
// a TypeAPI candidate registered in the registry (e.g. minimax) is routed via
// the registry plugin path, not skipped.
func TestTrySubscriptionProvider_TypeAPI_InRegistry_UsesRegistryPath(t *testing.T) {
	executed := false
	sub := &mockSubProvider{
		name:   "minimax",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			executed = true
			return &providers.ProxyResponse{
				StatusCode: 200,
				Body:       []byte(`{"choices":[{"message":{"content":"ok"}}]}`),
				Headers:    http.Header{},
			}, nil
		},
	}
	h := &LLMHandler{}
	h.registry = newMockRegistry(sub)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	// TypeAPI candidate — this is what buildRoutingConfig produces for minimax (IsPaid==true)
	candidate := routing.ProviderEntry{Name: "minimax", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "minimax-m2.5"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{"minimax"},
		engineSkipped: []string{},
	}
	attemptReq := h.prepareCandidateRequest(r, candidate, ctx, 0)

	got := h.trySubscriptionProvider(w, attemptReq, candidate, ctx, 0)

	if !got {
		t.Error("expected true: TypeAPI registry provider should be handled via registry path")
	}
	if !executed {
		t.Error("expected registry Execute to be called for TypeAPI minimax candidate")
	}
	if !ctx.stopped {
		t.Error("expected stopped=true on registry success")
	}
}

// TestTrySubscriptionProvider_TypeAPI_NotInRegistry_ReturnsFalse verifies that
// a TypeAPI candidate NOT in the registry (e.g. plain openai via Bifrost) returns false
// so the caller can proceed to BYOK/Bifrost.
func TestTrySubscriptionProvider_TypeAPI_NotInRegistry_ReturnsFalse(t *testing.T) {
	h := &LLMHandler{}
	h.registry = providers.NewRegistry() // empty — openai not registered

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	candidates := []routing.ProviderEntry{candidate}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "gpt-4o"},
		body:          []byte(`{}`),
		candidates:    candidates,
		fallbackChain: []string{"openai"},
		engineSkipped: []string{},
	}
	attemptReq := h.prepareCandidateRequest(r, candidate, ctx, 0)

	got := h.trySubscriptionProvider(w, attemptReq, candidate, ctx, 0)

	if got {
		t.Error("expected false: TypeAPI provider not in registry should not be handled here")
	}
}

// TestAttemptCandidate_TypeAPI_InRegistry_DoesNotFallThroughToBifrost verifies that
// a TypeAPI candidate in the registry (minimax) does NOT fall through to Bifrost
// after a fallback-eligible registry failure — it returns early so the next candidate is tried.
// Uses a rate-limit error (fallback-eligible) so trySubProvider returns false without writing.
func TestAttemptCandidate_TypeAPI_InRegistry_DoesNotFallThroughToBifrost(t *testing.T) {
	sub := &mockSubProvider{
		name:   "minimax",
		isPaid: true,
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			// Rate-limit error: FallbackEligible=true, so trySubProvider returns false
			// (does not write response) when isLast=false.
			return nil, fmt.Errorf("upstream returned 429: rate limit exceeded")
		},
	}
	h := &LLMHandler{}
	h.registry = newMockRegistry(sub)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	minimaxCandidate := routing.ProviderEntry{Name: "minimax", Type: routing.TypeAPI}
	nextCandidate := routing.ProviderEntry{Name: "openai", Type: routing.TypeAPI}
	ctx := &attemptContext{
		meta:          chatCompletionMeta{Model: "minimax-m2.5"},
		body:          []byte(`{}`),
		candidates:    []routing.ProviderEntry{minimaxCandidate, nextCandidate},
		fallbackChain: []string{},
		engineSkipped: []string{},
	}

	h.attemptCandidate(w, r, ctx, minimaxCandidate, 0)

	// minimax added to fallback chain
	if len(ctx.fallbackChain) != 1 || ctx.fallbackChain[0] != "minimax" {
		t.Errorf("fallbackChain = %v, want [minimax]", ctx.fallbackChain)
	}
	// NOT stopped — loop should continue to next candidate
	if ctx.stopped {
		t.Error("expected stopped=false: registry failure should not stop the loop")
	}
	// No response written yet (fallback-eligible error with isLast=false)
	if w.Code != http.StatusOK {
		t.Errorf("response code = %d after fallback-eligible registry failure, want 200 (no response written)", w.Code)
	}
}

// TestPrepareCandidateRequest_TypeAPI_InRegistry_UsesSubscriptionPluginPath verifies
// that the integration path is "subscription_plugin" for TypeAPI registry providers.
func TestPrepareCandidateRequest_TypeAPI_InRegistry_UsesSubscriptionPluginPath(t *testing.T) {
	sub := &mockSubProvider{name: "minimax", isPaid: true}
	h := &LLMHandler{}
	h.registry = newMockRegistry(sub)

	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	candidate := routing.ProviderEntry{Name: "minimax", Type: routing.TypeAPI}
	ctx := &attemptContext{
		mode: routing.ModeDirect,
		meta: chatCompletionMeta{Model: "minimax-m2.5"},
	}

	got := h.prepareCandidateRequest(r, candidate, ctx, 0)

	um := got.Context().Value(usageMetadataKey).(usageMetadata)
	if um.IntegrationPath != "subscription_plugin" {
		t.Errorf("IntegrationPath = %q, want subscription_plugin for TypeAPI registry provider", um.IntegrationPath)
	}
}

// ============================================================================
// REGRESSION: Codex streaming incident — incomplete chunked / unexpected EOF
// before any content must NOT synthesize graceful [DONE].
// ============================================================================

// emptyStreamBody simulates a stream that closes immediately with an
// incomplete-chunked error before forwarding any content bytes.
// This is the exact failure mode from the Codex incident: peer closed
// connection without a complete body, zero content forwarded.
type emptyStreamBody struct{}

func (e *emptyStreamBody) Read(buf []byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}
func (e *emptyStreamBody) Close() error { return nil }

// incompleteChunkedBody simulates the "incomplete chunked read" error string
// that the net/http transport emits when chunked transfer encoding is truncated.
type incompleteChunkedBody struct{}

func (b *incompleteChunkedBody) Read(buf []byte) (int, error) {
	return 0, fmt.Errorf("http: incomplete chunked read")
}
func (b *incompleteChunkedBody) Close() error { return nil }

// TestWriteSubProviderStream_NoContent_UnexpectedEOF_EmitsErrorNotDone verifies
// that when the upstream stream closes with io.ErrUnexpectedEOF before any
// content is forwarded, the gateway emits an error SSE event instead of the
// synthetic [DONE] terminator.
//
// Before fix: gateway emitted "data: [DONE]\n\n" (silent empty success).
// After fix:  gateway emits "data: {\"error\":...}\n\n" (explicit error).
func TestWriteSubProviderStream_NoContent_UnexpectedEOF_EmitsErrorNotDone(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_incident_eof")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &emptyStreamBody{},
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-demo", time.Now())

	body := w.Body.String()

	// MUST NOT emit synthetic [DONE] when no content was forwarded
	if strings.Contains(body, "data: [DONE]") {
		t.Errorf("incident regression: gateway emitted synthetic [DONE] with zero content forwarded — silent empty success; body=%q", body)
	}

	// MUST emit an error SSE event
	if !strings.Contains(body, "data: {") {
		t.Errorf("expected error SSE event in body, got: %q", body)
	}

	// Log MUST classify the terminal error
	logStr := logBuf.String()
	if !strings.Contains(logStr, "done_source") && !strings.Contains(logStr, "terminal_error") && !strings.Contains(logStr, "incomplete_chunked") && !strings.Contains(logStr, "unexpected_eof") {
		t.Errorf("expected structured diagnostic in log (done_source/terminal_error/incomplete_chunked/unexpected_eof), got: %q", logStr)
	}
}

// TestWriteSubProviderStream_NoContent_IncompleteChunked_EmitsErrorNotDone
// verifies the same contract for the "incomplete chunked read" error string.
func TestWriteSubProviderStream_NoContent_IncompleteChunked_EmitsErrorNotDone(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_incident_chunked")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &incompleteChunkedBody{},
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-demo", time.Now())

	body := w.Body.String()

	if strings.Contains(body, "data: [DONE]") {
		t.Errorf("incident regression: gateway emitted synthetic [DONE] with zero content forwarded (incomplete chunked); body=%q", body)
	}
	if !strings.Contains(body, "data: {") {
		t.Errorf("expected error SSE event in body, got: %q", body)
	}
}

// TestWriteSubProviderStream_WithContent_UnexpectedEOF_WritesDone verifies
// that when content WAS forwarded before the unexpected EOF, the gateway
// still emits [DONE] (tolerant behavior for late truncation).
// This preserves the existing behavior for partial-but-useful streams.
func TestWriteSubProviderStream_WithContent_UnexpectedEOF_WritesDone(t *testing.T) {
	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_partial_ok")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		// partialEngineStreamBody sends one chunk then returns ErrUnexpectedEOF
		Body:     &partialEngineStreamBody{data: []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n")},
		Provider: "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-demo", time.Now())

	body := w.Body.String()
	// Content was forwarded → tolerant [DONE] is acceptable
	if !strings.Contains(body, "data: [DONE]") {
		t.Errorf("expected [DONE] after partial content stream, got: %q", body)
	}
}

// TestWriteSubProviderStream_NormalEOF_NoContent_EmitsError verifies that
// plain io.EOF with zero content is also treated as an error (not graceful).
// A normal successful stream always sends [DONE] before EOF via the Codex
// translator, so bare EOF with no content is anomalous.
func TestWriteSubProviderStream_NormalEOF_NoContent_EmitsError(t *testing.T) {
	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_bare_eof")

	// Body that immediately returns io.EOF with no data
	pr, pw := io.Pipe()
	pw.Close() // immediate EOF

	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       pr,
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-demo", time.Now())

	body := w.Body.String()
	// Bare EOF with no content forwarded should NOT emit synthetic [DONE]
	if strings.Contains(body, "data: [DONE]") {
		t.Errorf("bare EOF with no content should not emit synthetic [DONE]; body=%q", body)
	}
}

// TestStreamTerminalClassification_DiagnosticsInLog verifies that the stream
// log line includes structured diagnostics: chunks_forwarded, done_source,
// terminal_error class.
func TestStreamTerminalClassification_DiagnosticsInLog(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_diag")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &emptyStreamBody{},
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-diag", time.Now())

	logStr := logBuf.String()
	// Must log chunks forwarded
	if !strings.Contains(logStr, "chunks=") {
		t.Errorf("expected chunks= in log, got: %q", logStr)
	}
	// Must log done_source or terminal_error classification
	hasDoneSource := strings.Contains(logStr, "done_source=")
	hasTerminalErr := strings.Contains(logStr, "terminal_error=")
	if !hasDoneSource && !hasTerminalErr {
		t.Errorf("expected done_source= or terminal_error= in log for diagnostic classification, got: %q", logStr)
	}
}

// errorOnWriteResponseWriter is an http.ResponseWriter whose Write always fails,
// simulating a client disconnect mid-stream.
type errorOnWriteResponseWriter struct {
	*httptest.ResponseRecorder
}

func (e *errorOnWriteResponseWriter) Write(_ []byte) (int, error) {
	return 0, fmt.Errorf("write: broken pipe")
}

func (e *errorOnWriteResponseWriter) Flush() {}

// oneChunkThenEOFBody sends one data chunk and then returns io.EOF.
type oneChunkThenEOFBody struct {
	sent bool
}

func (b *oneChunkThenEOFBody) Read(buf []byte) (int, error) {
	if b.sent {
		return 0, io.EOF
	}
	b.sent = true
	data := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
	n := copy(buf, data)
	return n, nil
}
func (b *oneChunkThenEOFBody) Close() error { return nil }

// TestWriteSubProviderStream_WriteError_StopsRelaying verifies that when
// w.Write returns an error (client disconnected mid-stream), the relay loop
// stops immediately and classifies the terminal error as write_error /
// client_disconnected rather than continuing to read from upstream.
func TestWriteSubProviderStream_WriteError_StopsRelaying(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &errorOnWriteResponseWriter{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_write_err")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &oneChunkThenEOFBody{},
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-gone", time.Now())

	logStr := logBuf.String()
	// Must classify as client_disconnected (write error path)
	if !strings.Contains(logStr, "client_disconnected") && !strings.Contains(logStr, "write_error") {
		t.Errorf("expected client_disconnected or write_error in log after write failure, got: %q", logStr)
	}
	// chunks forwarded must be 0 (write failed before incrementing)
	if !strings.Contains(logStr, "chunks=0") {
		t.Errorf("expected chunks=0 after write error (relay stopped), got: %q", logStr)
	}
}

// TestWriteSubProviderStream_NoContent_EOF_LogUsageGetsNonEmptyErr verifies that
// for the incident case (eofLike && chunksForwarded == 0), the log line contains
// a non-empty err= field — confirming that logUsage receives a meaningful error
// rather than the suppressed empty string that would silently record a success.
func TestWriteSubProviderStream_NoContent_EOF_LogUsageGetsNonEmptyErr(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	h := &LLMHandler{}
	w := &flusherRecorderEngine{ResponseRecorder: httptest.NewRecorder()}
	ctx := context.WithValue(context.Background(), requestIDKey, "req_logusage_eof")
	resp := &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       &emptyStreamBody{}, // immediate ErrUnexpectedEOF, zero content
		Provider:   "codex",
	}

	h.writeSubProviderStream(ctx, w, resp, "codex/gpt-5.4", "codex", "client-demo", time.Now())

	logStr := logBuf.String()
	// The log line must show a non-empty err= for the incident case.
	// The stream log prints err=<streamErr> which is always non-empty here.
	// We additionally verify terminal_error is not "none" (would indicate no error classified).
	if strings.Contains(logStr, "terminal_error=none") {
		t.Errorf("terminal_error=none for no-content EOF — incident case not classified; log: %q", logStr)
	}
	// err= field in log must not be empty for the incident case
	if strings.Contains(logStr, "err= ") || strings.Contains(logStr, "err=\n") {
		t.Errorf("err= is empty in log for no-content EOF incident case — logUsage would record silent success; log: %q", logStr)
	}
}
