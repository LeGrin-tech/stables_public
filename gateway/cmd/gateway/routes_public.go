package main

import (
	"encoding/json"
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
)

// registerPublicRoutes registers health, metrics, and model catalog routes (no auth).
func registerPublicRoutes(mux *http.ServeMux, metricsStore *metrics.Store) {
	mux.HandleFunc("GET /health", healthHandler)
	mux.HandleFunc("GET /metrics", metricsStore.Handler())
	mux.HandleFunc("GET /v1/models", handlers.ListModels)
	mux.HandleFunc("GET /v1/cml/status", cmlStatusHandler)
}

// cmlStatusHandler is the legacy diagnostic heartbeat.
func cmlStatusHandler(w http.ResponseWriter, r *http.Request) {
	var clients, requests int
	if clientStore != nil {
		clients, _ = clientStore.Count(r.Context())
	}
	if usageStore != nil {
		requests, _ = usageStore.Count()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":             "ok",
		"version":            "0.1.0",
		"assessor":           "tier0",
		"clients_registered": clients,
		"total_requests":     requests,
	})
}
