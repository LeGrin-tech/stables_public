package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Test 1: requests go to /backend-api/codex/responses (Codex backend Responses API path)
func TestProvider_UsesCodexResponsesPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"resp_01","model":"gpt-4o","status":"completed","output":[{"type":"message","role":"assistant","content":"hi"}],"usage":{"input_tokens":5,"output_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, APIKey: "test-key-003"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/backend-api/codex/responses" {
		t.Errorf("expected /backend-api/codex/responses, got %s", gotPath)
	}
}

// Test 2: Authorization header set from API key
func TestProvider_SetsAuthHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, APIKey: "test-key-008"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer test-key-008" {
		t.Errorf("expected Bearer test-key-008, got %s", gotAuth)
	}
}

// Test 3: token file loading — reads API key from file path
func TestProvider_LoadsTokenFromFile(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token.txt")
	if err := os.WriteFile(tokenFile, []byte("test-key-012\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, TokenFile: tokenFile, CacheTTL: 30 * time.Second})
	_, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer test-key-012" {
		t.Errorf("expected Bearer test-key-012, got %s", gotAuth)
	}
}

// Test 4: token cache — file is only re-read after TTL expires
func TestProvider_TokenCacheRespectsTTL(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token.txt")
	if err := os.WriteFile(tokenFile, []byte("sk-v1"), 0600); err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, TokenFile: tokenFile, CacheTTL: 1 * time.Hour})

	// First request reads from file
	_, _ = p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if gotAuth != "Bearer sk-v1" {
		t.Fatalf("first call: expected Bearer sk-v1, got %s", gotAuth)
	}

	// Update file, but cache should still serve old token
	if err := os.WriteFile(tokenFile, []byte("sk-v2"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _ = p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if gotAuth != "Bearer sk-v1" {
		t.Errorf("cached call: expected Bearer sk-v1, got %s", gotAuth)
	}
}

// Test 5: token re-read after cache expires
func TestProvider_TokenRereadAfterExpiry(t *testing.T) {
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "token.txt")
	if err := os.WriteFile(tokenFile, []byte("test-key-013"), 0600); err != nil {
		t.Fatal(err)
	}

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","choices":[{"message":{"role":"assistant","content":"hi"}}],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	}))
	defer srv.Close()

	// Use very short TTL so it expires quickly
	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, TokenFile: tokenFile, CacheTTL: 1 * time.Millisecond})

	_, _ = p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if gotAuth != "Bearer test-key-013" {
		t.Fatalf("first call: expected Bearer test-key-013, got %s", gotAuth)
	}

	// Wait for cache to expire, update token
	time.Sleep(5 * time.Millisecond)
	if err := os.WriteFile(tokenFile, []byte("test-key-014"), 0600); err != nil {
		t.Fatal(err)
	}

	_, _ = p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`))
	if gotAuth != "Bearer test-key-014" {
		t.Errorf("after expiry: expected Bearer test-key-014, got %s", gotAuth)
	}
}

// Test 6: IsPaid always false
func TestProvider_IsPaidFalse(t *testing.T) {
	p := New(Config{Name: "codex-sub", BaseURL: "http://localhost:1"})
	if p.IsPaid() {
		t.Error("subscription provider must not be paid")
	}
}

// Test 7: streaming uses /backend-api/codex/responses (Codex backend Responses API path)
func TestProvider_StreamUsesCodexResponsesPath(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "event: response.created\ndata: {\"response\":{\"id\":\"resp_01\",\"model\":\"gpt-4o\",\"status\":\"in_progress\"}}\n\n")
		fmt.Fprint(w, "event: response.completed\ndata: {\"response\":{\"id\":\"resp_01\",\"model\":\"gpt-4o\",\"status\":\"completed\",\"usage\":{\"input_tokens\":5,\"output_tokens\":2}}}\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, APIKey: "test-key-003"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if gotPath != "/backend-api/codex/responses" {
		t.Errorf("expected /backend-api/codex/responses, got %s", gotPath)
	}
}

// Test 8: health check — healthy when valid token is available (token-based, no HTTP endpoint)
func TestProvider_Health_Healthy(t *testing.T) {
	p := New(Config{Name: "codex-sub", BaseURL: "http://localhost:1", APIKey: "test-key-015"})
	h := p.Health(context.Background())
	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %s", h.Status)
	}
	if h.AuthState != "ok" {
		t.Errorf("expected auth_state=ok, got %s", h.AuthState)
	}
}

// Test 9: health detects expired JWT token (token-based expiry check)
func TestProvider_Health_AuthExpired(t *testing.T) {
	// JWT with exp=1 (expired Jan 1 1970 00:00:01 UTC) - provider checks exp>0 before comparing to current time
	expiredToken := "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyLCJleHAiOjF9.dGVzdA"
	p := New(Config{Name: "codex-sub", BaseURL: "http://localhost:1", APIKey: expiredToken})
	h := p.Health(context.Background())
	if h.Status != "auth_expired" {
		t.Errorf("expected auth_expired, got %s", h.Status)
	}
	if h.AuthState != "expired" {
		t.Errorf("expected auth_state=expired, got %s", h.AuthState)
	}
}

// Test 10: request body transformed to Codex backend format (Chat Completions → Responses API)
func TestProvider_TransformsRequestToCodexFormat(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"id":"resp_01","model":"gpt-4o","status":"completed","output":[{"type":"message","role":"assistant","content":"done"}],"usage":{"input_tokens":5,"output_tokens":2}}`)
	}))
	defer srv.Close()

	reqBody := `{"model":"gpt-4o","messages":[{"role":"user","content":"test"}],"temperature":0.5}`
	p := New(Config{Name: "codex-sub", BaseURL: srv.URL, APIKey: "test-key-003"})
	_, err := p.Execute(context.Background(), []byte(reqBody))
	if err != nil {
		t.Fatal(err)
	}

	// Parse the transformed body sent to Codex backend
	var codexReq map[string]interface{}
	if err := json.Unmarshal(gotBody, &codexReq); err != nil {
		t.Fatal(err)
	}

	// Verify Codex backend request structure
	if model, ok := codexReq["model"].(string); !ok || model != "gpt-4o" {
		t.Errorf("expected model=gpt-4o, got %v", codexReq["model"])
	}

	// Verify instructions is empty (no system message)
	if instr, ok := codexReq["instructions"].(string); ok && instr != "" {
		t.Errorf("expected empty instructions, got %s", instr)
	}

	// Verify input array with user message transformed to Codex format
	input, ok := codexReq["input"].([]interface{})
	if !ok {
		t.Fatal("input not an array")
	}
	if len(input) != 1 {
		t.Fatalf("expected 1 input item, got %d", len(input))
	}
	msg := input[0].(map[string]interface{})
	if msg["type"] != "message" {
		t.Errorf("expected type=message, got %s", msg["type"])
	}
	if msg["role"] != "user" {
		t.Errorf("expected role=user, got %s", msg["role"])
	}
	if msg["content"] != "test" {
		t.Errorf("expected content=test, got %s", msg["content"])
	}

	// Verify temperature preserved
	if temp, ok := codexReq["temperature"].(float64); !ok || temp != 0.5 {
		t.Errorf("expected temperature=0.5, got %v", codexReq["temperature"])
	}
}

// Test 11: Name returns configured name
func TestProvider_Name(t *testing.T) {
	p := New(Config{Name: "openai-pro-1"})
	if p.Name() != "openai-pro-1" {
		t.Errorf("expected openai-pro-1, got %s", p.Name())
	}
}
