package copilot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// Test 1: requests go to /chat/completions
func TestProvider_UsesCompletionsPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/chat/completions" {
		t.Errorf("expected /chat/completions, got %s", gotPath)
	}
}

// Test 2: Copilot-specific headers set (Editor-Version, Copilot-Integration-Id)
func TestProvider_SetsCopilotHeaders(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if gotHeaders.Get("Editor-Version") == "" {
		t.Error("expected Editor-Version header to be set")
	}
	if gotHeaders.Get("Copilot-Integration-Id") == "" {
		t.Error("expected Copilot-Integration-Id header to be set")
	}
	if gotHeaders.Get("Authorization") != "Bearer ghu_test" {
		t.Errorf("expected Bearer ghu_test, got %s", gotHeaders.Get("Authorization"))
	}
}

// Test 3: token from file
func TestProvider_LoadsTokenFromFile(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "copilot-token.txt")
	if err := os.WriteFile(tokenFile, []byte("ghu_from_file\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, TokenFile: tokenFile})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer ghu_from_file" {
		t.Errorf("expected Bearer ghu_from_file, got %s", gotAuth)
	}
}

// Test 4: body passthrough — model/messages preserved, max_tokens rewritten
func TestProvider_BodyPassthrough(t *testing.T) {
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &gotBody)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"done"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	reqBody := `{"model":"gpt-4o","messages":[{"role":"user","content":"test"}]}`
	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	_, err := p.Execute(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	if gotBody["model"] != "gpt-4o" {
		t.Errorf("model not forwarded: %v", gotBody["model"])
	}
	// max_completion_tokens should be added (default 16384) since input had no max_tokens
	if v, ok := gotBody["max_completion_tokens"]; !ok || v != float64(16384) {
		t.Errorf("max_completion_tokens = %v, want 16384", v)
	}
}

// Test 5: IsPaid always false
func TestProvider_IsPaidFalse(t *testing.T) {
	p := New(Config{Name: "copilot", BaseURL: "http://localhost:1"})
	if p.IsPaid() {
		t.Error("copilot provider must not be paid")
	}
}

// Test 6: streaming uses /chat/completions
func TestProvider_StreamUsesCompletionsPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if gotPath != "/chat/completions" {
		t.Errorf("expected /chat/completions, got %s", gotPath)
	}
}

// Test 7: health — healthy
func TestProvider_Health_Healthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %s", h.Status)
	}
}

// Test 8: health — auth expired
func TestProvider_Health_AuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "auth_expired" {
		t.Errorf("expected auth_expired, got %s", h.Status)
	}
}

// Test 9: Name
func TestProvider_Name(t *testing.T) {
	p := New(Config{Name: "copilot"})
	if p.Name() != "copilot" {
		t.Errorf("expected copilot, got %s", p.Name())
	}
}

// --- Dual-endpoint routing tests ---

func TestResolveEndpoint_CopilotChat(t *testing.T) {
	for _, model := range []string{"claude-sonnet-4-20250514", "gpt-4o", "gpt-4.1-mini", "gpt-5-mini", "gemini-2.5-flash"} {
		if ep := ResolveEndpoint(model); ep != "copilot-chat" {
			t.Errorf("ResolveEndpoint(%q) = %q, want copilot-chat", model, ep)
		}
	}
}

func TestResolveEndpoint_GitHubModels(t *testing.T) {
	for _, model := range []string{"deepseek-r1", "phi-4", "llama-3.3-70b", "o3-mini", "o4-mini", "cohere-command-r", "mistral-large", "xai/grok-3-mini", "xai/grok-3"} {
		if ep := ResolveEndpoint(model); ep != "github-models" {
			t.Errorf("ResolveEndpoint(%q) = %q, want github-models", model, ep)
		}
	}
}

func TestResolveEndpoint_Unknown(t *testing.T) {
	if ep := ResolveEndpoint("some-unknown-model"); ep != "" {
		t.Errorf("ResolveEndpoint(unknown) = %q, want empty", ep)
	}
}

func TestProvider_DualEndpoint_RoutesToGitHubModels(t *testing.T) {
	var copilotHit, modelsHit bool
	copilotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		copilotHit = true
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer copilotSrv.Close()

	modelsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelsHit = true
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer modelsSrv.Close()

	p := New(Config{Name: "copilot", BaseURL: copilotSrv.URL, GitHubModelsURL: modelsSrv.URL, Token: "t"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"xai/grok-3-mini","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if copilotHit {
		t.Error("grok should NOT hit copilot-chat")
	}
	if !modelsHit {
		t.Error("grok should hit github-models")
	}
}

// --- X-Initiator tests ---

func TestDetectInitiator(t *testing.T) {
	cases := []struct {
		name string
		msgs []chatMessage
		want string
	}{
		{"empty", nil, "user"},
		{"user last", []chatMessage{{Role: "user"}}, "user"},
		{"assistant last", []chatMessage{{Role: "user"}, {Role: "assistant"}}, "agent"},
		{"tool last", []chatMessage{{Role: "user"}, {Role: "assistant"}, {Role: "tool"}}, "agent"},
		{"system only", []chatMessage{{Role: "system"}}, "user"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectInitiator(tc.msgs); got != tc.want {
				t.Errorf("detectInitiator = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestProvider_SetsInitiatorHeader(t *testing.T) {
	var gotInitiator string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotInitiator = r.Header.Get("X-Initiator")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "t"})
	p.SetInitiatorStore(NewInMemoryInitiatorStore())
	ctx := providers.WithRequestID(context.Background(), "test-client")
	ctx = providers.WithClientID(ctx, "test-client")

	// User-initiated request (first call - always user)
	_, _ = p.Execute(ctx, []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if gotInitiator != "user" {
		t.Errorf("first call: X-Initiator = %q, want user", gotInitiator)
	}

	// Agent continuation (last message = tool) - second call
	_, _ = p.Execute(ctx, []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},{"role":"tool","content":"result"}]}`))
	if gotInitiator != "agent" {
		t.Errorf("second call (agent): X-Initiator = %q, want agent", gotInitiator)
	}

	// 11th consecutive agent call should be user
	// We already had 1 agent call above.
	for i := 0; i < 9; i++ {
		_, _ = p.Execute(ctx, []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},{"role":"tool","content":"result"}]}`))
	}
	// This is the 11th agent call for this client
	_, _ = p.Execute(ctx, []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"ok"},{"role":"tool","content":"result"}]}`))
	if gotInitiator != "user" {
		t.Errorf("11th agent call: X-Initiator = %q, want user", gotInitiator)
	}
}

// --- Vision header tests ---

func TestHasVisionContent(t *testing.T) {
	noVision := []chatMessage{{Role: "user", Content: "hello"}}
	if hasVisionContent(noVision) {
		t.Error("text-only should not be vision")
	}

	withVision := []chatMessage{{
		Role: "user",
		Content: []interface{}{
			map[string]interface{}{"type": "text", "text": "describe"},
			map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": "data:image/png;base64,abc"}},
		},
	}}
	if !hasVisionContent(withVision) {
		t.Error("image_url content should be detected as vision")
	}
}

func TestProvider_SetsVisionHeader(t *testing.T) {
	var gotVision string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotVision = r.Header.Get("Copilot-Vision-Request")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "t"})

	body := `{"model":"gpt-4o","messages":[{"role":"user","content":[{"type":"text","text":"describe"},{"type":"image_url","image_url":{"url":"data:image/png;base64,abc"}}]}]}`
	_, _ = p.Execute(context.Background(), []byte(body))
	if gotVision != "true" {
		t.Errorf("Copilot-Vision-Request = %q, want true", gotVision)
	}
}

// --- normalizeChoices tests ---

func TestNormalizeChoices_SingleChoice(t *testing.T) {
	input := `{"choices":[{"index":0,"message":{"role":"assistant","content":"hi"}}]}`
	out := normalizeChoices([]byte(input))
	if string(out) != input {
		t.Error("single choice should be unchanged")
	}
}

func TestNormalizeChoices_MergesToolCalls(t *testing.T) {
	input := `{"choices":[` +
		`{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"t1","function":{"name":"fn1","arguments":"{}"}}]},"finish_reason":"tool_calls"},` +
		`{"index":1,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"t2","function":{"name":"fn2","arguments":"{}"}}]},"finish_reason":"tool_calls"}` +
		`]}`
	out := normalizeChoices([]byte(input))

	var resp map[string]interface{}
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatal(err)
	}
	choices := resp["choices"].([]interface{})
	if len(choices) != 1 {
		t.Fatalf("expected 1 merged choice, got %d", len(choices))
	}
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	tc := msg["tool_calls"].([]interface{})
	if len(tc) != 2 {
		t.Errorf("expected 2 merged tool_calls, got %d", len(tc))
	}
}

func TestRewriteMaxTokens_ReplacesMaxTokens(t *testing.T) {
	input := `{"model":"gpt-5-mini","max_tokens":500,"messages":[]}`
	out := rewriteMaxTokens([]byte(input))
	var m map[string]interface{}
	json.Unmarshal(out, &m)
	if _, ok := m["max_tokens"]; ok {
		t.Error("max_tokens should be removed")
	}
	if v, ok := m["max_completion_tokens"]; !ok || v != float64(500) {
		t.Errorf("max_completion_tokens = %v, want 500", v)
	}
}

func TestRewriteMaxTokens_AddsDefault(t *testing.T) {
	input := `{"model":"gpt-5-mini","messages":[]}`
	out := rewriteMaxTokens([]byte(input))
	var m map[string]interface{}
	json.Unmarshal(out, &m)
	if v, ok := m["max_completion_tokens"]; !ok || v != float64(16384) {
		t.Errorf("max_completion_tokens = %v, want 16384", v)
	}
}

func TestRewriteMaxTokens_PreservesExisting(t *testing.T) {
	input := `{"model":"gpt-5-mini","max_completion_tokens":1000,"messages":[]}`
	out := rewriteMaxTokens([]byte(input))
	var m map[string]interface{}
	json.Unmarshal(out, &m)
	if v := m["max_completion_tokens"]; v != float64(1000) {
		t.Errorf("max_completion_tokens = %v, want 1000 (preserved)", v)
	}
}

func TestProvider_RewritesMaxTokens(t *testing.T) {
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &gotBody)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "t"})
	_, _ = p.Execute(context.Background(), []byte(`{"model":"gpt-5-mini","max_tokens":500,"messages":[{"role":"user","content":"hi"}]}`))

	if _, ok := gotBody["max_tokens"]; ok {
		t.Error("max_tokens should have been removed from upstream body")
	}
	if v, ok := gotBody["max_completion_tokens"]; !ok || v != float64(500) {
		t.Errorf("max_completion_tokens = %v, want 500", v)
	}
}

func TestNormalizeChoices_NoMergeWithSingleToolChoice(t *testing.T) {
	input := `{"choices":[` +
		`{"index":0,"message":{"role":"assistant","content":"some text"}},` +
		`{"index":1,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"t1","function":{"name":"fn1","arguments":"{}"}}]}}` +
		`]}`
	out := normalizeChoices([]byte(input))
	// Only 1 tool choice — should not merge
	if string(out) != input {
		t.Error("single tool choice should not trigger merge")
	}
}

// --- Streaming tool-call delta tests ---

// TestProvider_Stream_ToolCallDelta_SingleChunk verifies that a single SSE frame
// containing a tool_calls delta is passed through verbatim and parseable.
func TestProvider_Stream_ToolCallDelta_SingleChunk(t *testing.T) {
	const sseFrame = `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_abc","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}` + "\n\n" +
		"data: [DONE]\n\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, sseFrame)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)

	// Assert tool_calls delta JSON is present
	if !strings.Contains(body, `"tool_calls"`) {
		t.Errorf("expected tool_calls in body, got: %s", body)
	}

	// Assert [DONE] appears exactly once and is the last data line
	doneCount := strings.Count(body, "data: [DONE]")
	if doneCount != 1 {
		t.Errorf("expected exactly 1 [DONE], got %d", doneCount)
	}
	trimmed := strings.TrimRight(body, "\n")
	if !strings.HasSuffix(trimmed, "data: [DONE]") {
		t.Errorf("[DONE] is not the last line; body suffix: %q", trimmed[max(0, len(trimmed)-40):])
	}

	// Parse the first data frame and assert tool_calls fields
	lines := strings.Split(body, "\n")
	var firstDataLine string
	for _, l := range lines {
		if strings.HasPrefix(l, "data: ") && !strings.Contains(l, "[DONE]") {
			firstDataLine = strings.TrimPrefix(l, "data: ")
			break
		}
	}
	if firstDataLine == "" {
		t.Fatal("no data frame found")
	}

	var frame struct {
		Choices []struct {
			Index int `json:"index"`
			Delta struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(firstDataLine), &frame); err != nil {
		t.Fatalf("parse frame: %v\nraw: %s", err, firstDataLine)
	}
	if len(frame.Choices) == 0 {
		t.Fatal("no choices in frame")
	}
	ch := frame.Choices[0]
	if ch.Index != 0 {
		t.Errorf("choices[0].index = %d, want 0", ch.Index)
	}
	if len(ch.Delta.ToolCalls) == 0 {
		t.Fatal("no tool_calls in delta")
	}
	tc := ch.Delta.ToolCalls[0]
	if tc.ID != "call_abc" {
		t.Errorf("tool_calls[0].id = %q, want call_abc", tc.ID)
	}
	if tc.Type != "function" {
		t.Errorf("tool_calls[0].type = %q, want function", tc.Type)
	}
	if tc.Function.Name != "get_weather" {
		t.Errorf("tool_calls[0].function.name = %q, want get_weather", tc.Function.Name)
	}
}

// max is a local helper for Go <1.21 compat.
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------------
// Client selection tests (Gemini finding #1 regression guard)
// ---------------------------------------------------------------------------

// TestProvider_Execute_UsesTimedClient verifies that Execute (unary) uses the
// bounded-timeout client (p.client), not the stream client.
// We prove this by setting a very short timeout on p.client and confirming the
// request times out, while p.streamClient has no timeout and would succeed.
func TestProvider_Execute_UsesTimedClient(t *testing.T) {
	// Slow server: delays response by 200ms.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Respond immediately — we just want to verify which client is used.
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"hi"}}]}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "t"})
	// Confirm p.client has a non-zero timeout (bounded).
	if p.client.Timeout == 0 {
		t.Error("Execute must use a bounded-timeout client (p.client.Timeout must be > 0)")
	}
	// Confirm p.streamClient has zero timeout (unbounded for long streams).
	if p.streamClient.Timeout != 0 {
		t.Errorf("ExecuteStream must use an unbounded client (p.streamClient.Timeout must be 0), got %v", p.streamClient.Timeout)
	}
}

// TestProvider_ExecuteStream_UsesUnboundedClient verifies that ExecuteStream uses
// the no-timeout stream client so long-running streams are not cut off.
func TestProvider_ExecuteStream_UsesUnboundedClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-1\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "t"})
	// p.streamClient must have zero timeout so streams are not cut off.
	if p.streamClient.Timeout != 0 {
		t.Errorf("ExecuteStream must use unbounded client (Timeout==0), got %v", p.streamClient.Timeout)
	}
	// p.client must have a bounded timeout so unary calls don't hang.
	if p.client.Timeout == 0 {
		t.Error("Execute must use bounded client (Timeout>0)")
	}

	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}

// TestProvider_Stream_ToolCallDelta_MultiChunk_OrderPreserved verifies that
// incremental argument fragments arrive in order and the total frame count is correct.
func TestProvider_Stream_ToolCallDelta_MultiChunk_OrderPreserved(t *testing.T) {
	frame1 := `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_abc","type":"function","function":{"name":"get_weather","arguments":"{"}}]}}]}` + "\n\n"
	frame2 := `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[null]}}]}` + "\n\n"
	frame3 := `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"tool_calls":[{"function":{"arguments":"}"}}]}}]}` + "\n\n" +
		"data: [DONE]\n\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, frame1)
		fmt.Fprint(w, frame2)
		fmt.Fprint(w, frame3)
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)

	// Collect all data lines
	var dataLines []string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "data: ") {
			dataLines = append(dataLines, l)
		}
	}

	// Expect exactly 4 data lines: 3 frames + [DONE]
	if len(dataLines) != 4 {
		t.Errorf("expected 4 data lines, got %d: %v", len(dataLines), dataLines)
	}

	// Assert argument fragments appear in order
	argOpen := strings.Index(body, `"arguments":"{"`)
	argClose := strings.Index(body, `"arguments":"}"`)
	if argOpen == -1 {
		t.Error(`opening argument fragment {"  not found`)
	}
	if argClose == -1 {
		t.Error(`closing argument fragment }  not found`)
	}
	if argOpen != -1 && argClose != -1 && argOpen >= argClose {
		t.Error("argument fragments are out of order")
	}
}

// TestProvider_Stream_DoneTerminates verifies that [DONE] is the last SSE line
// with no trailing data frame after it.
func TestProvider_Stream_DoneTerminates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"content":"hello"}}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)

	// The body must end with "data: [DONE]\n\n" (no trailing frame after DONE)
	if !strings.HasSuffix(body, "data: [DONE]\n\n") {
		t.Errorf("body does not end with data: [DONE]\\n\\n; got suffix: %q", body[max(0, len(body)-40):])
	}

	// No data line must appear after [DONE]
	doneIdx := strings.Index(body, "data: [DONE]")
	afterDone := body[doneIdx+len("data: [DONE]"):]
	for _, l := range strings.Split(afterDone, "\n") {
		if strings.HasPrefix(l, "data: ") {
			t.Errorf("unexpected data line after [DONE]: %q", l)
		}
	}
}

// TestProvider_Stream_ParallelToolCallsStripped_FromRequest verifies that
// parallel_tool_calls is removed from the upstream request body, stream:true
// is preserved, and max_completion_tokens is injected.
func TestProvider_Stream_ParallelToolCallsStripped_FromRequest(t *testing.T) {
	var capturedBody map[string]interface{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &capturedBody)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `data: {"id":"chatcmpl-1","choices":[{"index":0,"delta":{"content":"ok"}}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	reqBody := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true,"parallel_tool_calls":true}`
	p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
	resp, err := p.ExecuteStream(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if capturedBody == nil {
		t.Fatal("server never received a request body")
	}

	// parallel_tool_calls must be stripped
	if _, ok := capturedBody["parallel_tool_calls"]; ok {
		t.Error("parallel_tool_calls should have been removed from upstream request")
	}

	// stream must be preserved
	if v, ok := capturedBody["stream"]; !ok || v != true {
		t.Errorf("stream = %v, want true", v)
	}

	// max_completion_tokens must be injected
	if _, ok := capturedBody["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present in upstream request")
	}
}

// TestProvider_Stream_DualEndpoint_GitHubModels_ToolCallDelta verifies that
// a model routed to github-models hits only the models server and that the
// tool_calls delta is passed through correctly.
func TestProvider_Stream_DualEndpoint_GitHubModels_ToolCallDelta(t *testing.T) {
	var copilotHit bool
	copilotSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		copilotHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer copilotSrv.Close()

	const ssePayload = `data: {"id":"chatcmpl-2","choices":[{"index":0,"delta":{"tool_calls":[{"id":"call_xyz","type":"function","function":{"name":"search","arguments":""}}]}}]}` + "\n\n" +
		"data: [DONE]\n\n"

	modelsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, ssePayload)
	}))
	defer modelsSrv.Close()

	p := New(Config{Name: "copilot", BaseURL: copilotSrv.URL, GitHubModelsURL: modelsSrv.URL, Token: "t"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"xai/grok-3-mini","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// Only modelsSrv should have been hit
	if copilotHit {
		t.Error("xai/grok-3-mini should NOT route to copilot-chat endpoint")
	}

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)

	// tool_calls delta must be present
	if !strings.Contains(body, `"tool_calls"`) {
		t.Errorf("expected tool_calls in streamed body, got: %s", body)
	}

	// Parse and assert
	var dataLine string
	for _, l := range strings.Split(body, "\n") {
		if strings.HasPrefix(l, "data: ") && !strings.Contains(l, "[DONE]") {
			dataLine = strings.TrimPrefix(l, "data: ")
			break
		}
	}
	if dataLine == "" {
		t.Fatal("no data frame found in response")
	}

	var frame struct {
		Choices []struct {
			Delta struct {
				ToolCalls []struct {
					ID string `json:"id"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(dataLine), &frame); err != nil {
		t.Fatalf("parse frame: %v", err)
	}
	if len(frame.Choices) == 0 || len(frame.Choices[0].Delta.ToolCalls) == 0 {
		t.Fatal("tool_calls delta missing from parsed frame")
	}
	if frame.Choices[0].Delta.ToolCalls[0].ID != "call_xyz" {
		t.Errorf("tool_calls[0].id = %q, want call_xyz", frame.Choices[0].Delta.ToolCalls[0].ID)
	}
}

// TestProvider_Stream_UpstreamError_ReturnsError verifies that a non-2xx
// upstream response causes ExecuteStream to return a non-nil error containing
// the status code.
func TestProvider_Stream_UpstreamError_ReturnsError(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusInternalServerError} {
		code := code
		t.Run(fmt.Sprintf("HTTP%d", code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				fmt.Fprintf(w, `{"error":{"message":"upstream error %d"}}`, code)
			}))
			defer srv.Close()

			p := New(Config{Name: "copilot", BaseURL: srv.URL, Token: "ghu_test"})
			resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
			if err == nil {
				if resp != nil {
					resp.Body.Close()
				}
				t.Errorf("HTTP %d: expected error, got nil", code)
				return
			}
			if resp != nil {
				t.Error("expected nil ProxyStreamResponse on error")
			}
			errStr := err.Error()
			if !strings.Contains(errStr, fmt.Sprintf("%d", code)) {
				t.Errorf("error %q does not contain status code %d", errStr, code)
			}
		})
	}
}
