package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/anthropic"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/routing"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

const (
	testProviderName        = "claude-max"
	testModelName           = "claude-max/claude-sonnet-4-20250514"
	jsonContentType         = "application/json"
	headerAuthorization     = "Authorization"
	headerContentType       = "Content-Type"
	headerProviderUsed      = "X-Provider-Used"
	messageEndpoint         = "/v1/messages"
	integrationBearerPrefix = "Bearer "
	basicMessagesRequest    = `{"model":"claude-max/claude-sonnet-4-20250514","messages":[{"role":"user","content":"hi"}]}`
	jsonKeyContent          = "content"
	jsonKeyDescription      = "description"
	jsonKeyFunction         = "function"
	jsonKeyMessages         = "messages"
	jsonKeyModel            = "model"
	jsonKeyRole             = "role"
	jsonKeyType             = "type"
	jsonStringType          = "string"
	jsonToolTypeFunction    = "function"
	jsonUserRole            = "user"
)

// fakeClientStore satisfies pluginauth.Middleware's ClientLookup interface.
type fakeClientStore struct {
	clients map[string]*models.Client
}

func (f *fakeClientStore) LookupByKeyHash(_ context.Context, hash string) (*models.Client, error) {
	if c, ok := f.clients[hash]; ok {
		return c, nil
	}
	return nil, nil
}

// setupIntegrationStack builds a full handler stack: auth → rate limit → LLM handler
// backed by a mock subscription provider (httptest server).
func setupIntegrationStack(t *testing.T) (http.Handler, *httptest.Server, string) {
	t.Helper()

	// Mock upstream Anthropic-like sidecar (handles /v1/messages which is what
	// the Anthropic subscription provider calls internally for chat completions).
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/messages" {
			// Validate the received body is well-formed JSON.
			// If hashBody corrupted the request buffer en route, this will catch it.
			if r.Body == nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			body, err := io.ReadAll(r.Body)
			r.Body.Close()
			if err != nil || !json.Valid(body) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var parsed map[string]interface{}
			if err := json.Unmarshal(body, &parsed); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Must have required fields
			if _, ok := parsed["model"]; !ok {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			json.NewEncoder(w).Encode(map[string]interface{}{
				"id":    "msg_test123",
				"model": "claude-sonnet-4-20250514",
				"content": []map[string]string{
					{"type": "text", "text": "Hello from mock"},
				},
				"usage": map[string]int{
					"input_tokens": 10, "output_tokens": 5,
				},
			})
			return
		}
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))

	// Registry with one subscription provider
	registry := providers.NewRegistry()
	registry.Register(anthropic.New(anthropic.Config{
		Name:             testProviderName,
		SidecarURL:       upstream.URL,
		AnthropicVersion: "2023-06-01",
	}))

	// Health monitor — run one check so providers register as healthy
	healthMon := health.NewMonitor(registry, 0)
	for _, p := range registry.All() {
		healthMon.CheckOne(p.Name())
	}

	// Routing engine
	compositeStatus := routing.NewCompositeStatus(healthMon, routing.NewQuotaTracker(0), routing.NewDisabledSet())
	engine := routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: testProviderName, Type: routing.TypeSubscription, ModelFamily: "claude"},
		},
	}, compositeStatus)

	// LLM handler
	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry) // no bifrost, no usage logger
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	// Client store with a known key
	apiKey := "llmr_test_integration_key_1234567890"
	keyHash := auth.HashAPIKey(apiKey)
	store := &fakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {ID: "client-1", Name: "test-client", IsActive: true, RateLimitRPM: 100},
		},
	}

	// Wire: auth → rate limit → handler
	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	mux := http.NewServeMux()
	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/messages", llm.Messages)
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	return mux, upstream, apiKey
}

// TestIntegration_FullRequestPath verifies: auth → routing → subscription provider → response.
func TestIntegration_FullRequestPath(t *testing.T) {
	handler, upstream, apiKey := setupIntegrationStack(t)
	defer upstream.Close()

	body := basicMessagesRequest
	req := httptest.NewRequest("POST", messageEndpoint, strings.NewReader(body))
	req.Header.Set(headerAuthorization, integrationBearerPrefix+apiKey)
	req.Header.Set(headerContentType, jsonContentType)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}

	if resp["id"] != "chatcmpl-msg_test123" {
		t.Errorf("expected id chatcmpl-msg_test123, got %v", resp["id"])
	}

	providerUsed := w.Header().Get(headerProviderUsed)
	if providerUsed != testProviderName {
		t.Errorf("expected X-Provider-Used claude-max, got %q", providerUsed)
	}

	requestID := w.Header().Get("X-Request-ID")
	if requestID == "" {
		t.Error("expected X-Request-ID header to be set")
	}
	if !strings.HasPrefix(requestID, "req_") {
		t.Errorf("expected X-Request-ID to start with req_, got %q", requestID)
	}
}

// TestIntegration_AuthRejectsInvalidKey verifies auth middleware blocks bad keys.
func TestIntegration_AuthRejectsInvalidKey(t *testing.T) {
	handler, upstream, _ := setupIntegrationStack(t)
	defer upstream.Close()

	body := basicMessagesRequest
	req := httptest.NewRequest("POST", messageEndpoint, strings.NewReader(body))
	req.Header.Set(headerAuthorization, integrationBearerPrefix+"bad-key")
	req.Header.Set(headerContentType, jsonContentType)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

// TestIntegration_NoAuthHeader verifies missing auth returns 401.
func TestIntegration_NoAuthHeader(t *testing.T) {
	handler, upstream, _ := setupIntegrationStack(t)
	defer upstream.Close()

	body := basicMessagesRequest
	req := httptest.NewRequest("POST", messageEndpoint, strings.NewReader(body))
	req.Header.Set(headerContentType, jsonContentType)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

// TestIntegration_LargeToolRequestBodyNotCorrupted verifies that a chat/completions
// request > 500 bytes with tools traverses the request path without JSON corruption.
// This is a regression test for the hashBody backing-array mutation bug where
// append(body[:200], body[len-300:]...) reused the original backing array,
// overwriting bytes 200-212 of the shared buffer.
// The mock upstream validates JSON integrity: if the body is corrupted en route,
// it returns 400 (invalid request), so a 200 response confirms clean traversal.
func TestIntegration_LargeToolRequestBodyNotCorrupted(t *testing.T) {
	handler, upstream, apiKey := setupIntegrationStack(t)
	defer upstream.Close()

	// Build a >500-byte request with tools (similar to the production failure path)
	toolReq := buildLargeToolRequestBody(t)
	if len(toolReq) <= 500 {
		t.Fatalf("test body must be > 500 bytes, got %d", len(toolReq))
	}

	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(toolReq))
	req.Header.Set(headerAuthorization, integrationBearerPrefix+apiKey)
	req.Header.Set(headerContentType, jsonContentType)
	req.Header.Set("X-Preferred-Provider", testProviderName)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	// If body was corrupted (invalid JSON), the mock upstream returns 400.
	// This is the primary assertion: the body must not be corrupted en route.
	if w.Code == http.StatusBadRequest {
		t.Fatalf("upstream received corrupted JSON body (body len=%d): %s", len(toolReq), w.Body.String())
	}
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// Verify response is valid JSON (proves no corruption in response path either)
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	providerUsed := w.Header().Get(headerProviderUsed)
	if providerUsed != testProviderName {
		t.Errorf("expected X-Provider-Used claude-max, got %q", providerUsed)
	}
}

// buildLargeToolRequestBody creates a realistic >500-byte chat completions request with tools.
func buildLargeToolRequestBody(t *testing.T) string {
	t.Helper()
	req := map[string]interface{}{
		jsonKeyModel: testModelName,
		"stream":     false,
		"tools": []map[string]interface{}{
			{
				jsonKeyType: jsonToolTypeFunction,
				jsonKeyFunction: map[string]interface{}{
					"name":             "sandbox",
					jsonKeyDescription: "Execute code in a sandboxed environment with internet access",
					"parameters": map[string]interface{}{
						jsonKeyType: "object",
						"properties": map[string]interface{}{
							"code": map[string]interface{}{
								jsonKeyType:        jsonStringType,
								jsonKeyDescription: "The code to execute",
							},
						},
						"required": []string{"code"},
					},
				},
			},
			{
				jsonKeyType: jsonToolTypeFunction,
				jsonKeyFunction: map[string]interface{}{
					"name":             "filesystem",
					jsonKeyDescription: "Interact with the file system",
					"parameters": map[string]interface{}{
						jsonKeyType: "object",
						"properties": map[string]interface{}{
							"operation": map[string]interface{}{
								jsonKeyType:        jsonStringType,
								jsonKeyDescription: "read, write, or delete",
							},
							"path": map[string]interface{}{
								jsonKeyType:        jsonStringType,
								jsonKeyDescription: "Absolute path to the file",
							},
							"content": map[string]interface{}{
								jsonKeyType:        jsonStringType,
								jsonKeyDescription: "File content for write operations",
							},
						},
						"required": []string{"operation", "path"},
					},
				},
			},
		},
		"tool_choice": map[string]interface{}{
			jsonKeyType: jsonToolTypeFunction,
			jsonKeyFunction: map[string]interface{}{
				"name": "sandbox",
			},
		},
		jsonKeyMessages: []map[string]interface{}{
			{
				jsonKeyRole:    jsonUserRole,
				jsonKeyContent: "Write and execute a Python script that prints hello world",
			},
		},
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("failed to build tool request: %v", err)
	}
	// Ensure > 500 bytes (the bug triggers in this range)
	if len(data) <= 500 {
		for len(data) <= 500 {
			req[jsonKeyMessages] = append(req[jsonKeyMessages].([]map[string]interface{}),
				map[string]interface{}{
					jsonKeyRole:    "assistant",
					jsonKeyContent: "Lorem ipsum dolor sit amet, consectetur adipiscing elit. ",
				})
			data, err = json.Marshal(req)
			if err != nil {
				t.Fatalf("failed to pad tool request: %v", err)
			}
		}
	}
	return string(data)
}

// TestIntegration_PreferredProviderHeader verifies X-Preferred-Provider routing.
func TestIntegration_PreferredProviderHeader(t *testing.T) {
	handler, upstream, apiKey := setupIntegrationStack(t)
	defer upstream.Close()

	body := basicMessagesRequest
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set(headerAuthorization, integrationBearerPrefix+apiKey)
	req.Header.Set(headerContentType, jsonContentType)
	req.Header.Set("X-Preferred-Provider", testProviderName)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	// Should route through claude-max subscription provider
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	providerUsed := w.Header().Get("X-Provider-Used")
	if providerUsed != "claude-max" {
		t.Errorf("expected X-Provider-Used claude-max, got %q", providerUsed)
	}
}
