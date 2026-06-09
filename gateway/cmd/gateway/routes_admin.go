package main

import (
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/agency"
	"github.com/stables-dev/stables/gateway/internal/cache"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
)

// registerAdminRoutes registers admin-only routes.
func registerAdminRoutes(
	adminMux *http.ServeMux,
	authMW func(http.Handler) http.Handler,
	registry *providers.Registry,
	healthMon *health.Monitor,
	quotaTracker *routing.QuotaTracker,
	disabledSet *routing.DisabledSet,
	respCache *cache.ResponseCache,
	smartAdmin *handlers.SmartAdminHandler,
) {
	// Client management (always available)
	if clientStore != nil {
		registerClientAdminRoutes(adminMux, registry, healthMon, quotaTracker, disabledSet, respCache, smartAdmin)
	}

	// Provider admin (always available — providers don't require DB)
	registerProviderAdminRoutes(adminMux, registry, healthMon, quotaTracker, disabledSet)

	// Agency admin (session tracking)
	registerAgencyAdminRoutes(adminMux)

	// Note: Dashboard SPA is registered on the main mux in main.go,
	// not on adminMux, because adminMux is mounted under /admin/.
}

// registerClientAdminRoutes registers client and usage admin routes.
func registerClientAdminRoutes(
	mux *http.ServeMux,
	registry *providers.Registry,
	healthMon *health.Monitor,
	quotaTracker *routing.QuotaTracker,
	disabledSet *routing.DisabledSet,
	respCache *cache.ResponseCache,
	smartAdmin *handlers.SmartAdminHandler,
) {
	admin := handlers.NewAdminHandler(clientStore)
	mux.HandleFunc("POST /admin/clients", admin.CreateClient)
	mux.HandleFunc("GET /admin/clients", admin.ListClients)
	mux.HandleFunc("GET /admin/clients/{id}", admin.GetClient)
	mux.HandleFunc("PATCH /admin/clients/{id}", admin.UpdateClient)
	mux.HandleFunc("DELETE /admin/clients/{id}", admin.DeactivateClient)
	mux.HandleFunc("POST /admin/clients/{id}/rotate-key", admin.RotateKey)

	if usageStore == nil {
		return
	}

	usageAdmin := handlers.NewUsageAdminHandler(usageStore)
	mux.HandleFunc("GET /admin/usage", usageAdmin.ListUsage)
	mux.HandleFunc("GET /admin/clients/{id}/usage/summary", usageAdmin.ClientUsageSummary)
	mux.HandleFunc("GET /admin/clients/{id}/usage/analytics", usageAdmin.ClientUsageAnalytics)
	mux.HandleFunc("GET /admin/clients/{id}/usage/export", usageAdmin.ExportUsageCSV)

	dashboard := handlers.NewDashboardHandler(clientStore, usageStore)
	_ = dashboard // kept for future use if needed

	// Request explorer + fallback recording
	explorer := handlers.NewRequestExplorerHandler(usageStore, fallbackStore)
	mux.HandleFunc("GET /admin/requests/summary", explorer.Summary)
	mux.HandleFunc("GET /admin/requests/filter-options", explorer.FilterOptions)
	mux.HandleFunc("GET /admin/requests/{id}/fallbacks", explorer.GetRequestFallbacks)
	mux.HandleFunc("GET /admin/requests/{id}", explorer.GetRequest)
	mux.HandleFunc("GET /admin/requests", explorer.ListRequests)

	// BYOK / provider-account management
	accountStore := store.NewProviderAccountStore(conn)
	byokAdmin := handlers.NewBYOKAdminHandler(accountStore)
	mux.HandleFunc("GET /admin/provider-accounts", byokAdmin.ListAccounts)
	mux.HandleFunc("POST /admin/provider-accounts", byokAdmin.CreateAccount)
	mux.HandleFunc("GET /admin/provider-accounts/{id}", byokAdmin.GetAccount)
	mux.HandleFunc("POST /admin/provider-accounts/{id}/deactivate", byokAdmin.DeactivateAccount)
	mux.HandleFunc("GET /admin/clients/{id}/provider-bindings", byokAdmin.ListBindings)
	mux.HandleFunc("PUT /admin/clients/{id}/provider-bindings/{provider}", byokAdmin.SetBinding)
	mux.HandleFunc("DELETE /admin/clients/{id}/provider-bindings/{provider}", byokAdmin.DeleteBinding)

	// Aggregate metrics for operations dashboard
	metricsAdmin := handlers.NewMetricsAdminHandler(usageStore)
	metricsAdmin.SetFallbackStore(fallbackStore)
	metricsAdmin.SetTraceStore(traceStore)
	mux.HandleFunc("GET /admin/metrics/overview", metricsAdmin.Overview)
	mux.HandleFunc("GET /admin/metrics/by-provider", metricsAdmin.ByProvider)
	mux.HandleFunc("GET /admin/metrics/by-client", metricsAdmin.ByClient)
	mux.HandleFunc("DELETE /admin/metrics/cleanup", metricsAdmin.Cleanup)
	mux.HandleFunc("GET /admin/metrics/copilot", metricsAdmin.CopilotMetrics)
	mux.HandleFunc("GET /admin/metrics/bedrock", metricsAdmin.BedrockMetrics)
	mux.HandleFunc("GET /admin/metrics/router-routes", metricsAdmin.RouterRoutes)
	mux.HandleFunc("GET /admin/metrics/cache", makeCacheMetricsHandler(respCache))

	// Hermes analytics panels
	mux.HandleFunc("GET /admin/metrics/latency-percentiles", metricsAdmin.LatencyPercentiles)
	mux.HandleFunc("GET /admin/metrics/error-taxonomy", metricsAdmin.ErrorTaxonomy)
	mux.HandleFunc("GET /admin/metrics/fallback-cascade", metricsAdmin.FallbackCascade)
	mux.HandleFunc("GET /admin/metrics/cost-per-token", metricsAdmin.CostPerToken)

	// Observability overview
	obs := handlers.NewObservabilityHandler(usageStore)
	mux.HandleFunc("GET /admin/observability/providers", obs.ProviderMatrix)
	mux.HandleFunc("GET /admin/observability/summary", obs.Summary)
	mux.HandleFunc("GET /admin/providers/{id}/usage", obs.ProviderUsage)
	// Bedrock per-model capability truth — exposes per-model breakdown to avoid
	// misleading operators with the conservative provider-level default.
	mux.HandleFunc("GET /admin/observability/providers/bedrock/models", obs.BedrockModels)

	// Smart routing config + analytics
	if smartAdmin == nil {
		smartAdmin = handlers.NewSmartAdminHandler(usageStore, models.DefaultSmartConfig())
	}
	mux.HandleFunc("GET /admin/smart/config", smartAdmin.Config)
	mux.HandleFunc("PUT /admin/smart/strategies/{name}", smartAdmin.UpdateStrategy)
	mux.HandleFunc("GET /admin/smart/analytics", smartAdmin.Analytics)
	mux.HandleFunc("POST /admin/smart/test", smartAdmin.Test)

	// Free-route health analytics
	freeRouteStore := store.NewFreeRouteStore(conn)
	freeRoute := handlers.NewFreeRouteHandler(freeRouteStore)
	mux.HandleFunc("GET /admin/free-routes/{provider}", freeRoute.ProviderHealth)
	mux.HandleFunc("GET /admin/free-routes", freeRoute.Overview)
}

// registerProviderAdminRoutes registers provider management admin routes.
func registerProviderAdminRoutes(
	mux *http.ServeMux,
	registry *providers.Registry,
	healthMon *health.Monitor,
	quotaTracker *routing.QuotaTracker,
	disabledSet *routing.DisabledSet,
) {
	providerAdmin := handlers.NewProviderAdminHandler(registry, healthMon, quotaTracker, disabledSet)
	mux.HandleFunc("GET /admin/providers", providerAdmin.ListProviders)
	mux.HandleFunc("GET /admin/providers/{id}", providerAdmin.GetProvider)
	mux.HandleFunc("POST /admin/providers/{id}/enable", providerAdmin.EnableProvider)
	mux.HandleFunc("POST /admin/providers/{id}/disable", providerAdmin.DisableProvider)
	mux.HandleFunc("POST /admin/providers/{id}/reset-quota", providerAdmin.ResetQuota)
	mux.HandleFunc("GET /admin/tokens/status", providerAdmin.TokenStatus)
}

// registerAgencyAdminRoutes registers agency session admin routes.
func registerAgencyAdminRoutes(mux *http.ServeMux) {
	sessionStore := agency.NewSessionStore()
	agencyAdmin := handlers.NewAgencyAdminHandler(sessionStore)
	mux.HandleFunc("GET /admin/agency/sessions", agencyAdmin.ListSessions)
	mux.HandleFunc("GET /admin/agency/sessions/{id}", agencyAdmin.GetSession)
	mux.HandleFunc("POST /admin/agency/sessions/{id}/cancel", agencyAdmin.CancelSession)
}
