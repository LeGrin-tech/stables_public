package main

import (
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/handlers"
)

// registerDashboardRoutes registers Go-rendered dashboard routes.
// Note: The React SPA dashboard is served via serveDashboardSPA in routes_llm.go.
// This function is kept for backward compatibility and testing.
func registerDashboardRoutes(mux *http.ServeMux, authMW func(http.Handler) http.Handler, dashboard *handlers.DashboardHandler) {
	mux.HandleFunc("GET /dashboard/{$}", dashboard.Index)
	dashboardAPI := http.NewServeMux()
	dashboardAPI.HandleFunc("GET /dashboard/api/clients", dashboard.ListClients)
	dashboardAPI.HandleFunc("GET /dashboard/api/clients/{id}/usage", dashboard.ClientUsage)
	mux.Handle("/dashboard/api/", authMW(dashboardAPI))
}
