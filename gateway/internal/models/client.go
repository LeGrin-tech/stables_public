package models

import (
	"encoding/json"
	"time"
)

// Client represents an API key holder and routing profile in the system.
// In v1, client = profile. Each client owns its routing config (fallback chain,
// default model, strategies) and optionally overrides provider credentials via BYOK bindings.
type Client struct {
	ID                  string         `json:"id"`
	Name                string         `json:"name"`
	APIKeyPrefix        string         `json:"api_key_prefix"`
	AllowedProviders    []string       `json:"allowed_providers"`
	AllowedModels       []string       `json:"allowed_models"`
	PreferredProvider   string         `json:"preferred_provider"`
	DefaultModel        string         `json:"default_model"`
	FallbackChain       []FallbackStep `json:"fallback_chain"`
	StrategiesEnabled   []string       `json:"strategies_enabled"`
	CostLimitMonthlyUSD float64        `json:"cost_limit_monthly_usd"`
	RateLimitRPM        int            `json:"rate_limit_rpm"`
	CopilotInitiator    string         `json:"copilot_initiator,omitempty"` // per-client override: "user"|"agent" (empty = auto-detect)
	ObserverEnabled     bool           `json:"observer_enabled"`            // per-client loop detection toggle (v1 parity)
	AgencyProfiles      []string       `json:"agency_profiles,omitempty"`
	IsActive            bool           `json:"is_active"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
}

// FallbackStep defines one step in the client's fallback chain.
// Mirrors v1 structure: { provider: "copilot", models: ["claude-sonnet-4.6"] }
type FallbackStep struct {
	Provider string   `json:"provider"`
	Models   []string `json:"models"`
}

// FallbackChainJSON returns the fallback chain serialized as JSON for DB storage.
func (c *Client) FallbackChainJSON() []byte {
	b, _ := json.Marshal(c.FallbackChain)
	return b
}

// ParseFallbackChain parses a JSONB column value into FallbackStep slice.
func ParseFallbackChain(data []byte) []FallbackStep {
	if len(data) == 0 {
		return nil
	}
	var chain []FallbackStep
	if err := json.Unmarshal(data, &chain); err != nil {
		return nil
	}
	return chain
}

// ClientPatch represents optional fields for updating a client.
type ClientPatch struct {
	Name              string         `json:"name,omitempty"`
	AllowedProviders  []string       `json:"allowed_providers,omitempty"`
	AllowedModels     []string       `json:"allowed_models,omitempty"`
	PreferredProvider string         `json:"preferred_provider,omitempty"`
	DefaultModel      string         `json:"default_model,omitempty"`
	FallbackChain     []FallbackStep `json:"fallback_chain,omitempty"`
	StrategiesEnabled []string       `json:"strategies_enabled,omitempty"`
	RateLimitRPM      int            `json:"rate_limit_rpm,omitempty"`
	CopilotInitiator  *string        `json:"copilot_initiator,omitempty"` // nil = no change, "" = clear, "user"|"agent" = set
	ObserverEnabled   *bool          `json:"observer_enabled,omitempty"`  // nil = no change
}

// IsValidModelRef validates a model reference string.
// Returns true for "provider/model" (e.g., "anthropic/claude-sonnet-4-7") or
// "router/..." patterns. Rejects bare model names like "claude-sonnet-4-7".
func IsValidModelRef(model string) bool {
	if model == "" {
		return false
	}
	parts := splitModelRef(model)
	if len(parts) != 2 {
		return false
	}
	// Must be "provider/model" or "router/..." where router is a valid provider
	provider, _ := parts[0], parts[1]
	return provider != "" && parts[1] != ""
}

// splitModelRef splits "provider/model" into [provider, model].
func splitModelRef(model string) []string {
	var provider, modelPart string
	rest := model
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' {
			provider = rest[:i]
			modelPart = rest[i+1:]
			break
		}
	}
	if provider == "" {
		provider = rest
		modelPart = ""
	}
	return []string{provider, modelPart}
}

// ValidateFallbackChain validates all model references in the chain.
// Returns the first invalid model string found (empty if all valid).
func ValidateFallbackChain(chain []FallbackStep) string {
	for _, step := range chain {
		for _, model := range step.Models {
			if !IsValidModelRef(model) {
				return model
			}
		}
	}
	return ""
}

// ValidateClientModels validates DefaultModel and AllowedModels fields.
// Returns map of field name to invalid model (empty string if valid).
func ValidateClientModels(defaultModel string, allowedModels []string) map[string]string {
	result := make(map[string]string)
	if defaultModel != "" && !IsValidModelRef(defaultModel) {
		result["default_model"] = defaultModel
	}
	for i, m := range allowedModels {
		if !IsValidModelRef(m) {
			result["allowed_models"] = m
			_ = i // index available for future multi-error reporting
			break // report first invalid only for brevity
		}
	}
	return result
}
