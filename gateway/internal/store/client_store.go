package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// ClientStore provides database operations for clients.
type ClientStore struct {
	db *sql.DB
}

// NewClientStore creates a new ClientStore.
func NewClientStore(db *sql.DB) *ClientStore {
	return &ClientStore{db: db}
}

// Create inserts a new client and returns its ID.
func (s *ClientStore) Create(ctx context.Context, c *models.Client, keyHash string) error {
	const q = `INSERT INTO clients (name, api_key_hash, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, copilot_initiator, observer_enabled, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, created_at, updated_at`
	return s.db.QueryRowContext(ctx, q,
		c.Name, keyHash, c.APIKeyPrefix,
		pq.Array(c.AllowedProviders), pq.Array(c.AllowedModels), c.PreferredProvider,
		c.DefaultModel, c.FallbackChainJSON(), pq.Array(c.StrategiesEnabled),
		c.CostLimitMonthlyUSD, c.RateLimitRPM,
		nilIfEmpty(c.CopilotInitiator), c.ObserverEnabled, true,
	).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
}

// LookupByKeyHash finds a client by their hashed API key.
func (s *ClientStore) LookupByKeyHash(ctx context.Context, hash string) (*models.Client, error) {
	const q = `SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		agency_profiles, is_active, created_at, updated_at
		FROM clients WHERE api_key_hash = $1`
	c := &models.Client{}
	var fallbackJSON []byte
	err := s.db.QueryRowContext(ctx, q, hash).Scan(
		&c.ID, &c.Name, &c.APIKeyPrefix,
		pq.Array(&c.AllowedProviders), pq.Array(&c.AllowedModels), &c.PreferredProvider,
		&c.DefaultModel, &fallbackJSON, pq.Array(&c.StrategiesEnabled),
		&c.CostLimitMonthlyUSD, &c.RateLimitRPM,
		&c.CopilotInitiator, &c.ObserverEnabled,
		pq.Array(&c.AgencyProfiles), &c.IsActive,
		&c.CreatedAt, &c.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup by hash: %w", err)
	}
	c.FallbackChain = models.ParseFallbackChain(fallbackJSON)
	return c, nil
}

// List returns all clients.
func (s *ClientStore) List(ctx context.Context) ([]*models.Client, error) {
	const q = `SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		is_active, created_at, updated_at
		FROM clients ORDER BY created_at DESC`
	rows, err := s.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list clients: %w", err)
	}
	defer rows.Close()

	var clients []*models.Client
	for rows.Next() {
		c := &models.Client{}
		var fallbackJSON []byte
		if err := rows.Scan(
			&c.ID, &c.Name, &c.APIKeyPrefix,
			pq.Array(&c.AllowedProviders), pq.Array(&c.AllowedModels), &c.PreferredProvider,
			&c.DefaultModel, &fallbackJSON, pq.Array(&c.StrategiesEnabled),
			&c.CostLimitMonthlyUSD, &c.RateLimitRPM,
			&c.CopilotInitiator, &c.ObserverEnabled,
			&c.IsActive, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan client: %w", err)
		}
		c.FallbackChain = models.ParseFallbackChain(fallbackJSON)
		clients = append(clients, c)
	}
	return clients, rows.Err()
}

// GetByID returns a single client by ID.
func (s *ClientStore) GetByID(ctx context.Context, id string) (*models.Client, error) {
	const q = `SELECT id, name, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, COALESCE(copilot_initiator, ''), observer_enabled,
		is_active, created_at, updated_at
		FROM clients WHERE id = $1`
	c := &models.Client{}
	var fallbackJSON []byte
	err := s.db.QueryRowContext(ctx, q, id).Scan(
		&c.ID, &c.Name, &c.APIKeyPrefix,
		pq.Array(&c.AllowedProviders), pq.Array(&c.AllowedModels), &c.PreferredProvider,
		&c.DefaultModel, &fallbackJSON, pq.Array(&c.StrategiesEnabled),
		&c.CostLimitMonthlyUSD, &c.RateLimitRPM,
		&c.CopilotInitiator, &c.ObserverEnabled,
		&c.IsActive, &c.CreatedAt, &c.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get by id: %w", err)
	}
	c.FallbackChain = models.ParseFallbackChain(fallbackJSON)
	return c, nil
}

// Update modifies a client's fields. Only non-zero fields in the patch are applied.
func (s *ClientStore) Update(ctx context.Context, id string, patch models.ClientPatch) error {
	var fallbackJSON []byte
	if patch.FallbackChain != nil {
		tmp := &models.Client{FallbackChain: patch.FallbackChain}
		fallbackJSON = tmp.FallbackChainJSON()
	}

	const q = `UPDATE clients SET
		name = COALESCE(NULLIF($2, ''), name),
		allowed_providers = CASE WHEN $3::text[] IS NOT NULL THEN $3 ELSE allowed_providers END,
		allowed_models = CASE WHEN $4::text[] IS NOT NULL THEN $4 ELSE allowed_models END,
		preferred_provider = COALESCE(NULLIF($5, ''), preferred_provider),
		default_model = COALESCE(NULLIF($6, ''), default_model),
		fallback_chain = CASE WHEN $7::jsonb IS NOT NULL THEN $7 ELSE fallback_chain END,
		strategies_enabled = CASE WHEN $8::text[] IS NOT NULL THEN $8 ELSE strategies_enabled END,
		rate_limit_rpm = CASE WHEN $9 > 0 THEN $9 ELSE rate_limit_rpm END,
		copilot_initiator = CASE WHEN $10::text IS NOT NULL THEN NULLIF($10, '') ELSE copilot_initiator END,
		observer_enabled = CASE WHEN $11::boolean IS NOT NULL THEN $11 ELSE observer_enabled END,
		updated_at = now()
		WHERE id = $1`
	_, err := s.db.ExecContext(ctx, q, id,
		patch.Name,
		pq.Array(patch.AllowedProviders),
		pq.Array(patch.AllowedModels),
		patch.PreferredProvider,
		patch.DefaultModel,
		fallbackJSON,
		pq.Array(patch.StrategiesEnabled),
		patch.RateLimitRPM,
		patch.CopilotInitiator,
		patch.ObserverEnabled,
	)
	return err
}

// RotateKey updates a client's API key hash and prefix.
func (s *ClientStore) RotateKey(ctx context.Context, id, newHash, newPrefix string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE clients SET api_key_hash = $2, api_key_prefix = $3, updated_at = now() WHERE id = $1 AND is_active = true`,
		id, newHash, newPrefix)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		return fmt.Errorf("client not found or inactive")
	}
	return nil
}

// Count returns the total number of active clients.
func (s *ClientStore) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM clients WHERE is_active = true`).Scan(&n)
	return n, err
}

// UpsertByName inserts a client or updates it if a client with the same name already exists (active only).
// Used by environment-driven client seeding on startup (v1 parity: profile.js seedClients).
func (s *ClientStore) UpsertByName(ctx context.Context, c *models.Client, keyHash string) error {
	const q = `INSERT INTO clients (name, api_key_hash, api_key_prefix, allowed_providers, allowed_models, preferred_provider,
		default_model, fallback_chain, strategies_enabled,
		cost_limit_monthly_usd, rate_limit_rpm, copilot_initiator, observer_enabled, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, true)
		ON CONFLICT (name) WHERE is_active = true DO UPDATE SET
		api_key_hash = EXCLUDED.api_key_hash,
		api_key_prefix = EXCLUDED.api_key_prefix,
		allowed_providers = EXCLUDED.allowed_providers,
		allowed_models = EXCLUDED.allowed_models,
		preferred_provider = EXCLUDED.preferred_provider,
		default_model = EXCLUDED.default_model,
		fallback_chain = EXCLUDED.fallback_chain,
		strategies_enabled = EXCLUDED.strategies_enabled,
		cost_limit_monthly_usd = EXCLUDED.cost_limit_monthly_usd,
		rate_limit_rpm = EXCLUDED.rate_limit_rpm,
		copilot_initiator = EXCLUDED.copilot_initiator,
		observer_enabled = EXCLUDED.observer_enabled,
		updated_at = now()
		RETURNING id, created_at, updated_at`
	return s.db.QueryRowContext(ctx, q,
		c.Name, keyHash, c.APIKeyPrefix,
		pq.Array(c.AllowedProviders), pq.Array(c.AllowedModels), c.PreferredProvider,
		c.DefaultModel, c.FallbackChainJSON(), pq.Array(c.StrategiesEnabled),
		c.CostLimitMonthlyUSD, c.RateLimitRPM,
		nilIfEmpty(c.CopilotInitiator), c.ObserverEnabled,
	).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
}

// Deactivate soft-deletes a client.
func (s *ClientStore) Deactivate(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE clients SET is_active = false, updated_at = now() WHERE id = $1`, id)
	return err
}
