package byok

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// mockStore implements AccountStore for testing.
type mockStore struct {
	binding      *models.ClientProviderBinding
	bindErr      error
	account      *models.ProviderAccount
	accErr       error
	bindingCalls int
}

func (m *mockStore) GetBindingForProvider(_ context.Context, _, _ string) (*models.ClientProviderBinding, error) {
	m.bindingCalls++
	return m.binding, m.bindErr
}

func (m *mockStore) GetAccount(_ context.Context, _ int) (*models.ProviderAccount, error) {
	return m.account, m.accErr
}

func TestResolve_NoBinding(t *testing.T) {
	r := NewResolver(&mockStore{})
	cred, err := r.Resolve(context.Background(), "client-1", "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred != nil {
		t.Fatal("expected nil credential when no binding exists")
	}
}

func TestResolve_EmptyClientIDSkipsBindingLookup(t *testing.T) {
	store := &mockStore{bindErr: errors.New(`pq: invalid input syntax for type uuid: ""`)}
	r := NewResolver(store)

	cred, err := r.Resolve(context.Background(), "", "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred != nil {
		t.Fatal("expected nil credential for empty client ID")
	}
	if store.bindingCalls != 0 {
		t.Fatalf("binding lookup calls = %d, want 0", store.bindingCalls)
	}
}

func TestResolve_BindingLookupError(t *testing.T) {
	r := NewResolver(&mockStore{bindErr: errors.New("db down")})
	_, err := r.Resolve(context.Background(), "client-1", "openai")
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestResolve_AccountNotFound(t *testing.T) {
	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 42},
		account: nil,
	})
	_, err := r.Resolve(context.Background(), "client-1", "openai")
	if err == nil {
		t.Fatal("expected error for missing account")
	}
}

func TestResolve_InactiveAccount(t *testing.T) {
	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 1},
		account: &models.ProviderAccount{ID: 1, IsActive: false, EnvVarName: "TEST_KEY"},
	})
	cred, err := r.Resolve(context.Background(), "client-1", "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred != nil {
		t.Fatal("expected nil credential for inactive account")
	}
}

func TestResolve_EmptyEnvVar(t *testing.T) {
	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 1},
		account: &models.ProviderAccount{ID: 1, IsActive: true, EnvVarName: ""},
	})
	_, err := r.Resolve(context.Background(), "client-1", "openai")
	if err == nil {
		t.Fatal("expected error for empty env_var_name")
	}
}

func TestResolve_EnvVarNotSet(t *testing.T) {
	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 1},
		account: &models.ProviderAccount{ID: 1, IsActive: true, EnvVarName: "BYOK_TEST_NONEXISTENT_12345"},
	})
	os.Unsetenv("BYOK_TEST_NONEXISTENT_12345")
	_, err := r.Resolve(context.Background(), "client-1", "openai")
	if err == nil {
		t.Fatal("expected error for unset env var")
	}
}

func TestResolve_Success(t *testing.T) {
	const envVar = "BYOK_TEST_RESOLVE_KEY"
	os.Setenv(envVar, "test-key-006")
	defer os.Unsetenv(envVar)

	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 7},
		account: &models.ProviderAccount{
			ID:              7,
			Provider:        "openai",
			CredentialOwner: "client",
			EnvVarName:      envVar,
			IsActive:        true,
		},
	})

	cred, err := r.Resolve(context.Background(), "client-1", "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred == nil {
		t.Fatal("expected credential")
	}
	if cred.APIKey != "test-key-006" {
		t.Errorf("api key = %q, want test-key-006", cred.APIKey)
	}
	if cred.Owner != "client" {
		t.Errorf("owner = %q, want client", cred.Owner)
	}
	if cred.AccountID != 7 {
		t.Errorf("account id = %d, want 7", cred.AccountID)
	}
	if !cred.IsPaid {
		t.Error("expected IsPaid=true for BYOK")
	}
}

func TestResolve_HouseCredential(t *testing.T) {
	const envVar = "BYOK_TEST_HOUSE_KEY"
	os.Setenv(envVar, "test-key-007")
	defer os.Unsetenv(envVar)

	r := NewResolver(&mockStore{
		binding: &models.ClientProviderBinding{ProviderAccountID: 3},
		account: &models.ProviderAccount{
			ID:              3,
			Provider:        "anthropic",
			CredentialOwner: "house",
			EnvVarName:      envVar,
			IsActive:        true,
		},
	})

	cred, err := r.Resolve(context.Background(), "client-1", "anthropic")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred == nil {
		t.Fatal("expected credential")
	}
	if cred.Owner != "house" {
		t.Errorf("owner = %q, want house", cred.Owner)
	}
}
