package main

import (
	"encoding/json"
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

// modelContractTestCase describes a model contract test case.
type modelContractTestCase struct {
	model           string
	wantStatusClass int // 2xx = accept, 4xx = reject
	description     string
}

// setupModelContractStack builds a minimal handler stack for model contract tests.
// It uses a mock upstream that returns 200 for any well-formed request.
func setupModelContractStack(t *testing.T) (http.Handler, *httptest.Server, string) {
	t.Helper()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id":      "msg_contract_test",
			"model":   r.URL.Query().Get("model"),
			"content": []map[string]string{{"type": "text", "text": "ok"}},
			"usage":   map[string]int{"input_tokens": 1, "output_tokens": 1},
		})
	}))
	upstreamURL := upstream.URL

	// Build registry with subscription providers that match the test models
	registry := providers.NewRegistry()
	registry.Register(anthropic.New(anthropic.Config{
		Name:             "claude-max",
		SidecarURL:       upstreamURL,
		AnthropicVersion: "2023-06-01",
	}))
	registry.Register(anthropic.New(anthropic.Config{
		Name:             "minimax",
		SidecarURL:       upstreamURL,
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
			{Name: "minimax", Type: routing.TypeSubscription, ModelFamily: "minimax"},
		},
	}, compositeStatus)

	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	apiKey := "llmr_test_model_contract_key"
	keyHash := auth.HashAPIKey(apiKey)
	store := &fakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {ID: "client-1", Name: "test-client", IsActive: true, RateLimitRPM: 100},
		},
	}

	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	mux := http.NewServeMux()
	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/messages", llm.Messages)
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	return mux, upstream, apiKey
}

// TestModelContract_BareModelsRejected verifies that bare model names
// (without provider prefix) are rejected with 4xx status codes.
func TestModelContract_BareModelsRejected(t *testing.T) {
	handler, upstream, apiKey := setupModelContractStack(t)
	defer upstream.Close()

	bareModels := []modelContractTestCase{
		{model: "M2.7-highspeed", wantStatusClass: 4, description: "bare minimax model"},
		{model: "claude-opus-4-6", wantStatusClass: 4, description: "bare claude model"},
	}

	for _, tc := range bareModels {
		body := `{"model":"` + tc.model + `","messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		t.Logf("bare model %q got status %d, body: %s", tc.model, w.Code, w.Body.String())

		statusClass := w.Code / 100
		if statusClass != tc.wantStatusClass {
			t.Errorf("%s: model %q got status %d, want 4xx; body: %s",
				tc.description, tc.model, w.Code, w.Body.String())
		}
	}
}

// TestModelContract_ProviderModelFormsAccepted verifies that provider/model
// format models are accepted and routed correctly.
func TestModelContract_ProviderModelFormsAccepted(t *testing.T) {
	handler, upstream, apiKey := setupModelContractStack(t)
	defer upstream.Close()

	providerModels := []modelContractTestCase{
		{model: "minimax/M2.7-highspeed", wantStatusClass: 2, description: "minimax provider/model"},
		{model: "claude-max/claude-opus-4-6", wantStatusClass: 2, description: "claude-max provider/model"},
	}

	for _, tc := range providerModels {
		body := `{"model":"` + tc.model + `","messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		t.Logf("provider/model %q got status %d, body: %s", tc.model, w.Code, w.Body.String())

		statusClass := w.Code / 100
		if statusClass != tc.wantStatusClass {
			t.Errorf("%s: model %q got status %d, want 2xx; body: %s",
				tc.description, tc.model, w.Code, w.Body.String())
		}
	}
}

// TestModelContract_RouterFormsAccepted verifies that router/... model
// forms are accepted (not rejected with 4xx) and routed via the router modes.
// Note: Router modes may return 5xx if the upstream providers are not available,
// but they should NOT return 4xx (which would indicate handler-level rejection).
func TestModelContract_RouterFormsAccepted(t *testing.T) {
	handler, upstream, apiKey := setupModelContractStack(t)
	defer upstream.Close()

	routerForms := []modelContractTestCase{
		{model: "router/auto", wantStatusClass: 2, description: "router auto mode"},
		{model: "router/mini", wantStatusClass: 2, description: "router mini mode"},
		{model: "router/free", wantStatusClass: 2, description: "router free mode"},
		{model: "router/smart", wantStatusClass: 2, description: "router smart mode"},
	}

	for _, tc := range routerForms {
		body := `{"model":"` + tc.model + `","messages":[{"role":"user","content":"hi"}]}`
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "application/json")

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		t.Logf("router form %q got status %d, body: %s", tc.model, w.Code, w.Body.String())

		// Router forms should NOT be rejected at handler level with 4xx.
		// They may return 5xx if upstream providers are not available (which is expected
		// in this test since we only register limited providers), but they should NOT
		// return 4xx which would indicate the handler rejected the model format.
		if w.Code >= 400 && w.Code < 500 {
			t.Errorf("%s: model %q got status %d (handler rejection), want non-4xx; body: %s",
				tc.description, tc.model, w.Code, w.Body.String())
		}
	}
}
