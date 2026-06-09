package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// ProviderAccountStore handles persistence for provider accounts and client bindings.
type ProviderAccountStore struct {
	db *sql.DB
}

// NewProviderAccountStore creates a ProviderAccountStore.
func NewProviderAccountStore(db *sql.DB) *ProviderAccountStore {
	return &ProviderAccountStore{db: db}
}

// CreateAccount inserts a new provider account.
func (s *ProviderAccountStore) CreateAccount(ctx context.Context, a *models.ProviderAccount) error {
	const q = `INSERT INTO provider_accounts (provider, label, credential_owner, env_var_name, is_active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, created_at, updated_at`
	return s.db.QueryRowContext(ctx, q,
		a.Provider, a.Label, a.CredentialOwner, nilIfEmpty(a.EnvVarName), a.IsActive,
	).Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt)
}

// ListAccounts returns all provider accounts, optionally filtered by provider.
func (s *ProviderAccountStore) ListAccounts(ctx context.Context, provider string) ([]models.ProviderAccount, error) {
	var q string
	var args []interface{}
	if provider != "" {
		q = `SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
			FROM provider_accounts WHERE provider = $1 ORDER BY id`
		args = append(args, provider)
	} else {
		q = `SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
			FROM provider_accounts ORDER BY id`
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer rows.Close()

	var accounts []models.ProviderAccount
	for rows.Next() {
		var a models.ProviderAccount
		if err := rows.Scan(&a.ID, &a.Provider, &a.Label, &a.CredentialOwner, &a.EnvVarName, &a.IsActive, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		accounts = append(accounts, a)
	}
	return accounts, rows.Err()
}

// GetAccount returns a single provider account by ID.
func (s *ProviderAccountStore) GetAccount(ctx context.Context, id int) (*models.ProviderAccount, error) {
	const q = `SELECT id, provider, label, credential_owner, COALESCE(env_var_name,''), is_active, created_at, updated_at
		FROM provider_accounts WHERE id = $1`
	a := &models.ProviderAccount{}
	err := s.db.QueryRowContext(ctx, q, id).Scan(
		&a.ID, &a.Provider, &a.Label, &a.CredentialOwner, &a.EnvVarName, &a.IsActive, &a.CreatedAt, &a.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// DeactivateAccount marks a provider account as inactive.
func (s *ProviderAccountStore) DeactivateAccount(ctx context.Context, id int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE provider_accounts SET is_active = false, updated_at = NOW() WHERE id = $1`, id)
	return err
}

// SetBinding creates or replaces a client→provider→account binding.
func (s *ProviderAccountStore) SetBinding(ctx context.Context, b *models.ClientProviderBinding) error {
	const q = `INSERT INTO client_provider_bindings (client_id, provider, provider_account_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (client_id, provider) DO UPDATE SET provider_account_id = EXCLUDED.provider_account_id
		RETURNING id, created_at`
	return s.db.QueryRowContext(ctx, q,
		b.ClientID, b.Provider, b.ProviderAccountID,
	).Scan(&b.ID, &b.CreatedAt)
}

// ListBindings returns all provider bindings for a client.
func (s *ProviderAccountStore) ListBindings(ctx context.Context, clientID string) ([]models.ClientProviderBinding, error) {
	const q = `SELECT id, client_id, provider, provider_account_id, created_at
		FROM client_provider_bindings WHERE client_id = $1 ORDER BY provider`
	rows, err := s.db.QueryContext(ctx, q, clientID)
	if err != nil {
		return nil, fmt.Errorf("list bindings: %w", err)
	}
	defer rows.Close()

	var bindings []models.ClientProviderBinding
	for rows.Next() {
		var b models.ClientProviderBinding
		if err := rows.Scan(&b.ID, &b.ClientID, &b.Provider, &b.ProviderAccountID, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan binding: %w", err)
		}
		bindings = append(bindings, b)
	}
	return bindings, rows.Err()
}

// GetBindingForProvider returns the specific account binding for a client+provider pair.
func (s *ProviderAccountStore) GetBindingForProvider(ctx context.Context, clientID, provider string) (*models.ClientProviderBinding, error) {
	const q = `SELECT id, client_id, provider, provider_account_id, created_at
		FROM client_provider_bindings WHERE client_id = $1 AND provider = $2`
	b := &models.ClientProviderBinding{}
	err := s.db.QueryRowContext(ctx, q, clientID, provider).Scan(
		&b.ID, &b.ClientID, &b.Provider, &b.ProviderAccountID, &b.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get binding: %w", err)
	}
	return b, nil
}

// DeleteBinding removes a client→provider binding.
func (s *ProviderAccountStore) DeleteBinding(ctx context.Context, clientID, provider string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM client_provider_bindings WHERE client_id = $1 AND provider = $2`, clientID, provider)
	return err
}
