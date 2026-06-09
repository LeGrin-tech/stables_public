package handlers

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
)

// SmartAdminHandler provides Smart routing config and analytics endpoints.
type SmartAdminHandler struct {
	usage  *store.UsageStore
	mu     sync.RWMutex
	config models.SmartConfig
}

// NewSmartAdminHandler creates a Smart admin handler with the given config.
func NewSmartAdminHandler(u *store.UsageStore, config models.SmartConfig) *SmartAdminHandler {
	return &SmartAdminHandler{usage: u, config: config}
}

// Config handles GET /admin/smart/config — current Smart routing configuration.
func (h *SmartAdminHandler) Config(w http.ResponseWriter, r *http.Request) {
	h.mu.RLock()
	cfg := h.config
	h.mu.RUnlock()
	writeJSON(w, http.StatusOK, cfg)
}

// strategyUpdateRequest is the payload for PUT /admin/smart/strategies/{name}.
type strategyUpdateRequest struct {
	Enabled      *bool `json:"enabled"`
	PaidFallback *bool `json:"paid_fallback"`
}

// UpdateStrategy handles PUT /admin/smart/strategies/{name} — toggle strategy at runtime.
func (h *SmartAdminHandler) UpdateStrategy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"strategy name required"})
		return
	}

	var req strategyUpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON body"})
		return
	}
	if req.Enabled == nil && req.PaidFallback == nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"at least one field (enabled, paid_fallback) required"})
		return
	}

	h.mu.Lock()
	found := false
	for i := range h.config.Strategies {
		if h.config.Strategies[i].Name == name {
			if req.Enabled != nil {
				h.config.Strategies[i].Enabled = *req.Enabled
			}
			if req.PaidFallback != nil {
				h.config.Strategies[i].PaidFallback = *req.PaidFallback
			}
			found = true
			break
		}
	}
	cfg := h.config
	h.mu.Unlock()

	if !found {
		writeJSON(w, http.StatusNotFound, errorBody{"strategy not found"})
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

// GetConfig returns the current SmartConfig (thread-safe, for use by routing engine).
func (h *SmartAdminHandler) GetConfig() models.SmartConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.config
}

// defaultStrategyRouteCap is the per-strategy cap for the routes breakdown
// returned by Analytics. Large enough to show meaningful variety; small
// enough to keep the response payload under ~4 KB.
const defaultStrategyRouteCap = 10

// Analytics handles GET /admin/smart/analytics — strategy-level evidence and stats.
// Response bundles three views so the dashboard renders the page with a single round-trip:
//
//	overall     UsageSummary      — smart-mode totals
//	strategies  []StrategyStats   — per-strategy aggregate (savings, errors, latency)
//	routes      []StrategyRouteStats — top provider/model pairs dispatched per strategy
//	config      SmartConfig        — registry with enabled/status flags
func (h *SmartAdminHandler) Analytics(w http.ResponseWriter, r *http.Request) {
	f := parseTimeRange(r)

	strategies, err := h.usage.QuerySmartAnalytics(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query smart analytics"})
		return
	}
	if strategies == nil {
		strategies = []store.StrategyStats{}
	}

	routes, err := h.usage.QueryRoutesByStrategy(f, defaultStrategyRouteCap)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query strategy routes"})
		return
	}
	if routes == nil {
		routes = []store.StrategyRouteStats{}
	}

	// Also get overall smart-mode summary
	f.RouterMode = "smart"
	summary, err := h.usage.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query summary"})
		return
	}

	h.mu.RLock()
	cfg := h.config
	h.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"overall":    summary,
		"strategies": strategies,
		"routes":     routes,
		"config":     cfg,
	})
}

// SmartTestRequest is the payload for POST /admin/smart/test.
type SmartTestRequest struct {
	Message string `json:"message"`
}

// SmartTestResponse is the response for POST /admin/smart/test.
type SmartTestResponse struct {
	Advisory  routing.AdvisoryClassification `json:"advisory"`
	Cheap     routing.CheapFirstEligibility  `json:"cheap"`
	TinyModel *routing.ClassifierResult      `json:"tiny_model,omitempty"`
	Judge     *routing.JudgeResult           `json:"judge,omitempty"`
}

// Test handles POST /admin/smart/test — dry-run classifier/eligibility checks.
func (h *SmartAdminHandler) Test(w http.ResponseWriter, r *http.Request) {
	var req SmartTestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON body"})
		return
	}

	// Mock body for classifier
	body, _ := json.Marshal(map[string]interface{}{
		"messages": []map[string]string{
			{"role": "user", "content": req.Message},
		},
	})

	advisory := routing.ClassifyRequest(body, false)
	cheap := routing.AssessCheapFirstEligibility(body, false)

	// Simulated results for new strategies for playground purposes
	tiny := &routing.ClassifierResult{
		Complexity: advisory.Complexity,
		Reason:     "Simulated from advisory: " + advisory.Reason,
	}

	judge := &routing.JudgeResult{
		WinnerIndex:    0,
		Reason:         "Simulated judge favoring primary candidate",
		BetterResponse: "Response from primary model would be selected.",
	}

	writeJSON(w, http.StatusOK, SmartTestResponse{
		Advisory:  advisory,
		Cheap:     cheap,
		TinyModel: tiny,
		Judge:     judge,
	})
}
