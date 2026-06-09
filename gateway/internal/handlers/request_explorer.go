package handlers

import (
	"net/http"
	"strconv"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// isValidUUID reports whether s is a valid UUID (8-4-4-4-12 hex format).
func isValidUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
				return false
			}
		}
	}
	return true
}

// RequestExplorerHandler provides request explorer API endpoints.
type RequestExplorerHandler struct {
	usage     *store.UsageStore
	fallbacks *store.FallbackAttemptStore
}

// NewRequestExplorerHandler creates a handler for request explorer endpoints.
func NewRequestExplorerHandler(u *store.UsageStore, f *store.FallbackAttemptStore) *RequestExplorerHandler {
	return &RequestExplorerHandler{usage: u, fallbacks: f}
}

// ListRequests handles GET /admin/requests with filters, sorting, pagination.
func (h *RequestExplorerHandler) ListRequests(w http.ResponseWriter, r *http.Request) {
	f := h.parseExplorerFilter(r)
	if f.ClientID != "" && !isValidUUID(f.ClientID) {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid client_id: must be a valid UUID"})
		return
	}
	result, err := h.usage.QueryPaginated(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query requests"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items":  result.Items,
		"total":  result.Total,
		"limit":  f.Limit,
		"offset": f.Offset,
	})
}

// GetRequest handles GET /admin/requests/{id} — single request detail with chain.
func (h *RequestExplorerHandler) GetRequest(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("id")
	if requestID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"request id required"})
		return
	}

	req, err := h.usage.GetByRequestID(requestID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to get request"})
		return
	}
	if req == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"request not found"})
		return
	}

	// Fetch chain and fallback timeline
	chain, _ := h.usage.QueryChain(req.RootRequestID)
	var fallbacks interface{}
	if h.fallbacks != nil {
		fb, _ := h.fallbacks.QueryByRootRequest(req.RootRequestID, 50)
		fallbacks = fb
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"request": req,
		"chain": map[string]interface{}{
			"root_request_id":   req.RootRequestID,
			"chain_id":          req.ChainID,
			"requests":          chain,
			"fallback_timeline": fallbacks,
		},
	})
}

// GetRequestFallbacks handles GET /admin/requests/{id}/fallbacks.
func (h *RequestExplorerHandler) GetRequestFallbacks(w http.ResponseWriter, r *http.Request) {
	requestID := r.PathValue("id")
	if requestID == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"request id required"})
		return
	}

	req, err := h.usage.GetByRequestID(requestID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to get request"})
		return
	}
	if req == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"request not found"})
		return
	}

	if h.fallbacks == nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"request_id":      requestID,
			"root_request_id": req.RootRequestID,
			"items":           []interface{}{},
		})
		return
	}

	fb, err := h.fallbacks.QueryByRootRequest(req.RootRequestID, 50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query fallbacks"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"request_id":      requestID,
		"root_request_id": req.RootRequestID,
		"chain_id":        req.ChainID,
		"items":           fb,
	})
}

// Summary handles GET /admin/requests/summary — aggregated request stats.
func (h *RequestExplorerHandler) Summary(w http.ResponseWriter, r *http.Request) {
	f := h.parseExplorerFilter(r)
	if f.ClientID != "" && !isValidUUID(f.ClientID) {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid client_id: must be a valid UUID"})
		return
	}
	summary, err := h.usage.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query summary"})
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// FilterOptions handles GET /admin/requests/filter-options — available filter values.
func (h *RequestExplorerHandler) FilterOptions(w http.ResponseWriter, r *http.Request) {
	if h.usage == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"usage store not available"})
		return
	}
	opts, err := h.usage.QueryFilterOptions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query filter options"})
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

func (h *RequestExplorerHandler) parseExplorerFilter(r *http.Request) store.QueryFilter {
	q := r.URL.Query()
	f := parseTimeRange(r)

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
	f.Query = q.Get("query")
	f.SortBy = q.Get("sort_by")
	f.SortDir = q.Get("sort_dir")

	if v := q.Get("has_tool_use"); v != "" {
		b := v == "true" || v == "1"
		f.HasToolUse = &b
	}
	if v := q.Get("used_fallback"); v != "" {
		b := v == "true" || v == "1"
		f.UsedFallback = &b
	}
	if l := q.Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			f.Limit = n
		}
	}
	if o := q.Get("offset"); o != "" {
		if n, err := strconv.Atoi(o); err == nil && n >= 0 {
			f.Offset = n
		}
	}

	return f
}
