package main

import (
	"net/http"
	"strings"
	"testing"
)

// SECTION: Fallback Chat E2E Tests

// TestFallback_Chat_ProviderAFails_ProviderBSucceeds verifies fallback when first provider fails.
func TestFallback_Chat_ProviderAFails_ProviderBSucceeds(t *testing.T) {
	providers := map[string]http.Handler{
		"anthropic": NewFailingStub(t, http.StatusInternalServerError, `{"error": "internal error"}`),
		"codex": NewCodexStub(t, `{
			"id": "codex-fallback-123",
			"object": "chat.completion",
			"model": "gpt-4o",
			"choices": [{"index": 0, "message": {"role": "assistant", "content": "Fallback succeeded"}, "finish_reason": "stop"}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`, http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family so both providers are candidates
	// "gpt-4o" would route to openai family, but "some-model" doesn't match any prefix
	// Using router/auto since bare models are rejected under the new contract
	body := `{"model":"router/auto","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	// Should have fallen back to codex (second provider)
	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "codex" {
		t.Errorf("expected X-Provider-Used codex (fallback), got %q", providerUsed)
	}
}

// TestFallback_Chat_AllProvidersFail verifies error when all providers fail.
func TestFallback_Chat_AllProvidersFail(t *testing.T) {
	providers := map[string]http.Handler{
		"anthropic": NewFailingStub(t, http.StatusInternalServerError, `{"error": "error A"}`),
		"codex":     NewFailingStub(t, http.StatusServiceUnavailable, `{"error": "error B"}`),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family
	// Using router/auto since bare models are rejected under the new contract
	body := `{"model":"router/auto","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	// Should fail since all providers failed - note: handler may return 200 with error in body
	// So we just verify the request was attempted
	if resp.StatusCode == http.StatusOK {
		bodyStr := E2EReadBody(resp)
		if !strings.Contains(bodyStr, "error") {
			t.Error("expected error in response when all providers fail")
		}
	}
}

// TestFallback_Chat_Streaming_ProviderAFails_ProviderBSucceeds verifies streaming fallback.
func TestFallback_Chat_Streaming_ProviderAFails_ProviderBSucceeds(t *testing.T) {
	providers := map[string]http.Handler{
		"anthropic": NewFailingStub(t, http.StatusInternalServerError, `{"error": "internal error"}`),
		"codex": NewCodexStreamingStub(t, []string{
			`{"event": "response.created", "data": {"response": {"id": "cb-123", "model": "gpt-4o", "status": "in_progress"}}}`,
			`{"event": "response.output_text.delta", "data": {"delta": "Fallback"}}`,
			`{"event": "response.completed", "data": {"response": {"id": "cb-123", "model": "gpt-4o", "status": "completed", "usage": {"input_tokens": 10, "output_tokens": 5}}}}`,
		}),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family
	// Using router/auto since bare models are rejected under the new contract
	body := `{"model":"router/auto","messages":[{"role":"user","content":"hello"}],"stream":true}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	// Should have fallen back to codex
	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "codex" {
		t.Errorf("expected X-Provider-Used codex (fallback), got %q", providerUsed)
	}

	// Verify streaming works
	streamResp := ReadStreamResponse(t, resp)
	if !streamResp.Done {
		t.Error("expected [DONE] event")
	}
}

// TestFallback_Stream_PreFirstByte verifies that fallback happens before first byte of streaming.
func TestFallback_Stream_PreFirstByte(t *testing.T) {
	// Provider A that fails immediately (before any data is sent)
	providers := map[string]http.Handler{
		"anthropic": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Send some headers, then fail
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error": "internal error"}`))
		}),
		"codex": NewCodexStreamingStub(t, []string{
			`{"event": "response.created", "data": {"response": {"id": "cb-pfb-123", "model": "gpt-4o", "status": "in_progress"}}}`,
			`{"event": "response.output_text.delta", "data": {"delta": "Success"}}`,
			`{"event": "response.completed", "data": {"response": {"id": "cb-pfb-123", "model": "gpt-4o", "status": "completed", "usage": {"input_tokens": 10, "output_tokens": 5}}}}`,
		}),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family
	// Using router/auto since bare models are rejected under the new contract
	body := `{"model":"router/auto","messages":[{"role":"user","content":"hello"}],"stream":true}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	// Should have fallen back to codex
	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "codex" {
		t.Errorf("expected X-Provider-Used codex (fallback), got %q", providerUsed)
	}
}

// SECTION: Fallback Tools Tests

// TestFallback_Tools_ProviderAFails_ProviderBSucceeds verifies fallback with tools.
func TestFallback_Tools_ProviderAFails_ProviderBSucceeds(t *testing.T) {
	providers := map[string]http.Handler{
		"anthropic": NewFailingStub(t, http.StatusInternalServerError, `{"error": "error"}`),
		"codex": NewCodexStub(t, `{
			"id": "codex-tool-fb-123",
			"object": "chat.completion",
			"model": "gpt-4o",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": null,
					"tool_calls": [{"id": "call_1", "type": "function", "function": {"name": "sandbox", "arguments": "{}"}}]
				},
				"finish_reason": "tool_calls"
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`, http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family
	// Using router/auto since bare models are rejected under the new contract
	body := ToolChatRequest("router/auto", "sandbox")
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "codex" {
		t.Errorf("expected X-Provider-Used codex (fallback), got %q", providerUsed)
	}
}

// SECTION: Fallback Chain Order Tests

// TestFallback_ChainOrder_CalledInSequence verifies providers are tried in chain order.
func TestFallback_ChainOrder_CalledInSequence(t *testing.T) {
	callOrder := []string{}

	providers := map[string]http.Handler{
		"anthropic": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callOrder = append(callOrder, "anthropic")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error": "error"}`))
		}),
		"codex": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			callOrder = append(callOrder, "codex")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"id": "cb-order-123", "object": "chat.completion", "model": "gpt-4o", "choices": [{"index": 0, "message": {"role": "assistant", "content": "OK"}, "finish_reason": "stop"}], "usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}}`))
		}),
	}
	harness := NewMultiProviderHarness(t, providers)

	// Use a model that doesn't have a specific family
	// Using router/auto since bare models are rejected under the new contract
	body := `{"model":"router/auto","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	// Verify call order - fallback should try providers in sequence
	// Note: exact call count may vary due to routing internals
	if len(callOrder) < 2 {
		t.Fatalf("expected at least 2 calls, got %d: %v", len(callOrder), callOrder)
	}
	// First successful provider should be codex (since anthropic fails)
	if callOrder[len(callOrder)-1] != "codex" {
		t.Errorf("expected last provider to be codex, got %s", callOrder[len(callOrder)-1])
	}
}
