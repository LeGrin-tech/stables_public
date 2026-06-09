package handlers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/store"
)

// SECTION: dashboard handler dependencies

type dashboardClientLister interface {
	List(ctx context.Context) ([]*models.Client, error)
	GetByID(ctx context.Context, id string) (*models.Client, error)
}

type dashboardUsageQuerier interface {
	QueryFiltered(f store.QueryFilter) ([]models.UsageLog, error)
}

// DashboardClientSummary is the overview payload for one client row.
type DashboardClientSummary struct {
	Client  *models.Client      `json:"client"`
	Summary models.UsageSummary `json:"summary"`
}

// DashboardClientUsageResponse is the detail payload for a single client.
type DashboardClientUsageResponse struct {
	Client            *models.Client             `json:"client"`
	Summary           models.UsageSummary        `json:"summary"`
	ProviderBreakdown []models.ProviderBreakdown `json:"provider_breakdown"`
	RecentRequests    []models.UsageLog          `json:"recent_requests"`
}

// DashboardHandler serves the dashboard shell and overview data.
type DashboardHandler struct {
	clients dashboardClientLister
	usage   dashboardUsageQuerier
}

// NewDashboardHandler creates a dashboard handler.
func NewDashboardHandler(clients dashboardClientLister, usage dashboardUsageQuerier) *DashboardHandler {
	return &DashboardHandler{clients: clients, usage: usage}
}

// SECTION: dashboard routes

// Index serves the dashboard overview shell.
func (h *DashboardHandler) Index(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, dashboardIndexHTML)
}

// ListClients returns the overview client list with inline usage summaries.
func (h *DashboardHandler) ListClients(w http.ResponseWriter, r *http.Request) {
	clients, err := h.clients.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to load dashboard clients"})
		return
	}

	result := make([]DashboardClientSummary, 0, len(clients))
	baseFilter := parseTimeRange(r)
	for _, client := range clients {
		summary := models.UsageSummary{}
		if h.usage != nil {
			filter := baseFilter
			filter.ClientID = client.ID
			filter.Limit = 500
			logs, err := h.usage.QueryFiltered(filter)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, errorBody{"failed to load dashboard usage"})
				return
			}
			summary = models.SummarizeUsage(logs)
		}
		result = append(result, DashboardClientSummary{Client: client, Summary: summary})
	}

	writeJSON(w, http.StatusOK, result)
}

// ClientUsage returns detail data for one client.
func (h *DashboardHandler) ClientUsage(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	if clientID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"client id required"})
		return
	}

	client, err := h.clients.GetByID(r.Context(), clientID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to load dashboard client"})
		return
	}
	if client == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"client not found"})
		return
	}

	filter := parseTimeRange(r)
	filter.ClientID = clientID
	filter.Limit = 500
	logs, err := h.usage.QueryFiltered(filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to load dashboard usage"})
		return
	}

	writeJSON(w, http.StatusOK, DashboardClientUsageResponse{
		Client:            client,
		Summary:           models.SummarizeUsage(logs),
		ProviderBreakdown: models.BreakdownByProvider(logs),
		RecentRequests:    logs,
	})
}
