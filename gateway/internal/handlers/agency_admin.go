package handlers

import (
	"net/http"
	"strconv"

	"github.com/stables-dev/stables/gateway/internal/agency"
)

// AgencyAdminHandler provides HTTP handlers for agency session management.
type AgencyAdminHandler struct {
	sessions *agency.SessionStore
}

// NewAgencyAdminHandler creates a handler for agency admin endpoints.
func NewAgencyAdminHandler(sessions *agency.SessionStore) *AgencyAdminHandler {
	return &AgencyAdminHandler{sessions: sessions}
}

// ListSessions handles GET /admin/agency/sessions?client_id=&status=&limit=.
func (h *AgencyAdminHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	status := r.URL.Query().Get("status")
	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}

	sessions := h.sessions.List(clientID, status, limit)
	writeJSON(w, http.StatusOK, sessions)
}

// GetSession handles GET /admin/agency/sessions/{id}.
func (h *AgencyAdminHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, ok := h.sessions.Get(id)
	if !ok {
		writeJSON(w, http.StatusNotFound, errorBody{"session not found"})
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

// CancelSession handles POST /admin/agency/sessions/{id}/cancel.
func (h *AgencyAdminHandler) CancelSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if h.sessions.Cancel(id) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
	} else {
		writeJSON(w, http.StatusConflict, errorBody{"session not running or not found"})
	}
}
