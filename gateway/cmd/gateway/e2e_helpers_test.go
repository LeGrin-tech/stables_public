package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/anthropic"
	"github.com/stables-dev/stables/gateway/internal/providers/codex"
	"github.com/stables-dev/stables/gateway/internal/providers/copilot"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/providers/minimax"
	"github.com/stables-dev/stables/gateway/internal/providers/opencode"
	"github.com/stables-dev/stables/gateway/internal/routing"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// SECTION: Test constants

const (
	testModel            = "claude-max/claude-sonnet-4-20250514"
	headerXRequestID     = "X-Request-ID"
	headerXFallbackChain = "X-Fallback-Chain"
	headerXRouterMode    = "X-Router-Mode"
	headerXSmartStrategy = "X-Smart-Strategy"
	e2eBearerPrefix      = "Bearer "
)

// SECTION: Gateway test server harness

// GatewayHarness sets up a full gateway stack with fake upstream providers.
type GatewayHarness struct {
	Server    *httptest.Server
	Upstream  *httptest.Server
	APIKey    string
	Handler   http.Handler
	Registry  *providers.Registry
	HealthMon *health.Monitor
	Engine    *routing.Engine
}

// NewGatewayHarness builds a complete test stack: auth → rate limit → LLM handler,
// backed by a configurable mock upstream.
func NewGatewayHarness(t *testing.T, upstream http.Handler) *GatewayHarness {
	t.Helper()

	upstreamServer := httptest.NewServer(upstream)
	t.Cleanup(upstreamServer.Close)

	registry := providers.NewRegistry()
	registry.Register(anthropic.New(anthropic.Config{
		Name:             "claude-max",
		SidecarURL:       upstreamServer.URL,
		AnthropicVersion: "2023-06-01",
	}))

	healthMon := health.NewMonitor(registry, 0)
	for _, p := range registry.All() {
		healthMon.CheckOne(p.Name())
	}

	compositeStatus := routing.NewCompositeStatus(healthMon, routing.NewQuotaTracker(0), routing.NewDisabledSet())
	engine := routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "claude-max", Type: routing.TypeSubscription, ModelFamily: "claude"},
		},
	}, compositeStatus)

	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	apiKey := "llmr_test_integration_key_1234567890"
	keyHash := auth.HashAPIKey(apiKey)
	store := &e2eFakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {ID: "client-1", Name: "test-client", IsActive: true, RateLimitRPM: 1000},
		},
	}

	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	mux := http.NewServeMux()
	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/messages", llm.Messages)
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &GatewayHarness{
		Server:    server,
		Upstream:  upstreamServer,
		APIKey:    apiKey,
		Handler:   mux,
		Registry:  registry,
		HealthMon: healthMon,
		Engine:    engine,
	}
}

// e2eFakeClientStore satisfies pluginauth.Middleware's ClientLookup interface.
type e2eFakeClientStore struct {
	clients map[string]*models.Client
}

func (f *e2eFakeClientStore) LookupByKeyHash(_ context.Context, hash string) (*models.Client, error) {
	if c, ok := f.clients[hash]; ok {
		return c, nil
	}
	return nil, nil
}

// ChatRequest sends a chat completions request to the gateway.
func (h *GatewayHarness) ChatRequest(t *testing.T, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", e2eBearerPrefix+h.APIKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handler.ServeHTTP(w, req)
	return w.Result()
}

// MessagesRequest sends a messages request to the gateway.
func (h *GatewayHarness) MessagesRequest(t *testing.T, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
	req.Header.Set("Authorization", e2eBearerPrefix+h.APIKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handler.ServeHTTP(w, req)
	return w.Result()
}

// SECTION: Multi-provider harness for fallback tests

// MultiProviderHarness supports testing fallback chains with multiple providers.
type MultiProviderHarness struct {
	Server    *httptest.Server
	APIKey    string
	Handler   http.Handler
	Registry  *providers.Registry
	HealthMon *health.Monitor
	Engine    *routing.Engine
	Providers map[string]*httptest.Server
}

// NewMultiProviderHarness creates a harness with multiple fake upstreams.
func NewMultiProviderHarness(t *testing.T, upstreamHandlers map[string]http.Handler) *MultiProviderHarness {
	t.Helper()

	registry := providers.NewRegistry()
	upstreamMap := make(map[string]*httptest.Server)

	// Register providers
	if p, ok := upstreamHandlers["anthropic"]; ok {
		server := httptest.NewServer(p)
		upstreamMap["anthropic"] = server
		registry.Register(anthropic.New(anthropic.Config{
			Name:             "claude-max",
			SidecarURL:       server.URL,
			AnthropicVersion: "2023-06-01",
		}))
		t.Cleanup(server.Close)
	}
	if p, ok := upstreamHandlers["codex"]; ok {
		server := httptest.NewServer(p)
		upstreamMap["codex"] = server
		registry.Register(codex.New(codex.Config{
			Name:    "codex",
			BaseURL: server.URL,
			APIKey:  "test-token",
		}))
		t.Cleanup(server.Close)
	}
	if p, ok := upstreamHandlers["opencode"]; ok {
		server := httptest.NewServer(p)
		upstreamMap["opencode"] = server
		registry.Register(opencode.New(opencode.Config{
			Name:    "opencode",
			BaseURL: server.URL + "/zen/v1",
			APIKey:  "test-key",
		}))
		t.Cleanup(server.Close)
	}
	if p, ok := upstreamHandlers["minimax"]; ok {
		server := httptest.NewServer(p)
		upstreamMap["minimax"] = server
		registry.Register(minimax.New(minimax.Config{
			Name:    "minimax",
			BaseURL: server.URL,
			APIKey:  "test-key",
		}))
		t.Cleanup(server.Close)
	}
	if p, ok := upstreamHandlers["copilot"]; ok {
		server := httptest.NewServer(p)
		upstreamMap["copilot"] = server
		registry.Register(copilot.New(copilot.Config{
			Name:    "copilot",
			BaseURL: server.URL,
			Token:   "test-token",
		}))
		t.Cleanup(server.Close)
	}

	healthMon := health.NewMonitor(registry, 0)
	for _, prov := range registry.All() {
		healthMon.CheckOne(prov.Name())
	}

	compositeStatus := routing.NewCompositeStatus(healthMon, routing.NewQuotaTracker(0), routing.NewDisabledSet())

	// Build chain with all providers
	// Map stub keys to provider names for chain building
	stubToProvider := map[string]string{
		"anthropic": "claude-max",
		"codex":     "codex",
		"opencode":  "opencode",
		"minimax":   "minimax",
		"copilot":   "copilot",
	}
	var chain []routing.ProviderEntry
	for stubKey, providerName := range stubToProvider {
		if _, exists := upstreamMap[stubKey]; exists {
			pType := routing.TypeSubscription
			family := ""
			switch providerName {
			case "claude-max":
				family = "claude"
			case "codex", "copilot":
				family = "openai"
			case "opencode":
				family = "opencode"
			case "minimax":
				family = "minimax"
			}
			chain = append(chain, routing.ProviderEntry{Name: providerName, Type: pType, ModelFamily: family})
		}
	}

	engine := routing.NewEngine(routing.Config{PriorityChain: chain}, compositeStatus)

	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	apiKey := "llmr_test_integration_key_1234567890"
	keyHash := auth.HashAPIKey(apiKey)

	// Build fallback chain from registered providers for router/... mode support.
	// When router/auto is used, it resolves the client's fallback chain (or AutoDefaultChain if empty).
	// Setting this ensures router/... forms work correctly in multi-provider tests.
	var fallbackChain []models.FallbackStep
	stubToFallbackProvider := map[string]string{
		"anthropic": "claude-max",
		"codex":     "codex",
		"opencode":  "opencode",
		"minimax":   "minimax",
		"copilot":   "copilot",
	}
	stubToModel := map[string]string{
		"anthropic": "claude-max/claude-sonnet-4-20250514",
		"codex":     "codex/gpt-4o",
		"opencode":  "opencode/gpt-4o",
		"minimax":   "minimax/MiniMax-M2.5",
		"copilot":   "copilot/gpt-4o",
	}
	for stubKey := range upstreamMap {
		if providerName, ok := stubToFallbackProvider[stubKey]; ok {
			fallbackChain = append(fallbackChain, models.FallbackStep{
				Provider: providerName,
				Models:   []string{stubToModel[stubKey]},
			})
		}
	}

	store := &e2eFakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {
				ID:            "client-1",
				Name:          "test-client",
				IsActive:      true,
				RateLimitRPM:  1000,
				FallbackChain: fallbackChain,
			},
		},
	}

	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	mux := http.NewServeMux()
	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/messages", llm.Messages)
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &MultiProviderHarness{
		Server:    server,
		APIKey:    apiKey,
		Handler:   mux,
		Registry:  registry,
		HealthMon: healthMon,
		Engine:    engine,
		Providers: upstreamMap,
	}
}

// ChatRequest sends a chat completions request to the multi-provider gateway.
func (h *MultiProviderHarness) ChatRequest(t *testing.T, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", e2eBearerPrefix+h.APIKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handler.ServeHTTP(w, req)
	return w.Result()
}

// SECTION: SSE stream reading utilities

// SSEEvent represents a parsed SSE event.
type SSEEvent struct {
	Type string
	Data string
}

// ReadSSEEvents reads SSE events from a reader, returning incrementally.
func ReadSSEEvents(r io.Reader) ([]SSEEvent, error) {
	var events []SSEEvent
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	var currentType string
	var dataLines []string

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			if currentType != "" || len(dataLines) > 0 {
				events = append(events, SSEEvent{
					Type: currentType,
					Data: strings.Join(dataLines, ""),
				})
			}
			currentType = ""
			dataLines = nil
			continue
		}

		if strings.HasPrefix(line, "event: ") {
			currentType = strings.TrimSpace(line[7:])
		} else if strings.HasPrefix(line, "data: ") {
			dataLines = append(dataLines, line[6:])
		}
	}

	if currentType != "" || len(dataLines) > 0 {
		events = append(events, SSEEvent{
			Type: currentType,
			Data: strings.Join(dataLines, ""),
		})
	}

	return events, scanner.Err()
}

// StreamResponse represents the parsed SSE stream.
type StreamResponse struct {
	Events  []SSEEvent
	RawData []string
	Done    bool
}

// ReadStreamResponse reads and parses a streaming response.
func ReadStreamResponse(t *testing.T, resp *http.Response) *StreamResponse {
	t.Helper()
	events, err := ReadSSEEvents(resp.Body)
	if err != nil {
		t.Fatalf("failed to read SSE events: %v", err)
	}

	var rawData []string
	done := false
	for _, e := range events {
		if e.Data == "[DONE]" {
			done = true
		} else {
			rawData = append(rawData, e.Data)
		}
	}

	return &StreamResponse{
		Events:  events,
		RawData: rawData,
		Done:    done,
	}
}

// SECTION: JSON response helpers

// ChatResponse represents a chat completions response.
type ChatResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}

// Choice represents a chat completion choice.
type Choice struct {
	Index        int      `json:"index"`
	Message      Message  `json:"message"`
	FinishReason string   `json:"finish_reason"`
	Delta        *Message `json:"delta,omitempty"`
}

// Message represents a chat message.
type Message struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

// Usage represents token usage.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ParseChatResponse parses a chat completions JSON response.
func ParseChatResponse(t *testing.T, body []byte) *ChatResponse {
	t.Helper()
	var resp ChatResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	return &resp
}

// SECTION: Request builders

// BasicChatRequest returns a simple chat request body.
func BasicChatRequest(model string) string {
	return fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":"hello"}]}`, model)
}

// StreamingChatRequest returns a streaming chat request body.
func StreamingChatRequest(model string) string {
	return fmt.Sprintf(`{"model":"%s","messages":[{"role":"user","content":"hello"}],"stream":true}`, model)
}

// ToolChatRequest returns a chat request with tools.
func ToolChatRequest(model, toolName string) string {
	return fmt.Sprintf(`{
		"model":"%s",
		"messages":[{"role":"user","content":"use the %s tool"}],
		"tools":[{
			"type":"function",
			"function":{
				"name":"%s",
				"description":"A test tool",
				"parameters":{"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}
			}
		}]
	}`, model, toolName, toolName)
}

// ToolChoiceRequiredRequest returns a chat request with tool_choice required.
func ToolChoiceRequiredRequest(model, toolName string) string {
	return fmt.Sprintf(`{
		"model":"%s",
		"messages":[{"role":"user","content":"use the %s tool"}],
		"tools":[{
			"type":"function",
			"function":{
				"name":"%s",
				"description":"A test tool",
				"parameters":{"type":"object","properties":{"input":{"type":"string"}},"required":["input"]}
			}
		}],
		"tool_choice":{"type":"function","function":{"name":"%s"}}
	}`, model, toolName, toolName, toolName)
}

// SECTION: Timeout utilities

// WaitForCondition waits for a condition to become true within a timeout.
func WaitForCondition(t *testing.T, timeout time.Duration, condition func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for: %s", msg)
}

// E2EReadBody reads and closes the response body.
func E2EReadBody(resp *http.Response) string {
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return string(b)
}
