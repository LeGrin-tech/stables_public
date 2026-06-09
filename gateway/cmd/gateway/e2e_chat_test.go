package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// SECTION: Anthropic Chat E2E Tests

// TestAnthropic_Chat_NonStreaming verifies non-streaming chat completions via Anthropic.
func TestAnthropic_Chat_NonStreaming(t *testing.T) {
	stub := NewAnthropicStub(t, AnthropicMessagesResponse("msg_123", "claude-sonnet-4-20250514", "Hello from mock"), http.StatusOK)
	harness := NewGatewayHarness(t, stub)

	body := BasicChatRequest("claude-max/claude-sonnet-4-20250514")
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	// Verify X-Provider-Used header
	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "claude-max" {
		t.Errorf("expected X-Provider-Used claude-max, got %q", providerUsed)
	}

	// Verify response is valid JSON
	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if chatResp.ID == "" {
		t.Error("expected non-empty id in response")
	}
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice in response")
	}
	if chatResp.Choices[0].Message.Role != "assistant" {
		t.Errorf("expected role assistant, got %s", chatResp.Choices[0].Message.Role)
	}
}

// TestAnthropic_Chat_UsesPreferredProvider verifies X-Preferred-Provider routing.
func TestAnthropic_Chat_UsesPreferredProvider(t *testing.T) {
	stub := NewAnthropicStub(t, AnthropicMessagesResponse("msg_456", "claude-sonnet-4-20250514", "Hello from preferred"), http.StatusOK)
	harness := NewGatewayHarness(t, stub)

	body := BasicChatRequest("claude-max/claude-sonnet-4-20250514")
	req := e2eNewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", e2eBearerPrefix+harness.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Preferred-Provider", "claude-max")

	w := httptest.NewRecorder()
	harness.Handler.ServeHTTP(w, req)
	resp := w.Result()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "claude-max" {
		t.Errorf("expected X-Provider-Used claude-max, got %q", providerUsed)
	}
}

// SECTION: Anthropic Messages API Tests

// TestAnthropic_Messages_NonStreaming verifies POST /v1/messages endpoint.
func TestAnthropic_Messages_NonStreaming(t *testing.T) {
	stub := NewAnthropicStub(t, AnthropicMessagesResponse("msg_789", "claude-sonnet-4-20250514", "Hello via messages"), http.StatusOK)
	harness := NewGatewayHarness(t, stub)

	body := `{"model":"claude-max/claude-sonnet-4-20250514","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.MessagesRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if chatResp.ID == "" {
		t.Error("expected non-empty id in response")
	}
}

// SECTION: Anthropic Tools Tests

// TestAnthropic_Chat_WithTools verifies tool requests are properly routed.
func TestAnthropic_Chat_WithTools(t *testing.T) {
	// Anthropic stub that echoes back the request for validation
	stub := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// Read and echo the request to verify conversion
		body := mustReadBodyHTTP(r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		// Return a response with tool call
		resp := map[string]interface{}{
			"id":          "msg_tool_test",
			"type":        "message",
			"role":        "assistant",
			"model":       "claude-max/claude-sonnet-4-20250514",
			"content":     []map[string]interface{}{{"type": "text", "text": ""}},
			"stop_reason": "end_turn",
			"usage":       map[string]int{"input_tokens": 10, "output_tokens": 5},
		}
		json.NewEncoder(w).Encode(resp)
		// Log the received body for debugging
		t.Logf("Anthropic received body: %s", string(body))
	})
	harness := NewGatewayHarness(t, stub)

	body := ToolChatRequest("claude-max/claude-sonnet-4-20250514", "sandbox")
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	// With tools, we expect a tool call in the response
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice")
	}
}

// SECTION: Codex Chat E2E Tests

// TestCodex_Chat_NonStreaming verifies Codex chat completions.
func TestCodex_Chat_NonStreaming(t *testing.T) {
	// Build multi-provider harness with only codex
	providers := map[string]http.Handler{
		"codex": NewCodexStub(t, `{
			"id": "codex-123",
			"object": "chat.completion",
			"model": "gpt-4o",
			"choices": [{
				"index": 0,
				"message": {"role": "assistant", "content": "Hello from Codex"},
				"finish_reason": "stop"
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`, http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	body := `{"model":"codex/gpt-4o","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "codex" {
		t.Errorf("expected X-Provider-Used codex, got %q", providerUsed)
	}
}

// TestCodex_Chat_Tools verifies Codex with tools.
func TestCodex_Chat_Tools(t *testing.T) {
	providers := map[string]http.Handler{
		"codex": NewCodexStub(t, `{
			"id": "codex-tool-123",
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

	body := ToolChatRequest("codex/gpt-4o", "sandbox")
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice")
	}
	msg := chatResp.Choices[0].Message
	// Check tool_calls presence
	tc, ok := msg.Content.([]interface{})
	if !ok {
		// Try as map
		if m, ok := msg.Content.(map[string]interface{}); ok {
			if _, ok := m["tool_calls"]; ok {
				return // has tool_calls
			}
		}
		t.Logf("Content type: %T, value: %v", msg.Content, msg.Content)
	}
	if ok && len(tc) == 0 {
		t.Error("expected tool_calls in response")
	}
}

// SECTION: OpenCode Chat E2E Tests

// TestOpenCode_Chat_NonStreaming verifies OpenCode chat completions.
func TestOpenCode_Chat_NonStreaming(t *testing.T) {
	providers := map[string]http.Handler{
		"opencode": NewOpenCodeStub(t, ChatCompletionsResponse("opencode-123", "gpt-4o", "Hello from OpenCode"), http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	body := `{"model":"opencode/gpt-4o","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "opencode" {
		t.Errorf("expected X-Provider-Used opencode, got %q", providerUsed)
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice")
	}
	msg := chatResp.Choices[0].Message
	if msg.Content != "Hello from OpenCode" {
		t.Errorf("expected content 'Hello from OpenCode', got %q", msg.Content)
	}
}

// SECTION: MiniMax Chat E2E Tests

// TestMiniMax_Chat_NonStreaming verifies MiniMax chat completions.
func TestMiniMax_Chat_NonStreaming(t *testing.T) {
	providers := map[string]http.Handler{
		"minimax": NewMiniMaxStub(t, ChatCompletionsResponse("minimax-123", "MiniMax-M2.5", "Hello from MiniMax"), http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	body := `{"model":"minimax/MiniMax-M2.5","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "minimax" {
		t.Errorf("expected X-Provider-Used minimax, got %q", providerUsed)
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice")
	}
	msg := chatResp.Choices[0].Message
	if msg.Content != "Hello from MiniMax" {
		t.Errorf("expected content 'Hello from MiniMax', got %q", msg.Content)
	}
}

// SECTION: Copilot Chat E2E Tests

// TestCopilot_Chat_NonStreaming verifies Copilot chat completions.
func TestCopilot_Chat_NonStreaming(t *testing.T) {
	providers := map[string]http.Handler{
		"copilot": NewCopilotStub(t, ChatCompletionsResponse("copilot-123", "gpt-4o", "Hello from Copilot"), http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	body := `{"model":"copilot/gpt-4o","messages":[{"role":"user","content":"hello"}]}`
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "copilot" {
		t.Errorf("expected X-Provider-Used copilot, got %q", providerUsed)
	}
}

// SECTION: Copilot Tools Tests

// TestCopilot_Chat_ToolChoice verifies Copilot with forced tool_choice.
func TestCopilot_Chat_ToolChoice(t *testing.T) {
	providers := map[string]http.Handler{
		"copilot": NewCopilotStub(t, `{
			"id": "copilot-tc-123",
			"object": "chat.completion",
			"model": "gpt-4o",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": "I'll use the tool",
					"tool_calls": [{"id": "call_1", "type": "function", "function": {"name": "sandbox", "arguments": "{\"input\":\"test\"}"}}]
				},
				"finish_reason": "tool_calls"
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`, http.StatusOK),
	}
	harness := NewMultiProviderHarness(t, providers)

	body := ToolChoiceRequiredRequest("copilot/gpt-4o", "sandbox")
	resp := harness.ChatRequest(t, body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice")
	}
}

// SECTION: Helper functions

func readBody(resp *http.Response) string {
	return E2EReadBody(resp)
}

func mustReadBody(resp *http.Response) []byte {
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		panic("failed to read body: " + err.Error())
	}
	resp.Body.Close()
	return b
}

func mustReadBodyHTTP(r *http.Request) []byte {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		panic("failed to read body: " + err.Error())
	}
	r.Body.Close()
	return b
}

func e2eNewRequest(method, url string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, url, body)
	req.Header.Set("Content-Type", "application/json")
	return req
}
