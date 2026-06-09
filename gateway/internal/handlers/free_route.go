package handlers

import (
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// FreeRouteHandler provides free-route health analytics endpoints.
type FreeRouteHandler struct {
	freeStore *store.FreeRouteStore
}

// NewFreeRouteHandler creates a free-route health handler.
func NewFreeRouteHandler(s *store.FreeRouteStore) *FreeRouteHandler {
	return &FreeRouteHandler{freeStore: s}
}

const localSignalCaveat = "Local request history only; not upstream quota or provider saturation truth."

// ProviderHealth handles GET /admin/free-routes/{provider} — local health signals.
func (h *FreeRouteHandler) ProviderHealth(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	if provider == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"provider required"})
		return
	}

	since := parseSince(r)

	health, err := h.freeStore.QueryHealth(provider, since)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query health"})
		return
	}

	clusters, _ := h.freeStore.QueryIncidentClusters(provider, since, 5)
	if clusters == nil {
		clusters = []store.IncidentCluster{}
	}

	suggestions, _ := h.freeStore.QueryAlternateSuggestions(provider, since, 3)
	if suggestions == nil {
		suggestions = []store.AlternateSuggestion{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"provider":              provider,
		"health":                health,
		"incident_clusters":     clusters,
		"alternate_suggestions": suggestions,
		"caveat":                localSignalCaveat,
	})
}

// Overview handles GET /admin/free-routes — health overview for all free providers.
func (h *FreeRouteHandler) Overview(w http.ResponseWriter, r *http.Request) {
	since := parseSince(r)

	freeProviders := []string{"copilot", "codex", "opencode", "claude-max", "meridian", "anthropic"}
	var results []map[string]interface{}

	for _, p := range freeProviders {
		health, err := h.freeStore.QueryHealth(p, since)
		if err != nil {
			continue
		}
		if health.FreeRequestCount == 0 {
			continue
		}
		results = append(results, map[string]interface{}{
			"provider":          p,
			"saturation_status": health.SaturationStatus,
			"request_count":     health.FreeRequestCount,
			"error_count":       health.FreeErrorCount,
			"hints":             health.Hints,
		})
	}
	if results == nil {
		results = []map[string]interface{}{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"providers": results,
		"caveat":    localSignalCaveat,
	})
}

func parseSince(r *http.Request) time.Time {
	period := r.URL.Query().Get("period")
	switch period {
	case "7d":
		return time.Now().Add(-7 * 24 * time.Hour)
	case "30d":
		return time.Now().Add(-30 * 24 * time.Hour)
	default:
		return time.Now().Add(-24 * time.Hour)
	}
}
