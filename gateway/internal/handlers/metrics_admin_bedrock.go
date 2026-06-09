package handlers

import (
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// SECTION: Bedrock-specific metrics logic

// BedrockMetrics handles GET /admin/metrics/bedrock — per-model usage breakdown for the Bedrock provider.
func (h *MetricsAdminHandler) BedrockMetrics(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	rows, err := h.usage.QueryBedrockModelUsage(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query bedrock metrics"})
		return
	}
	if rows == nil {
		rows = []store.BedrockModelRow{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"models": rows,
	})
}
