package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/store"
)

const errIDRequired = "id is required"

type adminClientStore interface {
	Create(context.Context, *models.Client, string) error
	List(context.Context) ([]*models.Client, error)
	GetByID(context.Context, string) (*models.Client, error)
	Update(context.Context, string, models.ClientPatch) error
	Deactivate(context.Context, string) error
	RotateKey(context.Context, string, string, string) error
}

// AdminHandler provides HTTP handlers for client management.
type AdminHandler struct {
	store adminClientStore
}

// NewAdminHandler creates a new AdminHandler.
func NewAdminHandler(s *store.ClientStore) *AdminHandler {
	return &AdminHandler{store: s}
}

// CreateClientRequest is the JSON body for POST /admin/clients.
type CreateClientRequest struct {
	Name              string                `json:"name"`
	AllowedProviders  []string              `json:"allowed_providers"`
	AllowedModels     []string              `json:"allowed_models"`
	PreferredProvider string                `json:"preferred_provider,omitempty"`
	DefaultModel      string                `json:"default_model,omitempty"`
	FallbackChain     []models.FallbackStep `json:"fallback_chain,omitempty"`
	StrategiesEnabled []string              `json:"strategies_enabled,omitempty"`
	RateLimitRPM      int                   `json:"rate_limit_rpm,omitempty"`
}

// CreateClientResponse includes the API key (shown only once).
type CreateClientResponse struct {
	*models.Client
	APIKey string `json:"api_key"`
}

// CreateClient handles POST /admin/clients.
func (h *AdminHandler) CreateClient(w http.ResponseWriter, r *http.Request) {
	var req CreateClientRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON"})
		return
	}
	if req.Name == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"name is required"})
		return
	}

	// Validate model references: must be "provider/model" or "router/..."
	if errs := models.ValidateClientModels(req.DefaultModel, req.AllowedModels); len(errs) > 0 {
		for field, model := range errs {
			writeJSON(w, http.StatusBadRequest, errorBody{"invalid " + field + ": " + model + " (must be provider/model or router/...)"})
			return
		}
	}
	if invalid := models.ValidateFallbackChain(req.FallbackChain); invalid != "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid fallback model: " + invalid + " (must be provider/model or router/...)"})
		return
	}

	apiKey, err := auth.GenerateAPIKey()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"key generation failed"})
		return
	}

	rpm := req.RateLimitRPM
	if rpm <= 0 {
		rpm = 60
	}
	preferred := req.PreferredProvider
	if preferred == "" {
		preferred = "auto"
	}

	client := &models.Client{
		Name:              req.Name,
		APIKeyPrefix:      auth.ExtractPrefix(apiKey),
		AllowedProviders:  req.AllowedProviders,
		AllowedModels:     req.AllowedModels,
		PreferredProvider: preferred,
		DefaultModel:      req.DefaultModel,
		FallbackChain:     req.FallbackChain,
		StrategiesEnabled: req.StrategiesEnabled,
		RateLimitRPM:      rpm,
		IsActive:          true,
	}

	hash := auth.HashAPIKey(apiKey)
	if err := h.store.Create(r.Context(), client, hash); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to create client"})
		return
	}

	writeJSON(w, http.StatusCreated, CreateClientResponse{
		Client: client,
		APIKey: apiKey,
	})
}

// ListClients handles GET /admin/clients.
func (h *AdminHandler) ListClients(w http.ResponseWriter, r *http.Request) {
	clients, err := h.store.List(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to list clients"})
		return
	}
	if clients == nil {
		clients = []*models.Client{}
	}
	writeJSON(w, http.StatusOK, clients)
}

// GetClient handles GET /admin/clients/{id}.
func (h *AdminHandler) GetClient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{errIDRequired})
		return
	}

	client, err := h.store.GetByID(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"lookup failed"})
		return
	}
	if client == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"client not found"})
		return
	}
	writeJSON(w, http.StatusOK, client)
}

// UpdateClient handles PATCH /admin/clients/{id}.
func (h *AdminHandler) UpdateClient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{errIDRequired})
		return
	}

	var patch models.ClientPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON"})
		return
	}

	// Validate patch fields if provided
	if patch.Name != "" && len(strings.TrimSpace(patch.Name)) == 0 {
		writeJSON(w, http.StatusBadRequest, errorBody{"name must not be blank"})
		return
	}
	if patch.RateLimitRPM < 0 {
		writeJSON(w, http.StatusBadRequest, errorBody{"rate_limit_rpm must be >= 0"})
		return
	}

	// Validate model references: must be "provider/model" or "router/..."
	if errs := models.ValidateClientModels(patch.DefaultModel, patch.AllowedModels); len(errs) > 0 {
		for field, model := range errs {
			writeJSON(w, http.StatusBadRequest, errorBody{"invalid " + field + ": " + model + " (must be provider/model or router/...)"})
			return
		}
	}
	if invalid := models.ValidateFallbackChain(patch.FallbackChain); invalid != "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid fallback model: " + invalid + " (must be provider/model or router/...)"})
		return
	}

	if err := h.store.Update(r.Context(), id, patch); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"update failed"})
		return
	}

	client, err := h.store.GetByID(r.Context(), id)
	if err != nil || client == nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"fetch after update failed"})
		return
	}
	writeJSON(w, http.StatusOK, client)
}

// DeactivateClient handles DELETE /admin/clients/{id}.
func (h *AdminHandler) DeactivateClient(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{errIDRequired})
		return
	}

	if err := h.store.Deactivate(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"deactivation failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deactivated"})
}

// RotateKeyResponse is returned after key rotation (key shown once).
type RotateKeyResponse struct {
	ID            string `json:"id"`
	NewKey        string `json:"new_key"`
	NewKeyPreview string `json:"new_key_preview"`
}

// RotateKey handles POST /admin/clients/{id}/rotate-key.
func (h *AdminHandler) RotateKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{errIDRequired})
		return
	}

	// Verify client exists
	client, err := h.store.GetByID(r.Context(), id)
	if err != nil || client == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"client not found"})
		return
	}

	newKey, err := auth.GenerateAPIKey()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"key generation failed"})
		return
	}

	hash := auth.HashAPIKey(newKey)
	prefix := auth.ExtractPrefix(newKey)

	if err := h.store.RotateKey(r.Context(), id, hash, prefix); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"key rotation failed"})
		return
	}

	writeJSON(w, http.StatusOK, RotateKeyResponse{
		ID:            id,
		NewKey:        newKey,
		NewKeyPreview: maskKey(newKey),
	})
}

// maskKey returns first 8 and last 4 characters with ... in between.
func maskKey(key string) string {
	if len(key) < 14 {
		return "****"
	}
	return key[:8] + "..." + key[len(key)-4:]
}

type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
