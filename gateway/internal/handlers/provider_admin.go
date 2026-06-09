package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// healthStatusProvider abstracts health.Monitor for testability.
type healthStatusProvider interface {
	Status(name string) (providers.HealthStatus, bool)
}

// ProviderAdminHandler manages subscription provider state.
type ProviderAdminHandler struct {
	registry *providers.Registry
	monitor  healthStatusProvider
	quota    *routing.QuotaTracker
	disabled *routing.DisabledSet
}

// NewProviderAdminHandler creates a provider admin handler.
func NewProviderAdminHandler(registry *providers.Registry, monitor healthStatusProvider, quota *routing.QuotaTracker, disabled *routing.DisabledSet) *ProviderAdminHandler {
	return &ProviderAdminHandler{
		registry: registry,
		monitor:  monitor,
		quota:    quota,
		disabled: disabled,
	}
}

// ProviderStatusResponse is the JSON shape for a single provider's admin view.
type ProviderStatusResponse struct {
	Name     string `json:"name"`
	Health   string `json:"health"`
	Disabled bool   `json:"disabled"`
	HasQuota bool   `json:"has_quota"`
}

// ListProviders handles GET /admin/providers.
func (h *ProviderAdminHandler) ListProviders(w http.ResponseWriter, r *http.Request) {
	var result []ProviderStatusResponse
	for _, p := range h.registry.All() {
		name := p.Name()
		healthStatus := "unconfigured"
		if s, ok := h.monitor.Status(name); ok {
			healthStatus = s.Status
		}
		result = append(result, ProviderStatusResponse{
			Name:     name,
			Health:   healthStatus,
			Disabled: h.disabled.IsDisabled(name),
			HasQuota: h.quota.HasQuota(name),
		})
	}
	if result == nil {
		result = []ProviderStatusResponse{}
	}
	writeJSON(w, http.StatusOK, result)
}

// GetProvider handles GET /admin/providers/{id}.
func (h *ProviderAdminHandler) GetProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("id")
	p := h.registry.Get(name)
	if p == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"provider not found"})
		return
	}

	healthStatus := "unconfigured"
	if s, ok := h.monitor.Status(name); ok {
		healthStatus = s.Status
	}

	writeJSON(w, http.StatusOK, ProviderStatusResponse{
		Name:     name,
		Health:   healthStatus,
		Disabled: h.disabled.IsDisabled(name),
		HasQuota: h.quota.HasQuota(name),
	})
}

// EnableProvider handles POST /admin/providers/{id}/enable.
func (h *ProviderAdminHandler) EnableProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("id")
	if h.registry.Get(name) == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"provider not found"})
		return
	}
	h.disabled.Enable(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "enabled"})
}

// DisableProvider handles POST /admin/providers/{id}/disable.
func (h *ProviderAdminHandler) DisableProvider(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("id")
	if h.registry.Get(name) == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"provider not found"})
		return
	}
	h.disabled.Disable(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "disabled"})
}

// ResetQuota handles POST /admin/providers/{id}/reset-quota.
func (h *ProviderAdminHandler) ResetQuota(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("id")
	if h.registry.Get(name) == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"provider not found"})
		return
	}
	h.quota.ResetQuota(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "quota_reset"})
}

// tokenStaleThreshold is the age beyond which a last_checked time is considered stale.
const tokenStaleThreshold = 5 * time.Minute

// TokenStatus handles GET /admin/tokens/status.
// Returns per-provider credential/auth health, matching v1's /api/tokens/status operator workflow.
// Status values: ok, auth_expired, quota_exhausted, unreachable, unknown, stale (last_checked > 5m ago).
func (h *ProviderAdminHandler) TokenStatus(w http.ResponseWriter, r *http.Request) {
	result := make(map[string]providers.HealthStatus)
	now := time.Now()
	for _, p := range h.registry.All() {
		name := p.Name()
		if s, ok := h.monitor.Status(name); ok {
			// Promote to "stale" if last_checked is older than threshold and not already a terminal failure
			if s.Status == "ok" && !s.LastChecked.IsZero() && now.Sub(s.LastChecked) > tokenStaleThreshold {
				s.Status = "stale"
			}
			result[name] = s
		} else {
			result[name] = providers.HealthStatus{Status: "unchecked"}
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// encodeProviderAdmin is unused — kept for interface consistency.
func init() {
	_ = json.Marshal
}
