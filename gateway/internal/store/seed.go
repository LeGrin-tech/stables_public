package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/models"
)

// SeedDefinition represents a single client profile for environment-driven seeding.
// Mirrors v1 profile.js seedClients() behavior with generic JSON config.
type SeedDefinition struct {
	Name                string                `json:"name"`
	APIKey              string                `json:"api_key"`
	DefaultModel        string                `json:"default_model"`
	AllowedProviders    []string              `json:"allowed_providers"`
	AllowedModels       []string              `json:"allowed_models"`
	PreferredProvider   string                `json:"preferred_provider"`
	FallbackChain       []models.FallbackStep `json:"fallback_chain"`
	Strategies          []string              `json:"strategies_enabled"`
	ObserverEnabled     *bool                 `json:"observer_enabled"`
	CopilotInitiator    string                `json:"copilot_initiator"`
	CostLimitMonthlyUSD float64               `json:"cost_limit_monthly_usd"`
	RateLimitRPM        int                   `json:"rate_limit_rpm"`
}

// SeedClients reads client definitions from CLIENT_SEED_FILE (path to JSON)
// or CLIENT_SEED_JSON (inline JSON) and upserts them into the database.
// This provides v1-parity env-driven client bootstrapping on startup.
func SeedClients(ctx context.Context, cs *ClientStore) (int, error) {
	defs, err := loadSeedDefinitions()
	if err != nil {
		return 0, err
	}
	if len(defs) == 0 {
		return 0, nil
	}

	seeded := 0
	for _, d := range defs {
		if d.Name == "" || d.APIKey == "" {
			log.Printf("[seed] skipping entry with empty name or api_key")
			continue
		}

		var skip bool
		d, skip = expandSeedEnvVars(d)
		if skip {
			log.Printf("[seed] WARN: skipping client %q — env var %s not set", d.Name, d.APIKey)
			continue
		}

		observerEnabled := true
		if d.ObserverEnabled != nil {
			observerEnabled = *d.ObserverEnabled
		}

		allowedProviders := d.AllowedProviders
		if allowedProviders == nil {
			allowedProviders = []string{}
		}
		allowedModels := d.AllowedModels
		if allowedModels == nil {
			allowedModels = []string{}
		}
		strategies := d.Strategies
		if strategies == nil {
			strategies = []string{}
		}
		rpm := d.RateLimitRPM
		if rpm <= 0 {
			rpm = 60 // default 60 RPM if not specified
		}
		client := &models.Client{
			Name:                d.Name,
			APIKeyPrefix:        auth.ExtractPrefix(d.APIKey),
			PreferredProvider:   d.PreferredProvider,
			DefaultModel:        d.DefaultModel,
			AllowedProviders:    allowedProviders,
			AllowedModels:       allowedModels,
			FallbackChain:       d.FallbackChain,
			StrategiesEnabled:   strategies,
			CostLimitMonthlyUSD: d.CostLimitMonthlyUSD,
			ObserverEnabled:     observerEnabled,
			CopilotInitiator:    d.CopilotInitiator,
			RateLimitRPM:        rpm,
		}
		if client.PreferredProvider == "" {
			client.PreferredProvider = "auto"
		}
		if client.DefaultModel == "" {
			client.DefaultModel = "router/auto"
		}

		// Validate model-bearing fields against no-bare-model contract before upsert.
		// DefaultModel and AllowedModels are checked via ValidateClientModels.
		if invalid := models.ValidateClientModels(client.DefaultModel, client.AllowedModels); len(invalid) > 0 {
			var errs []string
			for field, model := range invalid {
				errs = append(errs, fmt.Sprintf("%s=%q", field, model))
			}
			return seeded, fmt.Errorf("seed client %q: invalid model in seed content: %s", d.Name, strings.Join(errs, ", "))
		}
		// FallbackChain models are validated separately.
		if invalidModel := models.ValidateFallbackChain(client.FallbackChain); invalidModel != "" {
			return seeded, fmt.Errorf("seed client %q: invalid bare model %q in fallback_chain (use provider/model format)", d.Name, invalidModel)
		}

		keyHash := auth.HashAPIKey(d.APIKey)
		if err := cs.UpsertByName(ctx, client, keyHash); err != nil {
			return seeded, fmt.Errorf("seed client %q: %w", d.Name, err)
		}
		log.Printf("[seed] client %q seeded (id=%s)", d.Name, client.ID)
		seeded++
	}
	return seeded, nil
}

// expandSeedEnvVars expands $ENV_VAR placeholders in API key, default model,
// and fallback chain model entries. Returns the expanded definition and whether
// the entry should be skipped (unresolvable API key env var).
func expandSeedEnvVars(d SeedDefinition) (SeedDefinition, bool) {
	apiKey := os.ExpandEnv(d.APIKey)
	if apiKey == "" || (strings.HasPrefix(d.APIKey, "$") && apiKey == d.APIKey) {
		return d, true
	}
	d.APIKey = apiKey
	d.DefaultModel = os.ExpandEnv(d.DefaultModel)
	for i, step := range d.FallbackChain {
		for j, m := range step.Models {
			d.FallbackChain[i].Models[j] = os.ExpandEnv(m)
		}
	}
	return d, false
}

func loadSeedDefinitions() ([]SeedDefinition, error) {
	// Priority: CLIENT_SEED_FILE > CLIENT_SEED_JSON
	if path := os.Getenv("CLIENT_SEED_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read CLIENT_SEED_FILE %q: %w", path, err)
		}
		return parseSeedJSON(data)
	}

	if raw := os.Getenv("CLIENT_SEED_JSON"); raw != "" {
		return parseSeedJSON([]byte(raw))
	}

	data, err := os.ReadFile("clients-seed.json")
	if err == nil {
		return parseSeedJSON(data)
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read default clients-seed.json: %w", err)
	}

	return nil, nil
}

func parseSeedJSON(data []byte) ([]SeedDefinition, error) {
	var defs []SeedDefinition
	if err := json.Unmarshal(data, &defs); err != nil {
		return nil, fmt.Errorf("parse seed JSON: %w", err)
	}
	return defs, nil
}
