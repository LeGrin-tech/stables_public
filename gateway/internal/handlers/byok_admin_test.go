package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// mockBYOKAdminStore is a test double for BYOKAdminStore.
type mockBYOKAdminStore struct {
	listAccountsFn  func(ctx context.Context, provider string) ([]models.ProviderAccount, error)
	createAccountFn func(ctx context.Context, a *models.ProviderAccount) error
	getAccountFn    func(ctx context.Context, id int) (*models.ProviderAccount, error)
	deactivateFn    func(ctx context.Context, id int) error
	listBindingsFn  func(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error)
	setBindingFn    func(ctx context.Context, b *models.ClientProviderBinding) error
	deleteBindingFn func(ctx context.Context, clientID, provider string) error
}

func (m *mockBYOKAdminStore) ListAccounts(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
	if m.listAccountsFn != nil {
		return m.listAccountsFn(ctx, provider)
	}
	return nil, nil
}

func (m *mockBYOKAdminStore) CreateAccount(ctx context.Context, a *models.ProviderAccount) error {
	if m.createAccountFn != nil {
		return m.createAccountFn(ctx, a)
	}
	return nil
}

func (m *mockBYOKAdminStore) GetAccount(ctx context.Context, id int) (*models.ProviderAccount, error) {
	if m.getAccountFn != nil {
		return m.getAccountFn(ctx, id)
	}
	return nil, nil
}

func (m *mockBYOKAdminStore) DeactivateAccount(ctx context.Context, id int) error {
	if m.deactivateFn != nil {
		return m.deactivateFn(ctx, id)
	}
	return nil
}

func (m *mockBYOKAdminStore) ListBindings(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error) {
	if m.listBindingsFn != nil {
		return m.listBindingsFn(ctx, clientID)
	}
	return nil, nil
}

func (m *mockBYOKAdminStore) SetBinding(ctx context.Context, b *models.ClientProviderBinding) error {
	if m.setBindingFn != nil {
		return m.setBindingFn(ctx, b)
	}
	return nil
}

func (m *mockBYOKAdminStore) DeleteBinding(ctx context.Context, clientID, provider string) error {
	if m.deleteBindingFn != nil {
		return m.deleteBindingFn(ctx, clientID, provider)
	}
	return nil
}

// --- Nil-store / early-exit cases (existing) ---

func TestBYOKAdminHandler_NilStore(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	if h == nil {
		t.Fatal("expected non-nil handler")
	}
}

func TestBYOKAdminHandler_CreateAccount_InvalidJSON(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", strings.NewReader("{bad"))
	w := httptest.NewRecorder()
	h.CreateAccount(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_CreateAccount_MissingFields(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", strings.NewReader(`{"provider":"openai"}`))
	w := httptest.NewRecorder()
	h.CreateAccount(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_CreateAccount_BadOwner(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts",
		strings.NewReader(`{"provider":"openai","label":"test","credential_owner":"bad"}`))
	w := httptest.NewRecorder()
	h.CreateAccount(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_GetAccount_BadID(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts/abc", nil)
	req.SetPathValue("id", "abc")
	w := httptest.NewRecorder()
	h.GetAccount(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_DeactivateAccount_BadID(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts/abc/deactivate", nil)
	req.SetPathValue("id", "abc")
	w := httptest.NewRecorder()
	h.DeactivateAccount(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_SetBinding_InvalidJSON(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPut, "/admin/clients/123/provider-bindings/openai", strings.NewReader("{bad"))
	req.SetPathValue("id", "123")
	req.SetPathValue("provider", "openai")
	w := httptest.NewRecorder()
	h.SetBinding(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestBYOKAdminHandler_SetBinding_MissingAccountID(t *testing.T) {
	h := NewBYOKAdminHandler(nil)
	req := httptest.NewRequest(http.MethodPut, "/admin/clients/123/provider-bindings/openai", strings.NewReader(`{}`))
	req.SetPathValue("id", "123")
	req.SetPathValue("provider", "openai")
	w := httptest.NewRecorder()
	h.SetBinding(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

// --- ListAccounts ---

func TestListAccounts_Success(t *testing.T) {
	accounts := []models.ProviderAccount{
		{ID: 1, Provider: "openai", Label: "primary"},
		{ID: 2, Provider: "anthropic", Label: "secondary"},
	}
	m := &mockBYOKAdminStore{
		listAccountsFn: func(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
			return accounts, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts", nil)

	h.ListAccounts(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var got []models.ProviderAccount
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("len(got) = %d, want 2", len(got))
	}
}

func TestListAccounts_FilteredByProvider(t *testing.T) {
	m := &mockBYOKAdminStore{
		listAccountsFn: func(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
			if provider != "openai" {
				t.Errorf("provider = %q, want %q", provider, "openai")
			}
			return []models.ProviderAccount{{ID: 1, Provider: "openai", Label: "primary"}}, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts?provider=openai", nil)

	h.ListAccounts(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestListAccounts_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		listAccountsFn: func(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
			return nil, errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts", nil)

	h.ListAccounts(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestListAccounts_NilReturnsEmptySlice(t *testing.T) {
	m := &mockBYOKAdminStore{
		listAccountsFn: func(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
			return nil, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts", nil)

	h.ListAccounts(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var got []models.ProviderAccount
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got == nil {
		t.Error("got nil, want empty slice")
	}
}

// --- CreateAccount ---

func TestCreateAccount_Success(t *testing.T) {
	var created *models.ProviderAccount
	m := &mockBYOKAdminStore{
		createAccountFn: func(ctx context.Context, a *models.ProviderAccount) error {
			created = a
			a.ID = 5
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider":"openai","label":"primary"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")

	h.CreateAccount(w, r)

	if w.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", w.Code, http.StatusCreated)
	}
	if created == nil {
		t.Fatal("createAccountFn not called")
	}
	if created.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", created.Provider, "openai")
	}
	if created.Label != "primary" {
		t.Errorf("Label = %q, want %q", created.Label, "primary")
	}
	if !created.IsActive {
		t.Error("IsActive = false, want true")
	}
}

func TestCreateAccount_DefaultCredentialOwnerHouse(t *testing.T) {
	var created *models.ProviderAccount
	m := &mockBYOKAdminStore{
		createAccountFn: func(ctx context.Context, a *models.ProviderAccount) error {
			created = a
			a.ID = 1
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider":"openai","label":"primary"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")

	h.CreateAccount(w, r)

	if created.CredentialOwner != models.CredentialOwnerHouse {
		t.Errorf("CredentialOwner = %q, want %q", created.CredentialOwner, models.CredentialOwnerHouse)
	}
}

func TestCreateAccount_ValidClientCredentialOwner(t *testing.T) {
	var created *models.ProviderAccount
	m := &mockBYOKAdminStore{
		createAccountFn: func(ctx context.Context, a *models.ProviderAccount) error {
			created = a
			a.ID = 1
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider":"openai","label":"primary","credential_owner":"client"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")

	h.CreateAccount(w, r)

	if w.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d", w.Code, http.StatusCreated)
	}
	if created.CredentialOwner != models.CredentialOwnerClient {
		t.Errorf("CredentialOwner = %q, want %q", created.CredentialOwner, models.CredentialOwnerClient)
	}
}

func TestCreateAccount_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		createAccountFn: func(ctx context.Context, a *models.ProviderAccount) error {
			return errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider":"openai","label":"primary"}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")

	h.CreateAccount(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// --- GetAccount ---

func TestGetAccount_Success(t *testing.T) {
	acct := &models.ProviderAccount{ID: 1, Provider: "openai", Label: "primary"}
	m := &mockBYOKAdminStore{
		getAccountFn: func(ctx context.Context, id int) (*models.ProviderAccount, error) {
			if id != 1 {
				t.Errorf("id = %d, want 1", id)
			}
			return acct, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts/1", nil)
	req.SetPathValue("id", "1")

	h.GetAccount(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestGetAccount_NotFound(t *testing.T) {
	m := &mockBYOKAdminStore{
		getAccountFn: func(ctx context.Context, id int) (*models.ProviderAccount, error) {
			return nil, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts/99", nil)
	req.SetPathValue("id", "99")

	h.GetAccount(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestGetAccount_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		getAccountFn: func(ctx context.Context, id int) (*models.ProviderAccount, error) {
			return nil, errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/provider-accounts/1", nil)
	req.SetPathValue("id", "1")

	h.GetAccount(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// --- DeactivateAccount ---

func TestDeactivateAccount_Success(t *testing.T) {
	m := &mockBYOKAdminStore{
		deactivateFn: func(ctx context.Context, id int) error {
			if id != 3 {
				t.Errorf("id = %d, want 3", id)
			}
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts/3/deactivate", nil)
	req.SetPathValue("id", "3")

	h.DeactivateAccount(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestDeactivateAccount_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		deactivateFn: func(ctx context.Context, id int) error {
			return errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/provider-accounts/1/deactivate", nil)
	req.SetPathValue("id", "1")

	h.DeactivateAccount(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// --- ListBindings ---

func TestListBindings_Success(t *testing.T) {
	bindings := []models.ClientProviderBinding{
		{ID: 1, ClientID: "client-1", Provider: "openai", ProviderAccountID: 5},
	}
	m := &mockBYOKAdminStore{
		listBindingsFn: func(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error) {
			if clientID != "client-1" {
				t.Errorf("clientID = %q, want %q", clientID, "client-1")
			}
			return bindings, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1/provider-bindings", nil)
	req.SetPathValue("id", "client-1")

	h.ListBindings(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestListBindings_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		listBindingsFn: func(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error) {
			return nil, errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1/provider-bindings", nil)
	req.SetPathValue("id", "client-1")

	h.ListBindings(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestListBindings_NilReturnsEmptySlice(t *testing.T) {
	m := &mockBYOKAdminStore{
		listBindingsFn: func(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error) {
			return nil, nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1/provider-bindings", nil)
	req.SetPathValue("id", "client-1")

	h.ListBindings(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var got []models.ClientProviderBinding
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got == nil {
		t.Error("got nil, want empty slice")
	}
}

// --- SetBinding ---

func TestSetBinding_Success(t *testing.T) {
	var saved *models.ClientProviderBinding
	m := &mockBYOKAdminStore{
		setBindingFn: func(ctx context.Context, b *models.ClientProviderBinding) error {
			saved = b
			b.ID = 10
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider_account_id":5}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/admin/clients/client-1/provider-bindings/openai", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("id", "client-1")
	r.SetPathValue("provider", "openai")

	h.SetBinding(w, r)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if saved == nil {
		t.Fatal("setBindingFn not called")
	}
	if saved.ClientID != "client-1" {
		t.Errorf("ClientID = %q, want %q", saved.ClientID, "client-1")
	}
	if saved.Provider != "openai" {
		t.Errorf("Provider = %q, want %q", saved.Provider, "openai")
	}
	if saved.ProviderAccountID != 5 {
		t.Errorf("ProviderAccountID = %d, want 5", saved.ProviderAccountID)
	}
}

func TestSetBinding_NegativeProviderAccountID(t *testing.T) {
	m := &mockBYOKAdminStore{}
	h := NewBYOKAdminHandler(m)
	body := `{"provider_account_id":-1}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/admin/clients/123/provider-bindings/openai", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("id", "123")
	r.SetPathValue("provider", "openai")

	h.SetBinding(w, r)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestSetBinding_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		setBindingFn: func(ctx context.Context, b *models.ClientProviderBinding) error {
			return errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	body := `{"provider_account_id":5}`
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/admin/clients/client-1/provider-bindings/openai", bytes.NewReader([]byte(body)))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("id", "client-1")
	r.SetPathValue("provider", "openai")

	h.SetBinding(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// --- DeleteBinding ---

func TestDeleteBinding_Success(t *testing.T) {
	m := &mockBYOKAdminStore{
		deleteBindingFn: func(ctx context.Context, clientID, provider string) error {
			if clientID != "client-1" {
				t.Errorf("clientID = %q, want %q", clientID, "client-1")
			}
			if provider != "openai" {
				t.Errorf("provider = %q, want %q", provider, "openai")
			}
			return nil
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/admin/clients/client-1/provider-bindings/openai", nil)
	req.SetPathValue("id", "client-1")
	req.SetPathValue("provider", "openai")

	h.DeleteBinding(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestDeleteBinding_StoreError(t *testing.T) {
	m := &mockBYOKAdminStore{
		deleteBindingFn: func(ctx context.Context, clientID, provider string) error {
			return errors.New("db error")
		},
	}
	h := NewBYOKAdminHandler(m)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/admin/clients/client-1/provider-bindings/openai", nil)
	req.SetPathValue("id", "client-1")
	req.SetPathValue("provider", "openai")

	h.DeleteBinding(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}
