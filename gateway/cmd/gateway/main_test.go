package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	providerhealth "github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
)

const (
	dashboardPath          = "/dashboard/"
	authHeader             = "Authorization"
	bearerPrefix           = "Bearer "
	dashboardSmokeClientID = "client-1"
	dashboardSPAText       = "SPA"
	dashboardProviderName  = "claude-max"
)

func TestRegisterDashboardRoutes_DoesNotConflict(t *testing.T) {
	mux := http.NewServeMux()
	dashboard := handlers.NewDashboardHandler(nil, nil)
	authMW := func(next http.Handler) http.Handler { return next }

	registerDashboardRoutes(mux, authMW, dashboard)

	request := newRequest(t, http.MethodGet, dashboardPath)
	match, _ := mux.Handler(request)
	if match == nil {
		t.Fatal("expected dashboard route to be registered")
	}
}

func TestDashboardSmokeFlow_ThroughMux(t *testing.T) {
	adminKey := "test-admin-key"
	clientStore := &dashboardSmokeClientStore{clients: []*models.Client{{ID: dashboardSmokeClientID, Name: "Alpha", IsActive: true}}}
	usageStore := &dashboardSmokeUsageStore{logsByClient: map[string][]models.UsageLog{
		dashboardSmokeClientID: {
			{ID: 1, ClientID: dashboardSmokeClientID, ProviderUsed: dashboardProviderName, ModelActual: "claude-sonnet-4", TokensInput: 100, TokensOutput: 40, LatencyMs: 180, CreatedAt: time.Date(2026, 4, 10, 10, 0, 0, 0, time.UTC)},
			{ID: 2, ClientID: dashboardSmokeClientID, ProviderUsed: "openai-api", ModelActual: "gpt-4o", IsPaid: true, TokensInput: 20, TokensOutput: 10, LatencyMs: 220, ErrorMessage: "timeout", CreatedAt: time.Date(2026, 4, 10, 11, 0, 0, 0, time.UTC)},
		},
	}}

	mux := http.NewServeMux()
	authMW := pluginauth.Middleware(nil, adminKey, func(s string) string { return s })
	dashboard := handlers.NewDashboardHandler(clientStore, usageStore)
	registerDashboardRoutes(mux, authMW, dashboard)

	registry := providers.NewRegistry()
	registry.Register(dashboardSmokeProvider{name: dashboardProviderName})
	monitor := providerhealth.NewMonitor(registry, 0)
	quota := routing.NewQuotaTracker(5 * time.Hour)
	disabled := routing.NewDisabledSet()
	providerAdmin := handlers.NewProviderAdminHandler(registry, monitor, quota, disabled)
	adminMux := http.NewServeMux()
	adminMux.HandleFunc("GET /admin/providers", providerAdmin.ListProviders)
	mux.Handle("/admin/", authMW(adminMux))

	server := httptest.NewServer(mux)
	defer server.Close()

	resp, err := http.Get(server.URL + dashboardPath)
	if err != nil {
		t.Fatalf("get dashboard shell: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected dashboard shell 200, got %d", resp.StatusCode)
	}

	req, err := http.NewRequest(http.MethodGet, server.URL+"/dashboard/api/clients", nil)
	if err != nil {
		t.Fatalf("new overview request: %v", err)
	}
	req.Header.Set(authHeader, bearerPrefix+adminKey)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get overview: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected overview 200, got %d", resp.StatusCode)
	}
	var overview []handlers.DashboardClientSummary
	if err := json.NewDecoder(resp.Body).Decode(&overview); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(overview) != 1 || overview[0].Summary.TotalRequests != 2 {
		t.Fatalf("unexpected overview payload: %+v", overview)
	}

	req, err = http.NewRequest(http.MethodGet, server.URL+"/dashboard/api/clients/"+dashboardSmokeClientID+"/usage", nil)
	if err != nil {
		t.Fatalf("new detail request: %v", err)
	}
	req.Header.Set(authHeader, bearerPrefix+adminKey)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected detail 200, got %d", resp.StatusCode)
	}
	var detail handlers.DashboardClientUsageResponse
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.Client == nil || detail.Client.ID != dashboardSmokeClientID || len(detail.RecentRequests) != 2 {
		t.Fatalf("unexpected detail payload: %+v", detail)
	}
}

func TestMetricsEndpoint_ThroughMux(t *testing.T) {
	mux := http.NewServeMux()
	metricsStore := metrics.NewStore()
	metricsStore.RecordRequest(dashboardProviderName, "claude-sonnet-4", http.StatusOK, false)
	metricsStore.RecordTokens(dashboardProviderName, 120, 40)
	mux.HandleFunc("GET /metrics", metricsStore.Handler())

	server := httptest.NewServer(mux)
	defer server.Close()

	resp, err := http.Get(server.URL + "/metrics")
	if err != nil {
		t.Fatalf("get metrics: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected metrics 200, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read metrics body: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "llm_router_requests_total") {
		t.Fatalf("expected requests metric in body: %s", text)
	}
	if !strings.Contains(text, "provider="+dashboardProviderName) {
		t.Fatalf("expected provider label in body: %s", text)
	}
	if !strings.Contains(text, "llm_router_tokens_input_total") {
		t.Fatalf("expected tokens input metric in body: %s", text)
	}
}

type dashboardSmokeClientStore struct {
	clients []*models.Client
}

func (s *dashboardSmokeClientStore) List(_ context.Context) ([]*models.Client, error) {
	return s.clients, nil
}

func (s *dashboardSmokeClientStore) GetByID(_ context.Context, id string) (*models.Client, error) {
	for _, client := range s.clients {
		if client.ID == id {
			return client, nil
		}
	}
	return nil, nil
}

type dashboardSmokeUsageStore struct {
	logsByClient map[string][]models.UsageLog
}

func (s *dashboardSmokeUsageStore) QueryFiltered(f store.QueryFilter) ([]models.UsageLog, error) {
	return s.logsByClient[f.ClientID], nil
}

type dashboardSmokeProvider struct{ name string }

func (p dashboardSmokeProvider) Name() string { return p.name }
func (p dashboardSmokeProvider) IsPaid() bool { return false }
func (p dashboardSmokeProvider) Health(context.Context) providers.HealthStatus {
	return providers.HealthStatus{Status: "healthy"}
}
func (p dashboardSmokeProvider) Execute(context.Context, []byte) (*providers.ProxyResponse, error) {
	return nil, nil
}
func (p dashboardSmokeProvider) ExecuteStream(context.Context, []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}

func TestServeDashboardSPA_IndexFallback(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/index.html", []byte("<html>SPA</html>"), 0644)
	os.MkdirAll(dir+"/assets", 0755)
	os.WriteFile(dir+"/assets/app.js", []byte("console.log('ok')"), 0644)

	mux := http.NewServeMux()
	serveDashboardSPA(mux, dir)
	server := httptest.NewServer(mux)
	defer server.Close()

	// Root → index.html
	resp, err := http.Get(server.URL + "/dashboard/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), dashboardSPAText) {
		t.Fatalf("expected SPA in body, got: %s", body)
	}

	// Static asset → actual file
	resp, err = http.Get(server.URL + "/dashboard/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200 for static file, got %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "console.log") {
		t.Fatalf("expected JS content, got: %s", body)
	}

	// Unknown path → index.html (client-side routing)
	resp, err = http.Get(server.URL + "/dashboard/requests/123")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), dashboardSPAText) {
		t.Fatalf("expected SPA fallback for unknown path, got: %s", body)
	}
}

func newRequest(t *testing.T, method string, path string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	return req
}
