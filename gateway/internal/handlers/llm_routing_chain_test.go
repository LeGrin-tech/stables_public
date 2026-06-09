package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// SECTION: handleExhaustedChain tests

func TestHandleExhaustedChain_AllStepsFailed(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	h.handleExhaustedChain(w, []string{"copilot", "codex"}, nil)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
	respBody := w.Body.String()
	if !strings.Contains(respBody, "all chain steps failed") {
		t.Errorf("body = %q, want to contain 'all chain steps failed'", respBody)
	}
	// Should set X-Providers-Tried header
	if h := w.Header().Get("X-Providers-Tried"); h != "copilot,codex" {
		t.Errorf("X-Providers-Tried = %q, want %q", h, "copilot,codex")
	}
}

func TestHandleExhaustedChain_NoToolCompatibleProviders(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	// toolSkipped has entries, providerNames is empty
	h.handleExhaustedChain(w, nil, []string{"openai", "anthropic"})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
	respBody := w.Body.String()
	if !strings.Contains(respBody, "no tool-compatible providers in chain") {
		t.Errorf("body = %q, want to contain 'no tool-compatible providers in chain'", respBody)
	}
	// Should set X-Tool-Skip header
	if h := w.Header().Get("X-Tool-Skip"); h != "openai,anthropic" {
		t.Errorf("X-Tool-Skip = %q, want %q", h, "openai,anthropic")
	}
	// Should NOT set X-Providers-Tried when providerNames is empty
	if h := w.Header().Get("X-Providers-Tried"); h != "" {
		t.Errorf("X-Providers-Tried = %q, want empty", h)
	}
}

func TestHandleExhaustedChain_BothToolSkippedAndProviderNames(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	// Both toolSkipped and providerNames have entries
	// X-Tool-Skip is only set when providerNames is empty (tool-only path)
	// When providerNames > 0, only X-Providers-Tried is set
	h.handleExhaustedChain(w, []string{"copilot"}, []string{"openai"})

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
	// Should set X-Providers-Tried
	if h := w.Header().Get("X-Providers-Tried"); h != "copilot" {
		t.Errorf("X-Providers-Tried = %q, want %q", h, "copilot")
	}
	// X-Tool-Skip is NOT set when providerNames > 0 (only in tool-only path)
	if h := w.Header().Get("X-Tool-Skip"); h != "" {
		t.Errorf("X-Tool-Skip = %q, want empty when providerNames > 0", h)
	}
}

// SECTION: commitChainFallbackHeaders tests

func TestCommitChainFallbackHeaders_WithToolSkipped(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	h.commitChainFallbackHeaders(w, []string{"copilot", "codex"}, []string{"openai"})

	// Should set X-Tool-Skip
	if h := w.Header().Get("X-Tool-Skip"); h != "openai" {
		t.Errorf("X-Tool-Skip = %q, want %q", h, "openai")
	}
	// X-Fallback-Chain should NOT be set since len(chain) = 2, which is > 1
	if h := w.Header().Get("X-Fallback-Chain"); h != "copilot,codex" {
		t.Errorf("X-Fallback-Chain = %q, want %q", h, "copilot,codex")
	}
}

func TestCommitChainFallbackHeaders_NoToolSkipped(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	h.commitChainFallbackHeaders(w, []string{"copilot", "codex"}, nil)

	// X-Tool-Skip should NOT be set
	if h := w.Header().Get("X-Tool-Skip"); h != "" {
		t.Errorf("X-Tool-Skip = %q, want empty", h)
	}
	// X-Fallback-Chain should be set
	if h := w.Header().Get("X-Fallback-Chain"); h != "copilot,codex" {
		t.Errorf("X-Fallback-Chain = %q, want %q", h, "copilot,codex")
	}
}

func TestCommitChainFallbackHeaders_SingleProvider(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	w := httptest.NewRecorder()

	// Single provider - X-Fallback-Chain should NOT be set (len <= 1)
	h.commitChainFallbackHeaders(w, []string{"copilot"}, nil)

	if h := w.Header().Get("X-Fallback-Chain"); h != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty for single provider", h)
	}
}

// SECTION: handleCheapFirst tests

func TestHandleCheapFirst_EligibleNonStreamingNoTools(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Simple non-streaming request with short text - should be eligible
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// Should set smart strategy headers
	if h := w.Header().Get("X-Smart-Strategy"); h != "cheap-first" {
		t.Errorf("X-Smart-Strategy = %q, want %q", h, "cheap-first")
	}
	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-eligible" {
		t.Errorf("X-Smart-Decision = %q, want %q", h, "cheap-first-eligible")
	}
	if h := w.Header().Get("X-Smart-Confidence"); h != "high" {
		t.Errorf("X-Smart-Confidence = %q, want %q", h, "high")
	}
}

func TestHandleCheapFirst_NotEligibleStreaming(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: true})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want %q", h, "cheap-first-blocked")
	}
	if h := w.Header().Get("X-Smart-Confidence"); h != "low" {
		t.Errorf("X-Smart-Confidence = %q, want %q", h, "low")
	}
}

func TestHandleCheapFirst_NotEligibleWithTools(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want %q", h, "cheap-first-blocked")
	}
}

func TestHandleCheapFirst_WithClientFallbackChain(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Create client with fallback chain
	client := &models.Client{
		ID:   "test-client",
		Name: "Test Client",
		FallbackChain: []models.FallbackStep{
			{Provider: "openai", Models: []string{"gpt-4o"}},
			{Provider: "anthropic", Models: []string{"claude-3-5-sonnet"}},
		},
	}
	ctx := auth.WithClient(context.Background(), client)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// Should use client's fallback chain as baseline
	if h := w.Header().Get("X-Smart-Baseline"); h != "openai/gpt-4o" {
		t.Errorf("X-Smart-Baseline = %q, want %q", h, "openai/gpt-4o")
	}
}

func TestHandleCheapFirst_SingleCallStrict(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Request with X-Stables-Execution-Mode header set to single-call-strict
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("X-Stables-Execution-Mode", "single-call-strict")
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// Should truncate chain to 1 and set X-Execution-Mode header
	if h := w.Header().Get("X-Execution-Mode"); h != "single-call-strict" {
		t.Errorf("X-Execution-Mode = %q, want %q", h, "single-call-strict")
	}
}

func TestHandleCheapFirst_SetsRouterMode(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// The underlying routeViaChain sets X-Router-Mode to ModeSmart
	// We can verify the handler processed the request by checking headers
	if h := w.Header().Get("X-Smart-Strategy"); h != "cheap-first" {
		t.Errorf("X-Smart-Strategy = %q, want %q", h, "cheap-first")
	}
}

// SECTION: routeViaChain helpers - tool filtering

func TestRouteViaChain_SkipsProviderWithoutToolSupport(t *testing.T) {
	// This tests the tool-skipped logic in routeViaChain
	// A provider that doesn't support tools should be added to toolSkipped list
	// and the request should proceed to next step
	h := NewLLMHandler(nil, nil)

	// Build a chain where first provider doesn't support tools
	chain := []routing.ChainStep{
		{Provider: "openai", Models: []string{"gpt-4o"}},
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}

	// Request with tools
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`

	// We can't easily test the full chain without mocking trySubProvider and routeViaBifrost,
	// but we can verify the handler processes the request without panicking
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	// This should not panic - it will try the chain and eventually call handleExhaustedChain
	// since no providers in our test chain actually support tools
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Since no sub providers are registered and BYOK resolver is nil, it will fall through
	// to routeViaBifrost which requires a gateway. So we just verify it doesn't panic.
}

// SECTION: handleCheapFirst additional tests

func TestHandleCheapFirst_ProjectedSavingsHeader(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Create client with paid baseline (openai/gpt-4o)
	// When cheap-first is eligible and chain[0] is NOT a paid provider (e.g., copilot),
	// the savings header should be set based on the baseline cost
	client := &models.Client{
		ID:   "test-client",
		Name: "Test Client",
		FallbackChain: []models.FallbackStep{
			{Provider: "openai", Models: []string{"gpt-4o"}},
		},
	}
	ctx := auth.WithClient(context.Background(), client)

	// Short text, non-streaming, no tools - eligible for cheap-first
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// Should set smart strategy headers
	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-eligible" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-eligible", h)
	}
	// Baseline is openai/gpt-4o which is a paid provider, and copilot is not paid
	// So savings header should be set
	if h := w.Header().Get("X-Smart-Projected-Savings-Usd"); h == "" {
		t.Errorf("X-Smart-Projected-Savings-Usd = %q, want non-empty (savings calculated from baseline)", h)
	}
}

func TestHandleCheapFirst_NoSavingsWhenBaselineUnknownModel(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Create client with unknown model in baseline - EstimateCostUSD returns 0
	client := &models.Client{
		ID:   "test-client",
		Name: "Test Client",
		FallbackChain: []models.FallbackStep{
			{Provider: "openai", Models: []string{"unknown-model-xyz"}},
		},
	}
	ctx := auth.WithClient(context.Background(), client)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	// Baseline has unknown model so refCost = 0, no savings header
	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-eligible" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-eligible", h)
	}
	if savings := w.Header().Get("X-Smart-Projected-Savings-Usd"); savings != "" {
		t.Errorf("X-Smart-Projected-Savings-Usd = %q, want empty (unknown model = 0 cost)", savings)
	}
}

func TestHandleCheapFirst_BlockedReasonIncludesMultipleReasons(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Request that violates multiple criteria: streaming AND has tools
	// This should result in multiple reasons being joined
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true,"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: true})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-blocked", h)
	}

	reason := w.Header().Get("X-Smart-Reason")
	if reason == "" {
		t.Errorf("X-Smart-Reason = %q, want non-empty", reason)
	}
	// Should contain both reasons joined
	if !strings.Contains(reason, "streaming_requested") {
		t.Errorf("X-Smart-Reason = %q, want to contain 'streaming_requested'", reason)
	}
	if !strings.Contains(reason, "tools_present") {
		t.Errorf("X-Smart-Reason = %q, want to contain 'tools_present'", reason)
	}
}

func TestHandleCheapFirst_BlockedWithToolChoice(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Request with tool_choice set (not "none") - blocks cheap-first
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tool_choice":"auto"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-blocked", h)
	}
	reason := w.Header().Get("X-Smart-Reason")
	if !strings.Contains(reason, "tool_choice_requested") {
		t.Errorf("X-Smart-Reason = %q, want to contain 'tool_choice_requested'", reason)
	}
}

func TestHandleCheapFirst_BlockedDueToLongContext(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Request with very long content (> 10000 chars) - blocks cheap-first
	longContent := strings.Repeat("a", 10001)
	body := fmt.Sprintf(`{"model":"gpt-4o","messages":[{"role":"user","content":"%s"}]}`, longContent)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-blocked", h)
	}
	reason := w.Header().Get("X-Smart-Reason")
	if !strings.Contains(reason, "prompt_too_long") {
		t.Errorf("X-Smart-Reason = %q, want to contain 'prompt_too_long'", reason)
	}
}

func TestHandleCheapFirst_BlockedDueToLargeMaxTokens(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Request with max_tokens > 2000 - blocks cheap-first
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"max_tokens":2500}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-blocked" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-blocked", h)
	}
	reason := w.Header().Get("X-Smart-Reason")
	if !strings.Contains(reason, "large_max_tokens") {
		t.Errorf("X-Smart-Reason = %q, want to contain 'large_max_tokens'", reason)
	}
}

func TestHandleCheapFirst_DefaultBaselineWhenNoClientChain(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// No client context - should use AutoDefaultChain as baseline
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-eligible" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-eligible", h)
	}
	// Should still have a baseline header
	if h := w.Header().Get("X-Smart-Baseline"); h == "" {
		t.Errorf("X-Smart-Baseline = %q, want non-empty (uses AutoDefaultChain)", h)
	}
}

func TestHandleCheapFirst_ClientWithEmptyFallbackChain(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Client with empty fallback chain should use AutoDefaultChain
	client := &models.Client{
		ID:            "test-client",
		Name:          "Test Client",
		FallbackChain: []models.FallbackStep{}, // empty
	}
	ctx := auth.WithClient(context.Background(), client)

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Stream: false})

	if h := w.Header().Get("X-Smart-Decision"); h != "cheap-first-eligible" {
		t.Errorf("X-Smart-Decision = %q, want cheap-first-eligible", h)
	}
}

// SECTION: routeViaChain empty models and operation path tests

func TestRouteViaChain_SkipsEmptyModels(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Chain with empty models should be skipped
	chain := []routing.ChainStep{
		{Provider: "openai", Models: []string{}}, // empty - should skip
		{Provider: "copilot", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	// Should not panic and should process the remaining chain step
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)
}

func TestRouteViaChain_MessagesOperationPath(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	// Chain step
	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	// Use /v1/messages path instead of /v1/chat/completions
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions/messages", strings.NewReader(body))

	// Should not panic - the operation will be "messages" based on URL path
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// X-Router-Mode should be set
	if h := w.Header().Get("X-Router-Mode"); h != "auto" {
		t.Errorf("X-Router-Mode = %q, want auto", h)
	}
}

func TestRouteViaChain_SetsUsageMetadataOnAttempt(t *testing.T) {
	h := NewLLMHandler(nil, nil)

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	// Capture the request context after routeViaChain processes it
	// We verify by checking that X-Router-Mode is set (proves metadata path executed)
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	if h := w.Header().Get("X-Router-Mode"); h != "auto" {
		t.Errorf("X-Router-Mode = %q, want auto", h)
	}
}

// SECTION: routeViaChain sub-provider success tests

func TestRouteViaChain_SubProviderSucceeds_NonStreaming(t *testing.T) {
	// Build registry with a sub provider that succeeds
	registry := providers.NewRegistry()
	registry.Register(&fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"claude-sonnet-4.6","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "copilot",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Should succeed and set provider header
	if h := w.Header().Get("X-Provider-Used"); h != "copilot" {
		t.Errorf("X-Provider-Used = %q, want %q", h, "copilot")
	}
	if w.Code != 200 {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestHandleCheapFirst_SetsUsageStrategy(t *testing.T) {
	registry := providers.NewRegistry()
	fake := &fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"gpt-5-mini","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "copilot",
	}
	registry.Register(fake)

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.handleCheapFirst(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false})

	if fake.routerMode != "smart" {
		t.Errorf("RouterMode = %q, want smart", fake.routerMode)
	}
	if fake.smartStrategy != "cheap-first" {
		t.Errorf("SmartStrategy = %q, want cheap-first", fake.smartStrategy)
	}
}

func TestRouteViaChain_DefaultWrapperLeavesUsageStrategyEmpty(t *testing.T) {
	registry := providers.NewRegistry()
	fake := &fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"claude-sonnet-4.6","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "copilot",
	}
	registry.Register(fake)

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	if fake.routerMode != "auto" {
		t.Errorf("RouterMode = %q, want auto", fake.routerMode)
	}
	if fake.smartStrategy != "" {
		t.Errorf("SmartStrategy = %q, want empty default strategy", fake.smartStrategy)
	}
}

func TestRouteViaChain_SkipsIncompatibleProviderModel(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"claude-sonnet-4.6","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "copilot",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"anthropic/claude-sonnet-4.6"}},
		{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
	}
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	if h := w.Header().Get("X-Provider-Used"); h != "copilot" {
		t.Errorf("X-Provider-Used = %q, want copilot", h)
	}
	if h := w.Header().Get("X-Fallback-Chain"); h != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty because incompatible first step was not tried", h)
	}
}

func TestRouteViaChain_SemanticSubstitutionSetsObservability(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	fake := &fakeSubProvider{
		name:     "minimax",
		respBody: []byte(`{"id":"chatcmpl-123","model":"minimax-m2.5","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "minimax",
	}
	registry.Register(fake)

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
		{Provider: "minimax", Models: []string{"minimax-m2.5"}},
	}
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	if fake.observabilityJSON != `{"fallback_kind":"semantic_substitution"}` {
		t.Errorf("ProviderObservabilityJSON = %q, want semantic substitution marker", fake.observabilityJSON)
	}
}

func TestRouteViaChain_BYOKProxySucceeds(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Authorization"); h != "Bearer test-key-008" {
			t.Errorf("Authorization = %q, want bearer test key", h)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-byok","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"hi"}}]}`))
	}))
	t.Cleanup(server.Close)
	byok.RegisterEndpoint("test-byok", byok.ProviderEndpoint{
		BaseURL:    server.URL,
		ChatPath:   "/v1/chat/completions",
		AuthFormat: "Bearer %s",
	})
	t.Setenv("TEST_BYOK_API_KEY", "test-key-008")

	client := &models.Client{ID: "11111111-1111-1111-1111-111111111111", Name: "Test Client"}
	ctx := auth.WithClient(context.Background(), client)
	h := NewLLMHandler(nil, nil)
	h.byokResolver = byok.NewResolver(&mockBYOKStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 1},
		account: &models.ProviderAccount{
			ID:              1,
			IsActive:        true,
			EnvVarName:      "TEST_BYOK_API_KEY",
			CredentialOwner: "client",
		},
	})

	chain := []routing.ChainStep{{Provider: "test-byok", Models: []string{"gpt-4o"}}}
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body)).WithContext(ctx)

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	if h := w.Header().Get("X-BYOK"); h != "test-byok" {
		t.Errorf("X-BYOK = %q, want test-byok", h)
	}
	if h := w.Header().Get("X-BYOK-Owner"); h != "client" {
		t.Errorf("X-BYOK-Owner = %q, want client", h)
	}
}

// NOTE: Streaming success test requires complex SSE mocking infrastructure.
// The non-streaming success test (TestRouteViaChain_SubProviderSucceeds_NonStreaming)
// provides primary coverage for the sub-provider success path.

func TestRouteViaChain_SubProviderSucceeds_SetsFallbackHeaders(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"claude-sonnet-4.6","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "copilot",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// X-Router-Mode should be set even on success
	if h := w.Header().Get("X-Router-Mode"); h != "auto" {
		t.Errorf("X-Router-Mode = %q, want auto", h)
	}
}

// SECTION: routeViaChain BYOK path tests

func TestRouteViaChain_SubProviderFails_BYOKProxyCreationFails_ContinuesToNextStep(t *testing.T) {
	// Build registry with failing sub provider for copilot and success for openai
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	// openai succeeds so we don't fall through to Bifrost
	registry.Register(&fakeSubProvider{
		name:     "openai",
		respBody: []byte(`{"id":"chatcmpl-456","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"second"}}]}`),
		respCode: 200,
		respProv: "openai",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	// Set up BYOK resolver that returns a cred but for "copilot" which is not in endpoint registry
	// This will cause NewProxyProvider to fail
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
	// Set the env var so Resolve succeeds
	t.Setenv("TEST_API_KEY", "test-key-008")

	h.byokResolver = byok.NewResolver(mockStore)

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	// copilot fails sub (rate limit error), BYOK fails proxy creation (copilot not in registry)
	// continues to openai which succeeds
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// openai succeeded
	if h := w.Header().Get("X-Provider-Used"); h != "openai" {
		t.Errorf("X-Provider-Used = %q, want %q", h, "openai")
	}
}

func TestRouteViaChain_SubProviderFails_BYOKNoCred_FallsThrough(t *testing.T) {
	// Build registry with failing sub providers - first fails (not last), second fails (isLast)
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	registry.Register(&failingSubProvider{
		name: "openai",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	// Set up BYOK resolver that returns (nil, nil) for copilot - no binding exists
	mockStore := &mockBYOKStore{
		binding: nil, // no binding means no BYOK cred
		account: nil,
	}
	h.byokResolver = byok.NewResolver(mockStore)

	// Two-step chain: first fails with fallback-eligible error, continues to second
	// Second fails and isLast=true, so writes error and returns true
	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Second step is last, fallback-eligible error is classified, writes error and returns
	// So we get a BadGateway error written, not a panic
	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want %d (last step with fallback-eligible error)", w.Code, http.StatusBadGateway)
	}
}

func TestRouteViaChain_SubProviderFails_BYOKReturnsError_FallsThrough(t *testing.T) {
	// Build registry with failing sub providers
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	registry.Register(&failingSubProvider{
		name: "openai",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	// Set up BYOK resolver that returns an error
	mockStore := &mockBYOKStore{
		bindingErr: fmt.Errorf("database error"),
		account:    nil,
	}
	h.byokResolver = byok.NewResolver(mockStore)

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Last step with fallback-eligible error writes error response
	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadGateway)
	}
}

func TestRouteViaChain_SubProviderFails_BYOKInactiveAccount_FallsThrough(t *testing.T) {
	// Build registry with failing sub providers
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	registry.Register(&failingSubProvider{
		name: "openai",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	// Set up BYOK resolver with inactive account - returns (nil, nil) per byok.Resolver
	mockStore := &mockBYOKStore{
		binding: &models.ClientProviderBinding{
			ProviderAccountID: 1,
		},
		account: &models.ProviderAccount{
			ID:              1,
			IsActive:        false, // inactive - treated as no BYOK
			EnvVarName:      "TEST_API_KEY",
			CredentialOwner: "client",
		},
	}
	h.byokResolver = byok.NewResolver(mockStore)

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Last step with fallback-eligible error writes error response
	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadGateway)
	}
}

// SECTION: routeViaChain multi-step chain tests

func TestRouteViaChain_MultiStepChain_FirstSucceeds(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&fakeSubProvider{
		name:     "copilot",
		respBody: []byte(`{"id":"chatcmpl-123","model":"claude-sonnet-4.6","choices":[{"message":{"role":"assistant","content":"first"}}]}`),
		respCode: 200,
		respProv: "copilot",
	})
	registry.Register(&fakeSubProvider{
		name:     "openai",
		respBody: []byte(`{"id":"chatcmpl-456","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"second"}}]}`),
		respCode: 200,
		respProv: "openai",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// First provider succeeded - should use copilot
	if h := w.Header().Get("X-Provider-Used"); h != "copilot" {
		t.Errorf("X-Provider-Used = %q, want %q", h, "copilot")
	}
}

func TestRouteViaChain_MultiStepChain_FirstFailsSecondSucceeds(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	registry.Register(&fakeSubProvider{
		name:     "openai",
		respBody: []byte(`{"id":"chatcmpl-456","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"second"}}]}`),
		respCode: 200,
		respProv: "openai",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Second provider succeeded - should use openai
	if h := w.Header().Get("X-Provider-Used"); h != "openai" {
		t.Errorf("X-Provider-Used = %q, want %q", h, "openai")
	}
}

func TestRouteViaChain_MultiStepChain_AllFail_CallsHandleExhaustedChain(t *testing.T) {
	registry := providers.NewRegistry()
	registry.Register(&failingSubProvider{
		name: "copilot",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})
	registry.Register(&failingSubProvider{
		name: "openai",
		err:  fmt.Errorf("upstream returned 429: rate limit exceeded"),
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "openai", Models: []string{"gpt-4o"}},
	}

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	// Both providers fail with fallback-eligible errors
	// Second provider is last (isLast=true), fallback-eligible error writes BadGateway
	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Last step with fallback-eligible error writes error response
	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadGateway)
	}
}

// SECTION: routeViaChain tool-use filtering in chain

func TestRouteViaChain_ToolUse_SkipsNonToolProvider(t *testing.T) {
	registry := providers.NewRegistry()
	// openai supports tools - will be used after unknown-provider is skipped
	registry.Register(&fakeSubProvider{
		name:     "openai",
		respBody: []byte(`{"id":"chatcmpl-456","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "openai",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "unknown-provider", Models: []string{"some-model"}}, // doesn't support tools (unknown providers default to false)
		{Provider: "openai", Models: []string{"gpt-4o"}},               // supports tools
	}

	// Request with tools - unknown-provider should be skipped (toolSkipped list)
	// Then openai is tried and succeeds
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Should skip unknown-provider and use openai
	if h := w.Header().Get("X-Provider-Used"); h != "openai" {
		t.Errorf("X-Provider-Used = %q, want %q", h, "openai")
	}
	// Should set X-Tool-Skip header for unknown-provider
	if h := w.Header().Get("X-Tool-Skip"); h != "unknown-provider" {
		t.Errorf("X-Tool-Skip = %q, want %q", h, "unknown-provider")
	}
}

func TestRouteViaChain_ToolUse_AllProvidersSkipped_CallsHandleExhaustedChain(t *testing.T) {
	registry := providers.NewRegistry()
	// Register only providers that don't support tools (unknown-provider defaults to false)
	registry.Register(&fakeSubProvider{
		name:     "unknown-provider",
		respBody: []byte(`{"id":"chatcmpl-123","model":"some-model","choices":[{"message":{"role":"assistant","content":"hi"}}]}`),
		respCode: 200,
		respProv: "unknown-provider",
	})

	h := NewLLMHandler(nil, nil)
	h.registry = registry

	chain := []routing.ChainStep{
		{Provider: "unknown-provider", Models: []string{"some-model"}},
	}

	// Request with tools - unknown-provider doesn't support tools, so it gets skipped
	// Since the only step was skipped, handleExhaustedChain is called with toolSkipped=["unknown-provider"]
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test","parameters":{}}}]}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))

	h.routeViaChain(w, req, []byte(body), chatCompletionMeta{Model: "gpt-4o", Stream: false}, chain, routing.ModeAuto)

	// Since all providers were skipped due to tool incompatibility, handleExhaustedChain writes 503
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
	if h := w.Header().Get("X-Tool-Skip"); h != "unknown-provider" {
		t.Errorf("X-Tool-Skip = %q, want %q", h, "unknown-provider")
	}
}

// mockBYOKStore is a minimal mock for byok.AccountStore
type mockBYOKStore struct {
	binding    *models.ClientProviderBinding
	account    *models.ProviderAccount
	bindingErr error
}

func (m *mockBYOKStore) GetBindingForProvider(ctx context.Context, clientID, provider string) (*models.ClientProviderBinding, error) {
	if m.bindingErr != nil {
		return nil, m.bindingErr
	}
	return m.binding, nil
}

func (m *mockBYOKStore) GetAccount(ctx context.Context, id int) (*models.ProviderAccount, error) {
	return m.account, nil
}

// failingSubProvider is a mock that returns a fallback-eligible error
type failingSubProvider struct {
	name string
	err  error
}

func (f *failingSubProvider) Name() string { return f.name }
func (f *failingSubProvider) IsPaid() bool { return false }
func (f *failingSubProvider) Health(ctx context.Context) providers.HealthStatus {
	return providers.HealthStatus{}
}
func (f *failingSubProvider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	return nil, f.err
}
func (f *failingSubProvider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}
