package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// stubLookup is a test double for ClientLookup.
type stubLookup struct {
	clients map[string]*models.Client
}

func (s *stubLookup) LookupByKeyHash(_ context.Context, hash string) (*models.Client, error) {
	c, ok := s.clients[hash]
	if !ok {
		return nil, errors.New("not found")
	}
	return c, nil
}

func dummyHash(key string) string { return "hash_" + key }

func makeMiddleware(clients map[string]*models.Client, adminKey string, opts ...Option) func(http.Handler) http.Handler {
	return Middleware(&stubLookup{clients: clients}, adminKey, dummyHash, opts...)
}

func okHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

func TestAuthMiddleware_ValidKey(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{
		"hash_llmr_testkey": {ID: "c1", Name: "Test", IsActive: true},
	}, "")

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := ClientFromContext(r.Context())
		if !ok {
			t.Fatal("client not in context")
		}
		if client.ID != "c1" {
			t.Errorf("client ID = %q, want %q", client.ID, "c1")
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer llmr_testkey")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestAuthMiddleware_InvalidKey(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "")
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer bad_key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}

	var resp errorResponse
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Error == "" {
		t.Error("expected error message in body")
	}
}

func TestAuthMiddleware_MissingHeader(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "")
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestAuthMiddleware_MalformedHeader(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "")
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Basic dXNlcjpwYXNz")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestAuthMiddleware_InactiveClient(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{
		"hash_llmr_inactive": {ID: "c2", Name: "Inactive", IsActive: false},
	}, "")
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer llmr_inactive")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", w.Code, http.StatusForbidden)
	}
}

func TestAuthMiddleware_AdminKey(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "super-secret-admin")
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := ClientFromContext(r.Context())
		if !ok {
			t.Fatal("admin client not in context")
		}
		if client.ID != AdminClientID {
			t.Errorf("admin client ID = %q, want %q", client.ID, AdminClientID)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/admin/clients", nil)
	req.Header.Set("Authorization", "Bearer super-secret-admin")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestAuthMiddleware_AdminKey_CommaSeparated(t *testing.T) {
	// ADMIN_API_KEY supports comma-separated list for multiple admin keys.
	// Each entry must be a token-only value. If composite (token,metadata) is needed,
	// use a separate env var for metadata — do NOT append metadata to ADMIN_API_KEY.
	mw := makeMiddleware(map[string]*models.Client{}, "admin-key-1,admin-key-2")
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := ClientFromContext(r.Context())
		if !ok {
			t.Fatal("admin client not in context")
		}
		if client.ID != AdminClientID {
			t.Errorf("admin client ID = %q, want %q", client.ID, AdminClientID)
		}
		w.WriteHeader(http.StatusOK)
	}))

	// First token matches
	req := httptest.NewRequest(http.MethodPost, "/admin/clients", nil)
	req.Header.Set("Authorization", "Bearer admin-key-1")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (admin-key-1)", w.Code, http.StatusOK)
	}

	// Second token also matches
	req = httptest.NewRequest(http.MethodPost, "/admin/clients", nil)
	req.Header.Set("Authorization", "Bearer admin-key-2")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (admin-key-2)", w.Code, http.StatusOK)
	}

	// Composite value does NOT match any single key
	req = httptest.NewRequest(http.MethodPost, "/admin/clients", nil)
	req.Header.Set("Authorization", "Bearer admin-key-1,admin-key-2")
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d (composite should not match)", w.Code, http.StatusUnauthorized)
	}
}

func TestSplitAdminKeys(t *testing.T) {
	tests := []struct {
		raw  string
		want []string
	}{
		{"", nil},
		{"single-key", []string{"single-key"}},
		{"key1,key2", []string{"key1", "key2"}},
		{"key1, key2", []string{"key1", "key2"}},
		{"key1,key2,key3", []string{"key1", "key2", "key3"}},
		{"key1\tkey2", []string{"key1", "key2"}},
		{"key1\nkey2", []string{"key1", "key2"}},
	}
	for _, tt := range tests {
		got := splitAdminKeys(tt.raw)
		if len(got) != len(tt.want) {
			t.Errorf("splitAdminKeys(%q) len = %d, want %d", tt.raw, len(got), len(tt.want))
			continue
		}
		for i, v := range got {
			if v != tt.want[i] {
				t.Errorf("splitAdminKeys(%q)[%d] = %q, want %q", tt.raw, i, v, tt.want[i])
			}
		}
	}
}

func TestAuthMiddleware_FailOpen_NoHeader(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "", WithFailOpen())
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, ok := ClientFromContext(r.Context())
		if !ok {
			t.Fatal("expected DEFAULT_CLIENT in context")
		}
		if client.ID != DefaultClientID {
			t.Errorf("client ID = %q, want %q", client.ID, DefaultClientID)
		}
		if client.Name != "DEFAULT_CLIENT" {
			t.Errorf("client Name = %q, want DEFAULT_CLIENT", client.Name)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestAuthMiddleware_FailOpen_WithValidKey(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{
		"hash_llmr_real": {ID: "c5", Name: "Real", IsActive: true},
	}, "", WithFailOpen())
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		client, _ := ClientFromContext(r.Context())
		if client.ID != "c5" {
			t.Errorf("client ID = %q, want c5", client.ID)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer llmr_real")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestAuthMiddleware_FailOpen_InvalidKey_Still401(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "", WithFailOpen())
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("Authorization", "Bearer bad_key")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (invalid key should still reject)", w.Code)
	}
}

func TestAuthMiddleware_FailClosed_Default(t *testing.T) {
	mw := makeMiddleware(map[string]*models.Client{}, "")
	handler := mw(http.HandlerFunc(okHandler))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (default is fail-closed)", w.Code)
	}
}

func TestClientContextHelpers(t *testing.T) {
	if client, ok := ClientFromContext(context.Background()); ok || client != nil {
		t.Fatalf("ClientFromContext() = (%+v, %v), want (nil, false)", client, ok)
	}

	want := &models.Client{ID: "c1", Name: "Injected", IsActive: true}
	ctx := WithClient(context.Background(), want)
	got, ok := ClientFromContext(ctx)
	if !ok {
		t.Fatal("expected client in context")
	}
	if got != want {
		t.Fatalf("client = %+v, want %+v", got, want)
	}
}

func TestExtractBearer(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   string
		ok     bool
	}{
		{name: "case insensitive", header: "bearer token-1", want: "token-1", ok: true},
		{name: "trims token", header: "Bearer   token-2  ", want: "token-2", ok: true},
		{name: "missing token", header: "Bearer   ", ok: false},
		{name: "wrong scheme", header: "Basic abc", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", tt.header)

			got, ok := extractBearer(req)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Fatalf("token = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWriteError(t *testing.T) {
	w := httptest.NewRecorder()

	writeError(w, http.StatusForbidden, "denied")

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusForbidden)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}

	var resp errorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "denied" {
		t.Fatalf("error = %q, want denied", resp.Error)
	}
}
