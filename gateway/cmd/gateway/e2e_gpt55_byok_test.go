package main

// GPT-5.5 BYOK E2E readiness proof slice.
//
// These tests prove that openai/gpt-5.5 routes correctly through the OpenAI BYOK
// path (httpproxy → /v1/chat/completions) without live paid calls.
//
// Strategy:
//   1. Start a local httptest.Server acting as the OpenAI stub.
//   2. Override the "openai" BYOK endpoint to point at the stub (byok.RegisterEndpoint).
//   3. Wire a fake BYOK resolver that returns a credential for "openai".
//   4. Send requests with model="openai/gpt-5.5" and assert:
//      - HTTP 200 with correct JSON/SSE response.
//      - X-BYOK header == "openai" (no silent fallback).
//      - Stub received the request with correct model/tools fields.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// SECTION: BYOK harness

// byokFakeStore satisfies byok.AccountStore for tests.
// It always returns a binding+account for the configured provider.
type byokFakeStore struct {
	provider string
	envVar   string
}

func (s *byokFakeStore) GetBindingForProvider(_ context.Context, _, provider string) (*models.ClientProviderBinding, error) {
	if provider != s.provider {
		return nil, nil // no binding for other providers
	}
	return &models.ClientProviderBinding{ProviderAccountID: 1}, nil
}

func (s *byokFakeStore) GetAccount(_ context.Context, _ int) (*models.ProviderAccount, error) {
	return &models.ProviderAccount{
		ID:              1,
		IsActive:        true,
		EnvVarName:      s.envVar,
		CredentialOwner: "client",
	}, nil
}

// BYOKHarness is a gateway test harness wired for BYOK routing.
// It overrides the named provider's endpoint to point at a stub server,
// and installs a fake BYOK resolver so the routing engine uses the stub.
type BYOKHarness struct {
	Server  *httptest.Server
	Stub    *httptest.Server
	APIKey  string
	Handler http.Handler
}

// NewBYOKHarness builds a gateway stack with BYOK routing for the given provider.
// stubHandler is the fake upstream (e.g. OpenAI stub).
// provider is the BYOK provider name (e.g. "openai").
// envKey is the env var name that holds the fake API key.
func NewBYOKHarness(t *testing.T, stubHandler http.Handler, provider, envKey string) *BYOKHarness {
	t.Helper()

	// Start stub server
	stubServer := httptest.NewServer(stubHandler)
	t.Cleanup(stubServer.Close)

	// Set fake API key env var
	t.Setenv(envKey, "test-key-002")

	// Override BYOK endpoint to point at stub (restore after test)
	byok.RegisterEndpoint(provider, byok.ProviderEndpoint{
		BaseURL:    stubServer.URL,
		ChatPath:   "/v1/chat/completions",
		AuthFormat: "Bearer %s",
	})
	t.Cleanup(func() {
		// Restore original openai endpoint
		byok.RegisterEndpoint(provider, byok.ProviderEndpoint{
			BaseURL:    "https://api.openai.com",
			ChatPath:   "/v1/chat/completions",
			AuthFormat: "Bearer %s",
		})
	})

	// Build BYOK resolver with fake store
	fakeStore := &byokFakeStore{provider: provider, envVar: envKey}
	byokResolver := byok.NewResolver(fakeStore)

	// Build registry (empty — BYOK path doesn't use registry providers)
	registry := providers.NewRegistry()

	// Build routing engine with "openai" as a TypeAPI candidate
	compositeStatus := routing.NewCompositeStatus(
		nil, // no health monitor needed for API-type providers
		routing.NewQuotaTracker(0),
		routing.NewDisabledSet(),
	)
	engine := routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: provider, Type: routing.TypeAPI, ModelFamily: "openai"},
		},
	}, compositeStatus)

	// Build LLM handler
	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())
	llm.SetBYOKResolver(byokResolver)

	// Auth setup
	apiKey := "llmr_test_byok_gpt55_key_1234567890"
	keyHash := auth.HashAPIKey(apiKey)
	store := &e2eFakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {ID: "11111111-1111-1111-1111-111111111111", Name: "byok-test-client", IsActive: true, RateLimitRPM: 1000},
		},
	}

	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	mux := http.NewServeMux()
	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &BYOKHarness{
		Server:  server,
		Stub:    stubServer,
		APIKey:  apiKey,
		Handler: mux,
	}
}

// ChatRequest sends a chat completions request through the BYOK harness.
func (h *BYOKHarness) ChatRequest(t *testing.T, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", e2eBearerPrefix+h.APIKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handler.ServeHTTP(w, req)
	return w.Result()
}

// SECTION: GPT-5.5 BYOK E2E Tests

// TestGPT55_BYOK_NonStreaming proves that openai/gpt-5.5 routes to OpenAI BYOK
// and returns a valid assistant response without live paid calls.
func TestGPT55_BYOK_NonStreaming(t *testing.T) {
	stubResp := ChatCompletionsResponse("chatcmpl-gpt55-001", "gpt-5.5", "Hello from GPT-5.5 stub")
	stubHandler, captured := NewOpenAIStub(t, stubResp, http.StatusOK)
	harness := NewBYOKHarness(t, stubHandler, "openai", "OPENAI_BYOK_TEST_KEY")

	body := BasicChatRequest("openai/gpt-5.5")
	resp := harness.ChatRequest(t, body)

	// Assert HTTP 200
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	// Assert X-BYOK header — proves BYOK path was taken, not silent fallback
	byokHeader := resp.Header.Get("X-BYOK")
	if byokHeader != "openai" {
		t.Errorf("expected X-BYOK=openai, got %q — BYOK path not taken", byokHeader)
	}

	// Assert stub received the request
	if len(*captured) == 0 {
		t.Fatal("stub received no request body — request did not reach OpenAI stub")
	}

	// Assert stub received correct model
	var stubReq struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(*captured, &stubReq); err != nil {
		t.Fatalf("stub request is not valid JSON: %v", err)
	}
	if stubReq.Model != "gpt-5.5" {
		t.Errorf("stub received model=%q, want gpt-5.5", stubReq.Model)
	}

	// Assert valid chat response
	chatResp := ParseChatResponse(t, mustReadBody(resp))
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice in response")
	}
	if chatResp.Choices[0].Message.Role != "assistant" {
		t.Errorf("expected role=assistant, got %q", chatResp.Choices[0].Message.Role)
	}
}

// TestGPT55_BYOK_Streaming proves that openai/gpt-5.5 streaming routes to OpenAI BYOK
// and passes SSE chunks including [DONE] back to the client.
func TestGPT55_BYOK_Streaming(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("chatcmpl-gpt55-stream-001", "gpt-5.5", "Hello", 0),
		ChatCompletionsStreamingChunk("chatcmpl-gpt55-stream-001", "gpt-5.5", " from", 0),
		ChatCompletionsStreamingChunk("chatcmpl-gpt55-stream-001", "gpt-5.5", " GPT-5.5", 0),
		ChatCompletionsDoneChunk("chatcmpl-gpt55-stream-001", "gpt-5.5", "stop"),
	}
	stubHandler, captured := NewOpenAIStreamingStub(t, chunks)
	harness := NewBYOKHarness(t, stubHandler, "openai", "OPENAI_BYOK_TEST_KEY")

	body := StreamingChatRequest("openai/gpt-5.5")
	resp := harness.ChatRequest(t, body)

	// Assert HTTP 200
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	// Assert X-BYOK header
	byokHeader := resp.Header.Get("X-BYOK")
	if byokHeader != "openai" {
		t.Errorf("expected X-BYOK=openai, got %q — BYOK path not taken", byokHeader)
	}

	// Assert stub received the request
	if len(*captured) == 0 {
		t.Fatal("stub received no request body — request did not reach OpenAI stub")
	}

	// Assert SSE content-type
	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("expected text/event-stream content-type, got %q", ct)
	}

	// Assert [DONE] is present in stream
	stream := ReadStreamResponse(t, resp)
	if !stream.Done {
		t.Error("expected [DONE] in SSE stream, not found")
	}
	if len(stream.RawData) == 0 {
		t.Error("expected at least one SSE data chunk before [DONE]")
	}
}

// TestGPT55_BYOK_ToolCalls proves that tool_calls requests for openai/gpt-5.5
// reach the OpenAI stub with tools/tool_choice preserved, and the tool_calls
// response is returned correctly.
func TestGPT55_BYOK_ToolCalls(t *testing.T) {
	toolName := "get_weather"
	stubResp := ChatCompletionsToolCallResponse(
		"chatcmpl-gpt55-tools-001",
		"gpt-5.5",
		toolName,
		`{\"location\":\"London\"}`,
	)
	stubHandler, captured := NewOpenAIStub(t, stubResp, http.StatusOK)
	harness := NewBYOKHarness(t, stubHandler, "openai", "OPENAI_BYOK_TEST_KEY")

	body := ToolChatRequest("openai/gpt-5.5", toolName)
	resp := harness.ChatRequest(t, body)

	// Assert HTTP 200
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, readBody(resp))
	}

	// Assert X-BYOK header
	byokHeader := resp.Header.Get("X-BYOK")
	if byokHeader != "openai" {
		t.Errorf("expected X-BYOK=openai, got %q — BYOK path not taken", byokHeader)
	}

	// Assert stub received the request with tools field
	if len(*captured) == 0 {
		t.Fatal("stub received no request body — request did not reach OpenAI stub")
	}

	var stubReq struct {
		Model string `json:"model"`
		Tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(*captured, &stubReq); err != nil {
		t.Fatalf("stub request is not valid JSON: %v", err)
	}
	if stubReq.Model != "gpt-5.5" {
		t.Errorf("stub received model=%q, want gpt-5.5", stubReq.Model)
	}
	if len(stubReq.Tools) == 0 {
		t.Error("stub received no tools — tools field was dropped in transit")
	} else if stubReq.Tools[0].Function.Name != toolName {
		t.Errorf("stub received tool name=%q, want %q", stubReq.Tools[0].Function.Name, toolName)
	}

	// Assert response contains tool_calls
	rawBody := mustReadBody(resp)
	var chatResp struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawBody, &chatResp); err != nil {
		t.Fatalf("response is not valid JSON: %v — body: %s", err, string(rawBody))
	}
	if len(chatResp.Choices) == 0 {
		t.Fatal("expected at least one choice in response")
	}
	if chatResp.Choices[0].FinishReason != "tool_calls" {
		t.Errorf("expected finish_reason=tool_calls, got %q", chatResp.Choices[0].FinishReason)
	}
	if len(chatResp.Choices[0].Message.ToolCalls) == 0 {
		t.Error("expected tool_calls in response message, got none")
	} else if chatResp.Choices[0].Message.ToolCalls[0].Function.Name != toolName {
		t.Errorf("expected tool name=%q, got %q", toolName, chatResp.Choices[0].Message.ToolCalls[0].Function.Name)
	}
}
