package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// BYOKAdminStore is the interface for BYOK admin persistence operations.
type BYOKAdminStore interface {
	ListAccounts(ctx context.Context, provider string) ([]models.ProviderAccount, error)
	CreateAccount(ctx context.Context, a *models.ProviderAccount) error
	GetAccount(ctx context.Context, id int) (*models.ProviderAccount, error)
	DeactivateAccount(ctx context.Context, id int) error
	ListBindings(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error)
	SetBinding(ctx context.Context, b *models.ClientProviderBinding) error
	DeleteBinding(ctx context.Context, clientID, provider string) error
}

// BYOKAdminHandler manages provider accounts and client bindings.
type BYOKAdminHandler struct {
	store BYOKAdminStore
}

// NewBYOKAdminHandler creates a BYOK admin handler.
func NewBYOKAdminHandler(s BYOKAdminStore) *BYOKAdminHandler {
	return &BYOKAdminHandler{store: s}
}

// ListAccounts handles GET /admin/provider-accounts.
func (h *BYOKAdminHandler) ListAccounts(w http.ResponseWriter, r *http.Request) {
	provider := r.URL.Query().Get("provider")
	accounts, err := h.store.ListAccounts(r.Context(), provider)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	if accounts == nil {
		accounts = []models.ProviderAccount{}
	}
	writeJSON(w, http.StatusOK, accounts)
}

// CreateAccount handles POST /admin/provider-accounts.
func (h *BYOKAdminHandler) CreateAccount(w http.ResponseWriter, r *http.Request) {
	var a models.ProviderAccount
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON"})
		return
	}
	if a.Provider == "" || a.Label == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"provider and label are required"})
		return
	}
	if a.CredentialOwner == "" {
		a.CredentialOwner = models.CredentialOwnerHouse
	}
	if a.CredentialOwner != models.CredentialOwnerHouse && a.CredentialOwner != models.CredentialOwnerClient {
		writeJSON(w, http.StatusBadRequest, errorBody{"credential_owner must be 'house' or 'client'"})
		return
	}
	a.IsActive = true
	if err := h.store.CreateAccount(r.Context(), &a); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, a)
}

// GetAccount handles GET /admin/provider-accounts/{id}.
func (h *BYOKAdminHandler) GetAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid account id"})
		return
	}
	a, err := h.store.GetAccount(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	if a == nil {
		writeJSON(w, http.StatusNotFound, errorBody{"account not found"})
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// DeactivateAccount handles POST /admin/provider-accounts/{id}/deactivate.
func (h *BYOKAdminHandler) DeactivateAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid account id"})
		return
	}
	if err := h.store.DeactivateAccount(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deactivated"})
}

// ListBindings handles GET /admin/clients/{id}/provider-bindings.
func (h *BYOKAdminHandler) ListBindings(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	bindings, err := h.store.ListBindings(r.Context(), clientID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	if bindings == nil {
		bindings = []models.ClientProviderBinding{}
	}
	writeJSON(w, http.StatusOK, bindings)
}

// SetBinding handles PUT /admin/clients/{id}/provider-bindings/{provider}.
func (h *BYOKAdminHandler) SetBinding(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	provider := r.PathValue("provider")

	var body struct {
		ProviderAccountID int `json:"provider_account_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON"})
		return
	}
	if body.ProviderAccountID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorBody{"provider_account_id is required"})
		return
	}

	b := &models.ClientProviderBinding{
		ClientID:          clientID,
		Provider:          provider,
		ProviderAccountID: body.ProviderAccountID,
	}
	if err := h.store.SetBinding(r.Context(), b); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// DeleteBinding handles DELETE /admin/clients/{id}/provider-bindings/{provider}.
func (h *BYOKAdminHandler) DeleteBinding(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	provider := r.PathValue("provider")
	if err := h.store.DeleteBinding(r.Context(), clientID, provider); err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
