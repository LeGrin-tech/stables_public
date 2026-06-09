package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
)

func TestAdminSmartStrategyToggleAffectsLiveRouting(t *testing.T) {
	resetSmartAdminRouteGlobals(t)

	registry := providers.NewRegistry()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{{Name: "openai-pro", Type: routing.TypeSubscription}},
	}, newSmartToggleStatusChecker("openai-pro")))
	smartAdmin := handlers.NewSmartAdminHandler(usageStore, models.DefaultSmartConfig())
	llm.SetSmartConfig(smartAdmin)

	adminMux := http.NewServeMux()
	registerAdminRoutes(adminMux, nil, registry, nil, nil, nil, nil, smartAdmin)

	adminReq := httptest.NewRequest("PUT", "/admin/smart/strategies/cheap-first", strings.NewReader(`{"enabled": false}`))
	adminResp := httptest.NewRecorder()
	adminMux.ServeHTTP(adminResp, adminReq)
	if adminResp.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200; body=%s", adminResp.Code, adminResp.Body.String())
	}

	chatReq := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"router/smart","messages":[{"role":"user","content":"hello"}]}`))
	chatResp := httptest.NewRecorder()
	llm.ChatCompletion(chatResp, chatReq)

	if got := chatResp.Header().Get("X-Smart-Decision"); got != "cheap-first-disabled" {
		t.Fatalf("X-Smart-Decision = %q, want cheap-first-disabled; status=%d body=%s", got, chatResp.Code, chatResp.Body.String())
	}
}

func TestAdminSmartConfigRouteUsesInjectedHandlerState(t *testing.T) {
	resetSmartAdminRouteGlobals(t)

	config := models.DefaultSmartConfig()
	config.DefaultStrategy = models.StrategyAdvisory
	for i := range config.Strategies {
		if config.Strategies[i].Name == models.StrategyCheapFirst {
			config.Strategies[i].Enabled = false
		}
	}
	smartAdmin := handlers.NewSmartAdminHandler(usageStore, config)

	adminMux := http.NewServeMux()
	registerAdminRoutes(adminMux, nil, providers.NewRegistry(), nil, nil, nil, nil, smartAdmin)

	req := httptest.NewRequest("GET", "/admin/smart/config", nil)
	resp := httptest.NewRecorder()
	adminMux.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200; body=%s", resp.Code, resp.Body.String())
	}

	var got models.SmartConfig
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if got.DefaultStrategy != models.StrategyAdvisory {
		t.Fatalf("default_strategy = %q, want %q", got.DefaultStrategy, models.StrategyAdvisory)
	}
	if got.IsStrategyEnabled(models.StrategyCheapFirst) {
		t.Fatal("cheap-first should reflect injected handler state as disabled")
	}
}

func TestAdminSmartAdvisoryToggleAffectsSharedConfigAndLiveRouting(t *testing.T) {
	resetSmartAdminRouteGlobals(t)

	registry := providers.NewRegistry()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{{Name: "openai-pro", Type: routing.TypeSubscription}},
	}, newSmartToggleStatusChecker("openai-pro")))
	smartAdmin := handlers.NewSmartAdminHandler(usageStore, models.DefaultSmartConfig())
	llm.SetSmartConfig(smartAdmin)

	adminMux := http.NewServeMux()
	registerAdminRoutes(adminMux, nil, registry, nil, nil, nil, nil, smartAdmin)

	adminReq := httptest.NewRequest("PUT", "/admin/smart/strategies/advisory", strings.NewReader(`{"enabled": false}`))
	adminResp := httptest.NewRecorder()
	adminMux.ServeHTTP(adminResp, adminReq)
	if adminResp.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200; body=%s", adminResp.Code, adminResp.Body.String())
	}
	if smartAdmin.GetConfig().IsStrategyEnabled(models.StrategyAdvisory) {
		t.Fatal("shared SmartAdminHandler config should have advisory disabled")
	}

	chatReq := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"router/smart/advisory","messages":[{"role":"user","content":"hello"}]}`))
	chatResp := httptest.NewRecorder()
	llm.ChatCompletion(chatResp, chatReq)

	if got := chatResp.Header().Get("X-Smart-Decision"); got != "disabled-baseline" {
		t.Fatalf("X-Smart-Decision = %q, want disabled-baseline; status=%d body=%s", got, chatResp.Code, chatResp.Body.String())
	}
}

func TestAdminSmartTestRouteReturnsClassifierPayload(t *testing.T) {
	resetSmartAdminRouteGlobals(t)

	adminMux := http.NewServeMux()
	registerAdminRoutes(adminMux, nil, providers.NewRegistry(), nil, nil, nil, nil, handlers.NewSmartAdminHandler(usageStore, models.DefaultSmartConfig()))

	req := httptest.NewRequest("POST", "/admin/smart/test", strings.NewReader(`{"message":"summarize this briefly"}`))
	resp := httptest.NewRecorder()
	adminMux.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("admin status = %d, want 200; body=%s", resp.Code, resp.Body.String())
	}

	var got struct {
		Advisory  map[string]interface{} `json:"advisory"`
		Cheap     map[string]interface{} `json:"cheap"`
		TinyModel map[string]interface{} `json:"tiny_model"`
		Judge     map[string]interface{} `json:"judge"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if got.Advisory == nil || got.Cheap == nil || got.TinyModel == nil || got.Judge == nil {
		t.Fatalf("classifier payload missing sections: %+v", got)
	}
}

func resetSmartAdminRouteGlobals(t *testing.T) {
	t.Helper()
	originalClientStore := clientStore
	originalUsageStore := usageStore
	originalConn := conn
	t.Cleanup(func() {
		clientStore = originalClientStore
		usageStore = originalUsageStore
		conn = originalConn
	})

	clientStore = store.NewClientStore(nil)
	usageStore = store.NewUsageStore(nil)
	conn = nil
}

type smartToggleStatusChecker struct {
	providers map[string]string
}

func newSmartToggleStatusChecker(names ...string) *smartToggleStatusChecker {
	statuses := make(map[string]string, len(names))
	for _, name := range names {
		statuses[name] = "ok"
	}
	return &smartToggleStatusChecker{providers: statuses}
}

func (s *smartToggleStatusChecker) ProviderStatus(name string) string {
	if status, ok := s.providers[name]; ok {
		return status
	}
	return "ok"
}

func (s *smartToggleStatusChecker) ProviderRetryAfter(name string) time.Time {
	return time.Time{}
}
