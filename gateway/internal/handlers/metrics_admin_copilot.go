package handlers

import (
	"math"
	"net/http"
)

// SECTION: Copilot-specific metrics logic

// copilotMultipliers maps model patterns to premium-request multipliers.
var copilotMultipliers = map[string]float64{
	"haiku":  0.33,
	"sonnet": 1.0,
	"gpt":    1.0,
	"gemini": 1.0,
	"opus":   3.0,
	"o1":     5.0,
}

// copilotMultiplier returns the multiplier for a given model pattern.
func copilotMultiplier(model string) float64 {
	for pattern, mult := range copilotMultipliers {
		if len(model) >= len(pattern) {
			for i := 0; i <= len(model)-len(pattern); i++ {
				if model[i:i+len(pattern)] == pattern {
					return mult
				}
			}
		}
	}
	return 1.0
}

// Copilot client stats aggregation type.
type copilotClientStats struct {
	ClientID        string  `json:"client_id"`
	ClientName      string  `json:"client_name"`
	TotalRequests   int     `json:"total_request_count"`
	PremiumRequests int     `json:"premium_request_count"`
	FreeRequests    int     `json:"free_request_count"`
	UnknownRequests int     `json:"unknown_request_count"`
	WeightedPremium float64 `json:"weighted_premium_requests"`
}

// Copilot model stats aggregation type.
type copilotModelStats struct {
	Model           string  `json:"model"`
	Multiplier      float64 `json:"multiplier"`
	TotalRequests   int     `json:"total_request_count"`
	PremiumRequests int     `json:"premium_request_count"`
	FreeRequests    int     `json:"free_request_count"`
	UnknownRequests int     `json:"unknown_request_count"`
	WeightedPremium float64 `json:"weighted_premium_requests"`
}

// CopilotMetrics handles GET /admin/metrics/copilot — premium/free breakdown.
func (h *MetricsAdminHandler) CopilotMetrics(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	rows, err := h.usage.QueryCopilotMetrics(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query copilot metrics"})
		return
	}

	clients := map[string]*copilotClientStats{}
	models := map[string]*copilotModelStats{}
	unknownTotal := 0

	for _, row := range rows {
		key := row.ClientID
		if clients[key] == nil {
			clients[key] = &copilotClientStats{ClientID: row.ClientID, ClientName: row.ClientName}
		}
		c := clients[key]

		if models[row.Model] == nil {
			mult := copilotMultiplier(row.Model)
			models[row.Model] = &copilotModelStats{Model: row.Model, Multiplier: mult}
		}
		m := models[row.Model]

		c.TotalRequests += row.RequestCount
		m.TotalRequests += row.RequestCount

		switch row.CopilotInitiator {
		case "user":
			c.PremiumRequests += row.RequestCount
			m.PremiumRequests += row.RequestCount
			weighted := float64(row.RequestCount) * m.Multiplier
			c.WeightedPremium += weighted
			m.WeightedPremium += weighted
		case "agent":
			c.FreeRequests += row.RequestCount
			m.FreeRequests += row.RequestCount
		default:
			c.UnknownRequests += row.RequestCount
			m.UnknownRequests += row.RequestCount
			unknownTotal += row.RequestCount
		}
	}

	clientList := make([]*copilotClientStats, 0, len(clients))
	for _, c := range clients {
		c.WeightedPremium = math.Round(c.WeightedPremium*100) / 100
		clientList = append(clientList, c)
	}

	modelList := make([]*copilotModelStats, 0, len(models))
	for _, m := range models {
		m.WeightedPremium = math.Round(m.WeightedPremium*100) / 100
		modelList = append(modelList, m)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"historical_exact":      unknownTotal == 0,
		"unknown_request_count": unknownTotal,
		"clients":               clientList,
		"models":                modelList,
	})
}
