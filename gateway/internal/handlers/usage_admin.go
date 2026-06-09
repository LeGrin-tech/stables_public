package handlers

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/store"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// UsageAdminHandler provides HTTP handlers for usage log queries.
type UsageAdminHandler struct {
	store UsageStoreInterface
}

// UsageStoreInterface captures the store methods used by UsageAdminHandler.
type UsageStoreInterface interface {
	Query(clientID string, limit int) ([]models.UsageLog, error)
	QueryFiltered(f store.QueryFilter) ([]models.UsageLog, error)
	QueryPaginated(f store.QueryFilter) (*store.PaginatedResult, error)
	QuerySummary(f store.QueryFilter) (*store.UsageSummary, error)
	QueryClientModelUsage(f store.QueryFilter) ([]store.ClientModelUsageStats, error)
	GetByRequestID(id string) (*models.UsageLog, error)
	QueryChain(rootRequestID string) ([]models.UsageLog, error)
}

// ClientUsageAnalyticsResponse returns a client usage summary plus model/provider breakdown.
type ClientUsageAnalyticsResponse struct {
	Summary   *store.UsageSummary           `json:"summary"`
	Breakdown []store.ClientModelUsageStats `json:"breakdown"`
}

// NewUsageAdminHandler creates a handler for usage endpoints.
func NewUsageAdminHandler(s UsageStoreInterface) *UsageAdminHandler {
	return &UsageAdminHandler{store: s}
}

// ListUsage handles GET /admin/usage?client_id=X&limit=N.
func (h *UsageAdminHandler) ListUsage(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	limit := 50
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}

	logs, err := h.store.Query(clientID, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage logs"})
		return
	}
	if logs == nil {
		logs = []models.UsageLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

// ClientUsageSummary handles GET /admin/clients/{id}/usage/summary?from=&to=.
func (h *UsageAdminHandler) ClientUsageSummary(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"client id required"})
		return
	}

	f := parseTimeRange(r)
	f.ClientID = clientID
	f.Limit = 500

	logs, err := h.store.QueryFiltered(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage"})
		return
	}
	summary := models.SummarizeUsage(logs)
	writeJSON(w, http.StatusOK, summary)
}

// ClientUsageAnalytics handles GET /admin/clients/{id}/usage/analytics?from=&to=.
func (h *UsageAdminHandler) ClientUsageAnalytics(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"client id required"})
		return
	}

	f := parseTimeRange(r)
	f.ClientID = clientID

	summary, err := h.store.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage summary"})
		return
	}

	breakdown, err := h.store.QueryClientModelUsage(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage breakdown"})
		return
	}
	if breakdown == nil {
		breakdown = []store.ClientModelUsageStats{}
	}

	writeJSON(w, http.StatusOK, ClientUsageAnalyticsResponse{
		Summary:   summary,
		Breakdown: breakdown,
	})
}

// MyUsage handles GET /v1/usage/me?from=&to= — client self-service usage summary.
func (h *UsageAdminHandler) MyUsage(w http.ResponseWriter, r *http.Request) {
	client, ok := auth.ClientFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorBody{"no client in context"})
		return
	}

	f := parseTimeRange(r)
	f.ClientID = client.ID
	f.Limit = 500

	logs, err := h.store.QueryFiltered(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage"})
		return
	}
	summary := models.SummarizeUsage(logs)
	writeJSON(w, http.StatusOK, summary)
}

// ExportUsageCSV handles GET /admin/clients/{id}/usage/export?format=csv&from=&to=.
func (h *UsageAdminHandler) ExportUsageCSV(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"client id required"})
		return
	}

	f := parseTimeRange(r)
	f.ClientID = clientID
	f.Limit = 500

	logs, err := h.store.QueryFiltered(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage"})
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=usage-%s.csv", clientID))
	writeCSV(w, logs)
}

// MyUsageExportCSV handles GET /v1/usage/me/export?format=csv&from=&to=.
func (h *UsageAdminHandler) MyUsageExportCSV(w http.ResponseWriter, r *http.Request) {
	client, ok := auth.ClientFromContext(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, errorBody{"no client in context"})
		return
	}

	f := parseTimeRange(r)
	f.ClientID = client.ID
	f.Limit = 500

	logs, err := h.store.QueryFiltered(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage"})
		return
	}

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename=my-usage.csv")
	writeCSV(w, logs)
}

// ExploreUsage handles GET /admin/usage/explore with full QueryFilter params.
// Supports: client_id, provider, model, status, router_mode, smart_strategy,
// modality, operation, has_tool_use, from, to, sort_by, sort_dir, limit, offset.
func (h *UsageAdminHandler) ExploreUsage(w http.ResponseWriter, r *http.Request) {
	f := parseExploreFilter(r)
	result, err := h.store.QueryPaginated(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage logs"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// RequestDetail handles GET /admin/usage/request/{id} — single request by request_id.
func (h *UsageAdminHandler) RequestDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"request id required"})
		return
	}
	log, err := h.store.GetByRequestID(id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to get request"})
		return
	}
	if log == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"request not found"})
		return
	}
	writeJSON(w, http.StatusOK, log)
}

// RequestChain handles GET /admin/usage/chain/{root_id} — all attempts in a chain.
func (h *UsageAdminHandler) RequestChain(w http.ResponseWriter, r *http.Request) {
	rootID := r.PathValue("root_id")
	if rootID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"root request id required"})
		return
	}
	logs, err := h.store.QueryChain(rootID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to get chain"})
		return
	}
	if logs == nil {
		logs = []models.UsageLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func parseExploreFilter(r *http.Request) store.QueryFilter {
	f := parseTimeRange(r)
	q := r.URL.Query()
	f.ClientID = q.Get("client_id")
	f.ClientName = q.Get("client_name")
	f.Provider = q.Get("provider")
	f.RequestedProvider = q.Get("requested_provider")
	f.Model = q.Get("model")
	f.Status = q.Get("status")
	f.RouterMode = q.Get("router_mode")
	f.SmartStrategy = q.Get("smart_strategy")
	f.Modality = q.Get("modality")
	f.Operation = q.Get("operation")
	f.SortBy = q.Get("sort_by")
	f.SortDir = q.Get("sort_dir")
	if v := q.Get("has_tool_use"); v == "true" {
		b := true
		f.HasToolUse = &b
	} else if v == "false" {
		b := false
		f.HasToolUse = &b
	}
	if v := q.Get("used_fallback"); v == "true" {
		b := true
		f.UsedFallback = &b
	} else if v == "false" {
		b := false
		f.UsedFallback = &b
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			f.Limit = n
		}
	}
	if v := q.Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			f.Offset = n
		}
	}
	return f
}

func parseTimeRange(r *http.Request) store.QueryFilter {
	var f store.QueryFilter
	if from := r.URL.Query().Get("from"); from != "" {
		if t, err := time.Parse(time.RFC3339, from); err == nil {
			f.From = t
		}
	}
	if to := r.URL.Query().Get("to"); to != "" {
		if t, err := time.Parse(time.RFC3339, to); err == nil {
			f.To = t
		}
	}
	return f
}

func writeCSV(w http.ResponseWriter, logs []models.UsageLog) {
	cw := csv.NewWriter(w)
	defer cw.Flush()

	cw.Write([]string{"timestamp", "model", "provider", "tokens_in", "tokens_out", "is_paid", "cost_usd", "latency_ms", "error"})
	for _, l := range logs {
		paid := "false"
		if l.IsPaid {
			paid = "true"
		}
		cw.Write([]string{
			l.CreatedAt.Format(time.RFC3339),
			l.ModelActual,
			l.ProviderUsed,
			strconv.Itoa(l.TokensInput),
			strconv.Itoa(l.TokensOutput),
			paid,
			fmt.Sprintf("%.6f", l.CostUSD),
			strconv.Itoa(l.LatencyMs),
			l.ErrorMessage,
		})
	}
}
