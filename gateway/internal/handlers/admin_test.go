package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/models"
)

// S1192: deduplicate repeated string literals
const (
	testClientID      = "client-1"
	testClientName    = "Acme"
	testClientUpdated = "Updated"
	testStoreErrBoom  = "boom"
	testClientIDABC   = "abc"
)

type fakeAdminStore struct {
	createErr     error
	listErr       error
	listClients   []*models.Client
	getErr        error
	getClient     *models.Client
	updateErr     error
	updatedClient *models.Client
	deactivateErr error
	rotateErr     error

	createdClient  *models.Client
	createdKeyHash string
	updatedID      string
	updatedPatch   models.ClientPatch
	deactivatedID  string
	rotatedID      string
	rotatedHash    string
	rotatedPrefix  string
}

func (f *fakeAdminStore) Create(_ context.Context, c *models.Client, keyHash string) error {
	f.createdClient = c
	f.createdKeyHash = keyHash
	if f.createErr != nil {
		return f.createErr
	}
	if c.ID == "" {
		c.ID = testClientID
	}
	return nil
}

func (f *fakeAdminStore) List(context.Context) ([]*models.Client, error) {
	return f.listClients, f.listErr
}

func (f *fakeAdminStore) GetByID(_ context.Context, id string) (*models.Client, error) {
	if f.updatedClient != nil && id == f.updatedClient.ID {
		return f.updatedClient, f.getErr
	}
	return f.getClient, f.getErr
}

func (f *fakeAdminStore) Update(_ context.Context, id string, patch models.ClientPatch) error {
	f.updatedID = id
	f.updatedPatch = patch
	return f.updateErr
}

func (f *fakeAdminStore) Deactivate(_ context.Context, id string) error {
	f.deactivatedID = id
	return f.deactivateErr
}

func (f *fakeAdminStore) RotateKey(_ context.Context, id, newHash, newPrefix string) error {
	f.rotatedID = id
	f.rotatedHash = newHash
	f.rotatedPrefix = newPrefix
	return f.rotateErr
}

func TestCreateClient_MissingName(t *testing.T) {
	h := &AdminHandler{store: nil} // store not called if validation fails
	body := `{"allowed_providers":["openai-api"]}`
	req := httptest.NewRequest(http.MethodPost, "/admin/clients", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.CreateClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected error message")
	}
}

func TestCreateClient_InvalidJSON(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients", strings.NewReader("not json"))
	w := httptest.NewRecorder()

	h.CreateClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestCreateClient_SuccessAppliesDefaults(t *testing.T) {
	store := &fakeAdminStore{}
	h := &AdminHandler{store: store}
	body := `{"name":"Acme","allowed_providers":["anthropic"]}`
	req := httptest.NewRequest(http.MethodPost, "/admin/clients", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.CreateClient(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusCreated, w.Body.String())
	}
	if store.createdClient == nil {
		t.Fatal("expected client to be persisted")
	}
	if store.createdClient.Name != testClientName {
		t.Errorf("created name = %q, want Acme", store.createdClient.Name)
	}
	if store.createdClient.PreferredProvider != "auto" {
		t.Errorf("preferred provider = %q, want auto", store.createdClient.PreferredProvider)
	}
	if store.createdClient.RateLimitRPM != 60 {
		t.Errorf("rate limit = %d, want 60", store.createdClient.RateLimitRPM)
	}
	if !store.createdClient.IsActive {
		t.Error("expected created client to be active")
	}
	if store.createdClient.APIKeyPrefix == "" {
		t.Error("expected api key prefix to be set")
	}
	if store.createdKeyHash == "" {
		t.Error("expected api key hash to be stored")
	}

	var resp CreateClientResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.APIKey == "" {
		t.Fatal("expected api key in response")
	}
	if got := auth.ExtractPrefix(resp.APIKey); got != store.createdClient.APIKeyPrefix {
		t.Errorf("api key prefix = %q, want %q", store.createdClient.APIKeyPrefix, got)
	}
}

func TestCreateClient_StoreError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{createErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients", strings.NewReader(`{"name":"Acme"}`))
	w := httptest.NewRecorder()

	h.CreateClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestGetClient_MissingID(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/", nil)
	w := httptest.NewRecorder()

	h.GetClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestListClients_NilBecomesEmptyArray(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{}}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients", nil)
	w := httptest.NewRecorder()

	h.ListClients(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("body = %s, want []", w.Body.String())
	}
}

func TestListClients_StoreError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{listErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients", nil)
	w := httptest.NewRecorder()

	h.ListClients(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestGetClient_Success(t *testing.T) {
	client := &models.Client{ID: testClientID, Name: testClientName}
	h := &AdminHandler{store: &fakeAdminStore{getClient: client}}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1", nil)
	req.SetPathValue("id", testClientID)
	w := httptest.NewRecorder()

	h.GetClient(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var got models.Client
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != client.ID || got.Name != client.Name {
		t.Errorf("got client = %+v, want %+v", got, *client)
	}
}

func TestGetClient_NotFound(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{}}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/missing", nil)
	req.SetPathValue("id", "missing")
	w := httptest.NewRecorder()

	h.GetClient(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestGetClient_LookupError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{getErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1", nil)
	req.SetPathValue("id", testClientID)
	w := httptest.NewRecorder()

	h.GetClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestRotateKey_MissingID(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients//rotate-key", nil)
	w := httptest.NewRecorder()
	h.RotateKey(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestRotateKey_Success(t *testing.T) {
	client := &models.Client{ID: testClientID, Name: testClientName, IsActive: true}
	store := &fakeAdminStore{getClient: client}
	h := &AdminHandler{store: store}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients/client-1/rotate-key", nil)
	req.SetPathValue("id", testClientID)
	w := httptest.NewRecorder()

	h.RotateKey(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	if store.rotatedID != testClientID || store.rotatedHash == "" || store.rotatedPrefix == "" {
		t.Errorf("rotate inputs = id:%q hash:%q prefix:%q", store.rotatedID, store.rotatedHash, store.rotatedPrefix)
	}
	var resp RotateKeyResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.ID != testClientID || resp.NewKey == "" || resp.NewKeyPreview == "" {
		t.Errorf("unexpected response: %+v", resp)
	}
	if got := auth.ExtractPrefix(resp.NewKey); got != store.rotatedPrefix {
		t.Errorf("rotated prefix = %q, want %q", store.rotatedPrefix, got)
	}
}

func TestRotateKey_ClientNotFound(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{}}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients/missing/rotate-key", nil)
	req.SetPathValue("id", "missing")
	w := httptest.NewRecorder()

	h.RotateKey(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestRotateKey_RotateError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{
		getClient: &models.Client{ID: testClientID, IsActive: true},
		rotateErr: errors.New(testStoreErrBoom),
	}}
	req := httptest.NewRequest(http.MethodPost, "/admin/clients/client-1/rotate-key", nil)
	req.SetPathValue("id", testClientID)
	w := httptest.NewRecorder()

	h.RotateKey(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMaskKey(t *testing.T) {
	tests := []struct {
		key  string
		want string
	}{
		{"llmr_abc123def456ghi789", "llmr_abc...i789"},
		{"short", "****"},
		{"", "****"},
		{"exactly14chars", "exactly1...hars"},
	}
	for _, tt := range tests {
		got := maskKey(tt.key)
		if got != tt.want {
			t.Errorf("maskKey(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, http.StatusOK, map[string]string{"hello": "world"})

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content-type = %q, want application/json", ct)
	}

	var body map[string]string
	json.Unmarshal(w.Body.Bytes(), &body)
	if body["hello"] != "world" {
		t.Errorf("body = %v", body)
	}
}

// SECTION: 7b — UpdateClient patch validation

func TestUpdateClient_MissingID(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	h.UpdateClient(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestUpdateClient_InvalidJSON(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(`not json`))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d; body: %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected error message")
	}
}

func TestUpdateClient_NegativeRateLimitRPM(t *testing.T) {
	h := &AdminHandler{store: nil}
	body := `{"rate_limit_rpm": -1}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(body))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()
	h.UpdateClient(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d; body: %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected validation error message")
	}
}

func TestUpdateClient_Success(t *testing.T) {
	store := &fakeAdminStore{
		updatedClient: &models.Client{ID: testClientIDABC, Name: testClientUpdated, RateLimitRPM: 99},
	}
	h := &AdminHandler{store: store}
	body := `{"name":"Updated","rate_limit_rpm":99}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(body))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	if store.updatedID != testClientIDABC {
		t.Errorf("updated id = %q, want abc", store.updatedID)
	}
	if store.updatedPatch.Name != "Updated" || store.updatedPatch.RateLimitRPM != 99 {
		t.Errorf("unexpected patch: %+v", store.updatedPatch)
	}
}

func TestUpdateClient_UpdateError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{updateErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(`{"name":"Updated"}`))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestUpdateClient_FetchAfterUpdateFailure(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{getErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(`{"name":"Updated"}`))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestUpdateClient_FetchAfterUpdateReturnsNilClient(t *testing.T) {
	// Store returns no error on Update but GetByID returns nil client
	store := &fakeAdminStore{
		updatedClient: nil, // explicitly nil, not an error
	}
	h := &AdminHandler{store: store}
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(`{"name":"Updated"}`))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d; body: %s", w.Code, http.StatusInternalServerError, w.Body.String())
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected error message")
	}
}

func TestUpdateClient_BlankName(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{}}
	// Name that trims to empty: non-empty but whitespace-only
	body := `{"name":"   "}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(body))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d; body: %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected error message")
	}
}

func TestUpdateClient_AllowedModelsPropagation(t *testing.T) {
	store := &fakeAdminStore{
		updatedClient: &models.Client{ID: testClientIDABC, AllowedModels: []string{"openai/gpt-4", "anthropic/claude-3-opus"}},
	}
	h := &AdminHandler{store: store}
	body := `{"allowed_models":["openai/gpt-4","anthropic/claude-3-opus"]}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/clients/abc", strings.NewReader(body))
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.UpdateClient(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", w.Code, http.StatusOK, w.Body.String())
	}
	if len(store.updatedPatch.AllowedModels) != 2 || store.updatedPatch.AllowedModels[0] != "openai/gpt-4" {
		t.Errorf("AllowedModels = %v, want [openai/gpt-4 anthropic/claude-3-opus]", store.updatedPatch.AllowedModels)
	}
}

func TestDeactivateClient_MissingID(t *testing.T) {
	h := &AdminHandler{store: nil}
	req := httptest.NewRequest(http.MethodDelete, "/admin/clients/", nil)
	w := httptest.NewRecorder()

	h.DeactivateClient(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
	var resp errorBody
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error != errIDRequired {
		t.Errorf("error = %q, want %q", resp.Error, errIDRequired)
	}
}

func TestDeactivateClient_Success(t *testing.T) {
	store := &fakeAdminStore{}
	h := &AdminHandler{store: store}
	req := httptest.NewRequest(http.MethodDelete, "/admin/clients/abc", nil)
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.DeactivateClient(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if store.deactivatedID != testClientIDABC {
		t.Errorf("deactivated id = %q, want abc", store.deactivatedID)
	}
}

func TestDeactivateClient_StoreError(t *testing.T) {
	h := &AdminHandler{store: &fakeAdminStore{deactivateErr: errors.New(testStoreErrBoom)}}
	req := httptest.NewRequest(http.MethodDelete, "/admin/clients/abc", nil)
	req.SetPathValue("id", testClientIDABC)
	w := httptest.NewRecorder()

	h.DeactivateClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}
