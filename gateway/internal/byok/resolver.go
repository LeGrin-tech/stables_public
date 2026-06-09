package byok

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/models"
)

const errPrefix = "byok"

var errInactiveAccount = errors.New("account is inactive")

// AccountStore is the subset of ProviderAccountStore needed for credential resolution.
type AccountStore interface {
	GetBindingForProvider(ctx context.Context, clientID, provider string) (*models.ClientProviderBinding, error)
	GetAccount(ctx context.Context, id int) (*models.ProviderAccount, error)
}

// Credential holds a resolved BYOK API key and its metadata.
type Credential struct {
	APIKey    string
	Owner     string // "house" or "client"
	AccountID int
	IsPaid    bool // BYOK credentials are always paid (real API key)
}

// Resolver resolves BYOK credentials for a (clientID, provider) pair.
// Returns nil credential (no error) when no binding exists — caller falls back to default routing.
type Resolver struct {
	store AccountStore
}

// NewResolver creates a credential resolver backed by the given store.
func NewResolver(store AccountStore) *Resolver {
	return &Resolver{store: store}
}

// Resolve looks up the BYOK credential for a client+provider pair.
// Returns (nil, nil) if no binding exists — this is the normal "no BYOK" path.
func (r *Resolver) Resolve(ctx context.Context, clientID, provider string) (*Credential, error) {
	if strings.TrimSpace(clientID) == "" {
		return nil, nil
	}
	binding, err := r.fetchBinding(ctx, clientID, provider)
	if err != nil {
		return nil, err
	}
	if binding == nil {
		return nil, nil
	}

	account, err := r.store.GetAccount(ctx, binding.ProviderAccountID)
	if err != nil {
		return nil, fmt.Errorf("%s lookup account %d: %w", errPrefix, binding.ProviderAccountID, err)
	}
	if account == nil {
		return nil, fmt.Errorf("%s account %d not found for binding", errPrefix, binding.ProviderAccountID)
	}

	if err := r.validateAccount(account); err != nil {
		if errors.Is(err, errInactiveAccount) {
			return nil, nil // inactive account treated as no BYOK
		}
		return nil, err
	}

	apiKey := os.Getenv(account.EnvVarName)
	if apiKey == "" {
		return nil, fmt.Errorf("%s env var %s is empty for account %d", errPrefix, account.EnvVarName, account.ID)
	}

	return &Credential{
		APIKey:    apiKey,
		Owner:     account.CredentialOwner,
		AccountID: account.ID,
		IsPaid:    true,
	}, nil
}

// fetchBinding retrieves the binding for the given client+provider pair.
// Returns (nil, nil) when no binding exists.
func (r *Resolver) fetchBinding(ctx context.Context, clientID, provider string) (*models.ClientProviderBinding, error) {
	binding, err := r.store.GetBindingForProvider(ctx, clientID, provider)
	if err != nil {
		return nil, fmt.Errorf("%s lookup binding: %w", errPrefix, err)
	}
	return binding, nil
}

// validateAccount checks that the account is active and has a non-empty env var name.
// Returns nil for a valid account.
// Returns errInactiveAccount when the account is not active (caller should treat as no BYOK).
// Returns a descriptive error for other validation failures.
func (r *Resolver) validateAccount(account *models.ProviderAccount) error {
	if !account.IsActive {
		return errInactiveAccount
	}
	if account.EnvVarName == "" {
		return fmt.Errorf("%s account %d has no env_var_name", errPrefix, account.ID)
	}
	return nil
}
