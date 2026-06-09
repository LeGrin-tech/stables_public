package minimax

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// SECTION: temperature clamping tests

func TestClampTemperature(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		wantContain string // substring expected in output; empty means unchanged
		wantChange  bool   // whether body should change
	}{
		{
			name:        "zero temperature clamped to 0.01",
			input:       `{"model":"MiniMax-M2.5","temperature":0}`,
			wantContain: `"temperature":0.01`,
			wantChange:  true,
		},
		{
			name:        "negative temperature clamped to 0.01",
			input:       `{"model":"MiniMax-M2.5","temperature":-0.5}`,
			wantContain: `"temperature":0.01`,
			wantChange:  true,
		},
		{
			name:        "temperature above 1.0 clamped to 1.0",
			input:       `{"model":"MiniMax-M2.5","temperature":1.5}`,
			wantContain: `"temperature":1`,
			wantChange:  true,
		},
		{
			name:        "temperature exactly 2.0 clamped to 1.0",
			input:       `{"model":"MiniMax-M2.5","temperature":2.0}`,
			wantContain: `"temperature":1`,
			wantChange:  true,
		},
		{
			name:       "temperature 0.7 unchanged",
			input:      `{"model":"MiniMax-M2.5","temperature":0.7}`,
			wantChange: false,
		},
		{
			name:       "temperature 1.0 unchanged",
			input:      `{"model":"MiniMax-M2.5","temperature":1.0}`,
			wantChange: false,
		},
		{
			name:       "no temperature field passes through unchanged",
			input:      `{"model":"MiniMax-M2.5"}`,
			wantChange: false,
		},
		{
			name:       "invalid JSON passes through unchanged",
			input:      `not json`,
			wantChange: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := clampTemperature([]byte(tc.input))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			changed := string(got) != tc.input
			if changed != tc.wantChange {
				t.Errorf("changed=%v want %v\ninput: %s\noutput: %s", changed, tc.wantChange, tc.input, string(got))
			}

			if tc.wantContain != "" {
				if !containsStr(string(got), tc.wantContain) {
					t.Errorf("output %q does not contain %q", string(got), tc.wantContain)
				}
			}
		})
	}
}

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 ||
		func() bool {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
			return false
		}())
}

// SECTION: Anthropic endpoint integration tests

// Test: Execute sends to /anthropic/v1/messages (not /v1/chat/completions)
func TestProvider_UsesAnthropicEndpoint(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != anthropicMessagesPath {
		t.Errorf("expected /anthropic/v1/messages, got %s", gotPath)
	}
}

// Test: Execute uses x-api-key header (not Authorization: Bearer)
func TestProvider_UsesXApiKeyHeader(t *testing.T) {
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"hi"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key-016"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	if gotHeaders.Get(headerXAPIKey) != "test-key-016" {
		t.Errorf("expected x-api-key=test-key-016, got %q", gotHeaders.Get(headerXAPIKey))
	}
	if gotHeaders.Get("Authorization") != "" {
		t.Errorf("should NOT send Authorization header, got %q", gotHeaders.Get("Authorization"))
	}
}

func TestProvider_HealthTimeoutIsClassifiedAsProbeTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key", Timeout: 5 * time.Millisecond})
	status := p.Health(context.Background())

	if status.TransportState != "timeout" {
		t.Fatalf("TransportState = %q, want timeout; reason=%q", status.TransportState, status.Reason)
	}
	if status.Reason != "health check timeout" {
		t.Fatalf("Reason = %q, want health check timeout", status.Reason)
	}
	if strings.Contains(status.Reason, anthropicMessagesPath) {
		t.Fatalf("health timeout reason should not include upstream URL: %q", status.Reason)
	}
}

func TestProvider_HealthSuccessUsesAnthropicProbe(t *testing.T) {
	var gotPath string
	var gotAPIKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get(headerXAPIKey)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"MiniMax-M2.5","stop_reason":"end_turn"}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "health-key"})
	status := p.Health(context.Background())

	if status.Status != "healthy" {
		t.Fatalf("Status = %q, want healthy; reason=%q", status.Status, status.Reason)
	}
	if status.TransportState != healthStateOK || status.AuthState != healthStateOK || status.QuotaState != healthStateOK {
		t.Fatalf("states = transport:%q auth:%q quota:%q, want all ok", status.TransportState, status.AuthState, status.QuotaState)
	}
	if gotPath != anthropicMessagesPath {
		t.Fatalf("health path = %q, want %q", gotPath, anthropicMessagesPath)
	}
	if gotAPIKey != "health-key" {
		t.Fatalf("health x-api-key = %q, want health-key", gotAPIKey)
	}
}

// Test: Execute converts OpenAI request to Anthropic format
func TestProvider_ConvertsRequestToAnthropicFormat(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	// Send OpenAI format with system message — should be extracted to top-level
	reqBody := `{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"system","content":"Be brief"},{"role":"user","content":"hi"}]}`

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key"})
	_, err := p.Execute(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}

	var sent map[string]interface{}
	if err := json.Unmarshal(gotBody, &sent); err != nil {
		t.Fatal(err)
	}

	// System should be extracted to top-level
	if sent["system"] != "Be brief" {
		t.Errorf("expected system='Be brief', got %v", sent["system"])
	}

	// Messages should only have user message (system extracted)
	msgs := sent["messages"].([]interface{})
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message (system extracted), got %d", len(msgs))
	}
}

// Test: Execute converts Anthropic response back to OpenAI format
func TestProvider_ConvertsResponseToOpenAIFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"Hello!"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key"})
	resp, err := p.Execute(context.Background(), []byte(`{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}

	var msg map[string]interface{}
	if err := json.Unmarshal(resp.Body, &msg); err != nil {
		t.Fatal(err)
	}

	// Should be OpenAI format
	if msg["object"] != "chat.completion" {
		t.Errorf("expected object=chat.completion, got %v", msg["object"])
	}

	choices, ok := msg["choices"].([]interface{})
	if !ok || len(choices) != 1 {
		t.Fatalf("expected 1 choice, got %v", msg["choices"])
	}
	choice := choices[0].(map[string]interface{})
	message := choice["message"].(map[string]interface{})
	if message["content"] != "Hello!" {
		t.Errorf("expected content='Hello!', got %v", message["content"])
	}
}

// Test: Execute applies temperature clamping before Anthropic conversion
func TestProvider_ClampsTemperatureBeforeConversion(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_01","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":3}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"temperature":0}`))
	if err != nil {
		t.Fatal(err)
	}

	var sent map[string]interface{}
	json.Unmarshal(gotBody, &sent)

	// Temperature should be clamped to 0.01 (not 0)
	temp, ok := sent["temperature"].(float64)
	if !ok {
		t.Fatal("expected temperature in forwarded request")
	}
	if temp != 0.01 {
		t.Errorf("expected temperature=0.01, got %v", temp)
	}
}

// Test: ExecuteStream uses Anthropic endpoint and translates SSE
func TestProvider_StreamUsesAnthropicEndpoint(t *testing.T) {
	var gotPath string
	var gotHeaders http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_01\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"MiniMax-M2.5\",\"usage\":{\"input_tokens\":5}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello\"}}\n\n")
		fmt.Fprint(w, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n")
		fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":3}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key-017"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"MiniMax-M2.5","max_tokens":100,"messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	// Verify endpoint
	if gotPath != anthropicMessagesPath {
		t.Errorf("expected /anthropic/v1/messages for streaming, got %s", gotPath)
	}

	// Verify auth header
	if gotHeaders.Get(headerXAPIKey) != "test-key-017" {
		t.Errorf("expected x-api-key header for streaming, got %q", gotHeaders.Get(headerXAPIKey))
	}

	// Read the translated SSE output — should be OpenAI format
	output, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	outputStr := string(output)

	// Should contain OpenAI-format SSE chunks
	if !strings.Contains(outputStr, "chat.completion.chunk") {
		t.Error("expected OpenAI-format SSE chunks with chat.completion.chunk")
	}
	if !strings.Contains(outputStr, "data: [DONE]") {
		t.Error("expected [DONE] sentinel in translated SSE")
	}
}

// Test: Health uses Anthropic endpoint with x-api-key
func TestProvider_HealthUsesAnthropicEndpoint(t *testing.T) {
	var gotPath string
	var gotHeaders http.Header
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHeaders = r.Header.Clone()
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"msg_h","type":"message","role":"assistant","content":[{"type":"text","text":"h"}],"model":"MiniMax-M2.5","stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "minimax", BaseURL: srv.URL, APIKey: "test-key-018"})
	h := p.Health(context.Background())

	if gotPath != anthropicMessagesPath {
		t.Errorf("health check expected /anthropic/v1/messages, got %s", gotPath)
	}
	if gotHeaders.Get(headerXAPIKey) != "test-key-018" {
		t.Errorf("health check expected x-api-key, got %q", gotHeaders.Get(headerXAPIKey))
	}

	// Should send Anthropic-format probe
	var probe map[string]interface{}
	if err := json.Unmarshal(gotBody, &probe); err != nil {
		t.Fatal(err)
	}
	if probe["model"] != "MiniMax-M2.5" {
		t.Errorf("expected model=MiniMax-M2.5 in probe, got %v", probe["model"])
	}
	msgs, ok := probe["messages"].([]interface{})
	if !ok || len(msgs) != 1 {
		t.Fatalf("expected 1 message in probe, got %v", probe["messages"])
	}

	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %s: %s", h.Status, h.Reason)
	}
}

// SECTION: base_resp error handling tests

func TestBaseRespError(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr bool
		wantMsg string // substring to check in error message
	}{
		{
			name:    "no base_resp — no error",
			body:    `{"id":"chat-123","choices":[]}`,
			wantErr: false,
		},
		{
			name:    "base_resp status_code 0 — no error",
			body:    `{"id":"chat-123","base_resp":{"status_code":0,"status_msg":""}}`,
			wantErr: false,
		},
		{
			name:    "base_resp status_code empty string — no error",
			body:    `{"id":"chat-123","base_resp":{"status_code":"","status_msg":""}}`,
			wantErr: false,
		},
		{
			name:    "auth error 1004",
			body:    `{"base_resp":{"status_code":1004,"status_msg":"invalid api key"}}`,
			wantErr: true,
			wantMsg: "auth error (1004)",
		},
		{
			name:    "quota exhausted 1008",
			body:    `{"base_resp":{"status_code":1008,"status_msg":"quota exceeded"}}`,
			wantErr: true,
			wantMsg: "quota exhausted (1008)",
		},
		{
			name:    "rate limit 1002",
			body:    `{"base_resp":{"status_code":1002,"status_msg":"too many requests"}}`,
			wantErr: true,
			wantMsg: "rate limit (1002)",
		},
		{
			name:    "unknown non-zero status code",
			body:    `{"base_resp":{"status_code":9999,"status_msg":"unknown error"}}`,
			wantErr: true,
			wantMsg: "upstream error (9999)",
		},
		{
			name:    "invalid JSON — no error (pass through)",
			body:    `not json at all`,
			wantErr: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := checkBaseResp([]byte(tc.body))
			if tc.wantErr && err == nil {
				t.Errorf("expected error containing %q, got nil", tc.wantMsg)
				return
			}
			if !tc.wantErr && err != nil {
				t.Errorf("expected no error, got: %v", err)
				return
			}
			if tc.wantErr && !containsStr(err.Error(), tc.wantMsg) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantMsg)
			}
		})
	}
}
