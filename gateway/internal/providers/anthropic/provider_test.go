package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// Test 1: native /v1/messages request shape — requests go to /v1/messages, not /v1/chat/completions
func TestProvider_UsesMessagesPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	_, err := p.Execute(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/messages" {
		t.Errorf("expected /v1/messages, got %s", gotPath)
	}
}

// Test 2: header preservation — anthropic-version and anthropic-beta forwarded
func TestProvider_PreservesAnthropicHeaders(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL, AnthropicVersion: "2023-06-01"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if gotHeaders.Get("Anthropic-Version") != "2023-06-01" {
		t.Errorf("expected anthropic-version=2023-06-01, got %s", gotHeaders.Get("Anthropic-Version"))
	}
	if gotHeaders.Get("Content-Type") != "application/json" {
		t.Errorf("expected content-type=application/json, got %s", gotHeaders.Get("Content-Type"))
	}
}

// Test 2b: anthropic-beta header forwarded when present in request body
func TestProvider_ForwardsAnthropicBeta(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL, AnthropicVersion: "2023-06-01"})
	ctx := WithAnthropicBeta(context.Background(), "prompt-caching-2024-07-31")
	_, err := p.Execute(ctx, []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if gotHeaders.Get("Anthropic-Beta") != "prompt-caching-2024-07-31" {
		t.Errorf("expected anthropic-beta header, got %s", gotHeaders.Get("Anthropic-Beta"))
	}
}

// Test 3: OpenAI-normalized response format — Anthropic response is converted to OpenAI Chat Completions format
// with tool_calls where applicable; thinking blocks are omitted (not part of OpenAI spec)
func TestProvider_OpenAIResponseFormat(t *testing.T) {
	respJSON := `{
		"id":"msg_01","type":"message","role":"assistant",
		"content":[
			{"type":"thinking","thinking":"let me think..."},
			{"type":"text","text":"The answer is 42"},
			{"type":"tool_use","id":"toolu_01","name":"calculator","input":{"expr":"6*7"}}
		],
		"model":"claude-sonnet-4-20250514","stop_reason":"tool_use",
		"usage":{"input_tokens":10,"output_tokens":50}
	}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, respJSON)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	resp, err := p.Execute(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	// Parse response and verify OpenAI-normalized shape
	var chatResp map[string]interface{}
	if err := json.Unmarshal(resp.Body, &chatResp); err != nil {
		t.Fatal(err)
	}

	// Verify top-level OpenAI fields
	if _, ok := chatResp["id"]; !ok {
		t.Fatal("missing id field")
	}
	if _, ok := chatResp["object"]; !ok {
		t.Fatal("missing object field")
	}
	if chatResp["object"] != "chat.completion" {
		t.Errorf("expected object=chat.completion, got %s", chatResp["object"])
	}

	// Verify choices array
	choices, ok := chatResp["choices"].([]interface{})
	if !ok {
		t.Fatal("choices not an array")
	}
	if len(choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(choices))
	}

	// Verify message with tool_calls (thinking block is omitted)
	choice := choices[0].(map[string]interface{})
	message := choice["message"].(map[string]interface{})
	if message["role"] != "assistant" {
		t.Errorf("expected role=assistant, got %s", message["role"])
	}

	// Verify tool_calls are present (tool_use converted to tool_calls)
	toolCalls, ok := message["tool_calls"].([]interface{})
	if !ok {
		t.Fatal("tool_calls not present in message")
	}
	if len(toolCalls) != 1 {
		t.Fatalf("expected 1 tool_call, got %d", len(toolCalls))
	}

	// Verify tool_call structure
	tc := toolCalls[0].(map[string]interface{})
	if tc["type"] != "function" {
		t.Errorf("expected type=function, got %s", tc["type"])
	}
	fn := tc["function"].(map[string]interface{})
	if fn["name"] != "calculator" {
		t.Errorf("expected name=calculator, got %s", fn["name"])
	}
	if fn["arguments"] != `{"expr":"6*7"}` {
		t.Errorf("expected arguments={\"expr\":\"6*7\"}, got %s", fn["arguments"])
	}

	// Verify finish_reason reflects tool_use
	if choice["finish_reason"] != "tool_calls" {
		t.Errorf("expected finish_reason=tool_calls, got %s", choice["finish_reason"])
	}

	// Verify text content preserved
	if message["content"] != "The answer is 42" {
		t.Errorf("expected content='The answer is 42', got %s", message["content"])
	}
}

// Test 4: tool loop — tool_use and tool_result round-trip preserved
func TestProvider_ToolLoopPreservation(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_02","type":"message","role":"assistant","content":[{"type":"text","text":"done"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":20,"output_tokens":5}}`)
	}))
	defer srv.Close()

	// Request with tool_result (follow-up after tool_use)
	reqBody := `{
		"model":"claude-sonnet-4-20250514","max_tokens":100,
		"messages":[
			{"role":"user","content":"what is 6*7?"},
			{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"calc","input":{"expr":"6*7"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"42"}]}
		]
	}`

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	_, err := p.Execute(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}

	// Verify the tool_result was forwarded as-is (no transformation)
	var sent map[string]interface{}
	if err := json.Unmarshal(gotBody, &sent); err != nil {
		t.Fatal(err)
	}
	msgs := sent["messages"].([]interface{})
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages forwarded, got %d", len(msgs))
	}
	// Third message should have tool_result content block
	lastMsg := msgs[2].(map[string]interface{})
	lastContent := lastMsg["content"].([]interface{})
	toolResult := lastContent[0].(map[string]interface{})
	if toolResult["type"] != "tool_result" {
		t.Errorf("expected tool_result block, got %s", toolResult["type"])
	}
	if toolResult["tool_use_id"] != "toolu_01" {
		t.Errorf("expected tool_use_id=toolu_01, got %v", toolResult["tool_use_id"])
	}
}

// Test 5: tool_choice: none preserved
func TestProvider_ToolChoiceNonePreserved(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer srv.Close()

	reqBody := `{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"tool_choice":{"type":"none"}}`
	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	_, err := p.Execute(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}

	var sent map[string]interface{}
	if err := json.Unmarshal(gotBody, &sent); err != nil {
		t.Fatal(err)
	}
	tc, ok := sent["tool_choice"].(map[string]interface{})
	if !ok {
		t.Fatal("tool_choice not preserved in forwarded request")
	}
	if tc["type"] != "none" {
		t.Errorf("expected tool_choice.type=none, got %v", tc["type"])
	}
}

// Test 6: no implicit paid fallback — IsPaid always false
func TestProvider_IsPaidFalse(t *testing.T) {
	p := New(Config{Name: "anthropic-sub", SidecarURL: "http://localhost:1"})
	if p.IsPaid() {
		t.Error("subscription provider must not be paid")
	}
}

// Test 7: streaming uses /v1/messages path
func TestProvider_StreamUsesMessagesPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_01\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-sonnet-4-20250514\"}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if gotPath != "/v1/messages" {
		t.Errorf("expected /v1/messages for streaming, got %s", gotPath)
	}
}

// Test 8: health check
func TestProvider_Health_Healthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"status":"ok"}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %s", h.Status)
	}
	if h.AuthState != "ok" {
		t.Errorf("expected auth_state=ok, got %s", h.AuthState)
	}
}

// Test 9: health classifies auth errors
func TestProvider_Health_AuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	p := New(Config{Name: "anthropic-sub", SidecarURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "auth_expired" {
		t.Errorf("expected auth_expired, got %s", h.Status)
	}
	if h.AuthState != "expired" {
		t.Errorf("expected auth_state=expired, got %s", h.AuthState)
	}
}

// Test 10: Name returns configured name
func TestProvider_Name(t *testing.T) {
	p := New(Config{Name: "claude-max"})
	if p.Name() != "claude-max" {
		t.Errorf("expected claude-max, got %s", p.Name())
	}
}

// Test 11: X-Request-ID propagated to upstream when present in context
func TestProvider_PropagatesRequestID(t *testing.T) {
	var gotRequestID string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRequestID = r.Header.Get("X-Request-ID")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "claude-max", SidecarURL: srv.URL})
	ctx := providers.WithRequestID(context.Background(), "req_abc123")
	_, err := p.Execute(ctx, []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotRequestID != "req_abc123" {
		t.Errorf("expected X-Request-ID=req_abc123, got %q", gotRequestID)
	}
}

// Test 12: No X-Request-ID header when not in context
func TestProvider_NoRequestIDWithoutContext(t *testing.T) {
	var hasRequestID bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hasRequestID = r.Header.Get("X-Request-ID") != ""
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "claude-max", SidecarURL: srv.URL})
	_, err := p.Execute(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if hasRequestID {
		t.Error("expected no X-Request-ID header when not in context")
	}
}

// Test 13: Response includes upstream headers for observability
func TestProvider_ResponseIncludesHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.42")
		w.Header().Set("Anthropic-Ratelimit-Unified-Overage-Utilization", "0.01")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"claude-sonnet-4-20250514","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "claude-max", SidecarURL: srv.URL})
	resp, err := p.Execute(context.Background(), []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Headers == nil {
		t.Fatal("expected response to include headers")
	}
	if v := resp.Headers.Get("Anthropic-Ratelimit-Unified-5h-Utilization"); v != "0.42" {
		t.Errorf("5h utilization = %q, want 0.42", v)
	}
	if v := resp.Headers.Get("Anthropic-Ratelimit-Unified-Overage-Utilization"); v != "0.01" {
		t.Errorf("overage = %q, want 0.01", v)
	}
}
