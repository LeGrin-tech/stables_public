package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// SECTION: Store interfaces for testability

// usageStoreReader defines read methods for metrics aggregation.
type usageStoreReader interface {
	QuerySummary(f store.QueryFilter) (*store.UsageSummary, error)
	QueryErrorTypes(f store.QueryFilter) ([]store.ErrorTypeStats, error)
	QueryTopFallbackRoutes(f store.QueryFilter) ([]store.FallbackRouteStats, error)
	QueryByProvider(f store.QueryFilter) ([]store.ProviderUsageStats, error)
	QueryByClient(f store.QueryFilter) ([]store.ClientUsageStats, error)
	QueryByRouterMode(f store.QueryFilter) ([]store.RouterModeStats, error)
	QueryCopilotMetrics(f store.QueryFilter) ([]store.CopilotRow, error)
	QueryBedrockModelUsage(f store.QueryFilter) ([]store.BedrockModelRow, error)
	DeleteOlderThan(cutoff time.Time) (int64, error)
	// Hermes analytics panels
	QueryLatencyPercentiles(f store.QueryFilter) ([]store.LatencyPercentileRow, error)
	QueryLatencySparkline() ([]store.LatencySparklineBucket, error)
	QueryErrorTaxonomy(f store.QueryFilter) ([]store.ErrorTaxonomyRow, error)
	QueryFallbackCascade(f store.QueryFilter) ([]store.FallbackCascadeRow, error)
	QueryCostPerToken(f store.QueryFilter) ([]store.CostPerTokenCell, error)
}

// usageStoreCleaner defines delete methods for retention cleanup.
type usageStoreCleaner interface {
	DeleteOlderThan(cutoff time.Time) (int64, error)
}

// fallbackStoreCleaner defines delete methods for fallback retention.
type fallbackStoreCleaner interface {
	DeleteOlderThan(cutoff time.Time) (int64, error)
}

// traceStoreCleaner defines delete methods for trace retention.
type traceStoreCleaner interface {
	DeleteOlderThan(cutoff time.Time) (int64, error)
}

// MetricsAdminHandler provides aggregate metrics endpoints for the operations dashboard.
type MetricsAdminHandler struct {
	usage     usageStoreReader
	fallbacks fallbackStoreCleaner
	traces    traceStoreCleaner
}

// NewMetricsAdminHandler creates a metrics admin handler.
func NewMetricsAdminHandler(u *store.UsageStore) *MetricsAdminHandler {
	return &MetricsAdminHandler{usage: u}
}

// SetFallbackStore sets the fallback attempt store for cleanup operations.
func (h *MetricsAdminHandler) SetFallbackStore(s *store.FallbackAttemptStore) {
	h.fallbacks = s
}

// SetTraceStore sets the trace store for cleanup operations.
func (h *MetricsAdminHandler) SetTraceStore(s *store.TraceStore) {
	h.traces = s
}

// MetricsOverviewResponse matches the operations-d MetricsOverview type.
type MetricsOverviewResponse struct {
	Period            string                     `json:"period"`
	RequestCount      int                        `json:"request_count"`
	FallbackCount     int                        `json:"fallback_count"`
	FallbackRate      float64                    `json:"fallback_rate"`
	TopFallbackRoutes []store.FallbackRouteStats `json:"top_fallback_routes"`
	ErrorCount        int                        `json:"error_count"`
	ErrorTypes        []store.ErrorTypeStats     `json:"error_types"`
	TotalCostUSD      float64                    `json:"total_cost_usd"`
	TotalSavingsUSD   float64                    `json:"total_savings_usd"`
	AvgLatencyMs      int                        `json:"avg_latency_ms"`
	TotalTokensIn     int                        `json:"total_tokens_in"`
	TotalTokensOut    int                        `json:"total_tokens_out"`
}

// Overview handles GET /admin/metrics/overview — aggregate metrics for the dashboard.
func (h *MetricsAdminHandler) Overview(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)

	summary, err := h.usage.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query summary"})
		return
	}

	errorTypes, _ := h.usage.QueryErrorTypes(f)
	if errorTypes == nil {
		errorTypes = []store.ErrorTypeStats{}
	}

	fallbackRoutes, _ := h.usage.QueryTopFallbackRoutes(f)
	if fallbackRoutes == nil {
		fallbackRoutes = []store.FallbackRouteStats{}
	}

	var fallbackRate float64
	if summary.RequestCount > 0 {
		fallbackRate = float64(summary.FallbackCount) / float64(summary.RequestCount)
	}

	resp := MetricsOverviewResponse{
		Period:            r.URL.Query().Get("period"),
		RequestCount:      summary.RequestCount,
		FallbackCount:     summary.FallbackCount,
		FallbackRate:      fallbackRate,
		TopFallbackRoutes: fallbackRoutes,
		ErrorCount:        summary.ErrorCount,
		ErrorTypes:        errorTypes,
		TotalCostUSD:      summary.TotalCostUSD,
		TotalSavingsUSD:   summary.TotalSavingsUSD,
		AvgLatencyMs:      summary.AvgLatencyMs,
		TotalTokensIn:     summary.TotalTokensIn,
		TotalTokensOut:    summary.TotalTokensOut,
	}
	writeJSON(w, http.StatusOK, resp)
}

// ByProvider handles GET /admin/metrics/by-provider — per-provider aggregate stats.
func (h *MetricsAdminHandler) ByProvider(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	stats, err := h.usage.QueryByProvider(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query provider metrics"})
		return
	}
	if stats == nil {
		stats = []store.ProviderUsageStats{}
	}
	writeJSON(w, http.StatusOK, stats)
}

// ByClient handles GET /admin/metrics/by-client — per-client aggregate stats.
func (h *MetricsAdminHandler) ByClient(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	stats, err := h.usage.QueryByClient(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query client metrics"})
		return
	}
	if stats == nil {
		stats = []store.ClientUsageStats{}
	}
	writeJSON(w, http.StatusOK, stats)
}

// Cleanup handles DELETE /admin/metrics/cleanup — manual retention cleanup.
// Query param: days (default 90). Deletes usage_logs, fallback_attempts, and trace events
// older than the specified number of days. Returns count of deleted rows per table.
func (h *MetricsAdminHandler) Cleanup(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}

	days := 90
	if d := r.URL.Query().Get("days"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 {
			days = parsed
		}
	}

	cutoff := time.Now().AddDate(0, 0, -days)
	result := map[string]int64{}

	if n, err := h.usage.DeleteOlderThan(cutoff); err == nil {
		result["usage_logs"] = n
	}
	if h.fallbacks != nil {
		if n, err := h.fallbacks.DeleteOlderThan(cutoff); err == nil {
			result["fallback_attempts"] = n
		}
	}
	if h.traces != nil {
		if n, err := h.traces.DeleteOlderThan(cutoff); err == nil {
			result["trace_events"] = n
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"days":    days,
		"cutoff":  cutoff.Format(time.RFC3339),
		"deleted": result,
	})
}

// RouterRoutes handles GET /admin/metrics/router-routes — per-router-mode aggregated stats.
func (h *MetricsAdminHandler) RouterRoutes(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	stats, err := h.usage.QueryByRouterMode(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query router routes"})
		return
	}
	if stats == nil {
		stats = []store.RouterModeStats{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"routes": stats,
	})
}

// LatencyPercentiles handles GET /admin/metrics/latency-percentiles — per-provider p50/p75/p95/p99 for 2xx.
func (h *MetricsAdminHandler) LatencyPercentiles(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	rows, err := h.usage.QueryLatencyPercentiles(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query latency percentiles"})
		return
	}
	if rows == nil {
		rows = []store.LatencyPercentileRow{}
	}

	sparkline, _ := h.usage.QueryLatencySparkline()
	if sparkline == nil {
		sparkline = []store.LatencySparklineBucket{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"percentiles": rows,
		"sparkline":   sparkline,
	})
}

// ErrorTaxonomy handles GET /admin/metrics/error-taxonomy — 24h error taxonomy in 5-min buckets.
func (h *MetricsAdminHandler) ErrorTaxonomy(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	rows, err := h.usage.QueryErrorTaxonomy(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query error taxonomy"})
		return
	}
	if rows == nil {
		rows = []store.ErrorTaxonomyRow{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"buckets": rows,
	})
}

// FallbackCascade handles GET /admin/metrics/fallback-cascade — fallback depth funnel counts.
func (h *MetricsAdminHandler) FallbackCascade(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	rows, err := h.usage.QueryFallbackCascade(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query fallback cascade"})
		return
	}
	if rows == nil {
		rows = []store.FallbackCascadeRow{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"depths": rows,
	})
}

// CostPerToken handles GET /admin/metrics/cost-per-token — provider x model cost-per-1k-tokens heatmap.
func (h *MetricsAdminHandler) CostPerToken(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	f := parseTimeRange(r)
	cells, err := h.usage.QueryCostPerToken(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query cost per token"})
		return
	}
	if cells == nil {
		cells = []store.CostPerTokenCell{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"cells": cells,
	})
}
