package models

import (
	"encoding/json"
	"time"

	"github.com/stables-dev/stables/gateway/internal/routing"
)

// UsageLog represents a single LLM request logged for analytics and billing.
type UsageLog struct {
	ID                               int64     `json:"id"`
	RequestID                        string    `json:"request_id,omitempty"`
	RootRequestID                    string    `json:"root_request_id,omitempty"`
	ChainID                          string    `json:"chain_id,omitempty"`
	ClientID                         string    `json:"client_id,omitempty"`
	ClientName                       string    `json:"client_name,omitempty"`
	RequestedProvider                string    `json:"requested_provider,omitempty"`
	RoutedProvider                   string    `json:"routed_provider,omitempty"`
	ProviderUsed                     string    `json:"provider_used"`
	ModelRequested                   string    `json:"model_requested"`
	ModelRouted                      string    `json:"model_routed,omitempty"`
	ModelActual                      string    `json:"model_actual"`
	Operation                        string    `json:"operation,omitempty"`
	Modality                         string    `json:"modality,omitempty"`
	IntegrationPath                  string    `json:"integration_path,omitempty"`
	AuthSource                       string    `json:"auth_source,omitempty"`
	UpstreamHost                     string    `json:"upstream_host,omitempty"`
	IsPaid                           bool      `json:"is_paid"`
	TokensInput                      int       `json:"tokens_input"`
	TokensOutput                     int       `json:"tokens_output"`
	CostUSD                          float64   `json:"cost_usd"`
	LatencyMs                        int       `json:"latency_ms"`
	StatusCode                       int       `json:"status_code"`
	ErrorMessage                     string    `json:"error_message,omitempty"`
	HadThinking                      bool      `json:"had_thinking"`
	FallbackChain                    []string  `json:"fallback_chain,omitempty"`
	BillingMode                      string    `json:"billing_mode"`
	CostTruthSource                  string    `json:"cost_truth_source"`
	ObservabilityConfidence          string    `json:"observability_confidence"`
	ProjectedSavingsUSD              float64   `json:"projected_savings_usd"`
	StrategyConfidence               string    `json:"strategy_confidence,omitempty"`
	ProviderObservabilityJSON        string    `json:"provider_observability_json,omitempty"`
	AdvisoryComplexity               string    `json:"advisory_complexity,omitempty"`
	AdvisoryScore                    float64   `json:"advisory_score,omitempty"`
	AdvisoryRecommendedProvider      string    `json:"advisory_recommended_provider,omitempty"`
	AdvisoryRecommendedModel         string    `json:"advisory_recommended_model,omitempty"`
	AdvisoryIncompatibleSkippedCount int       `json:"advisory_incompatible_skipped_count,omitempty"`
	RouterMode                       string    `json:"router_mode"`
	SmartStrategy                    string    `json:"smart_strategy,omitempty"`
	HasToolUse                       bool      `json:"has_tool_use"`
	ToolCallCount                    int       `json:"tool_call_count"`
	ToolChoice                       string    `json:"tool_choice,omitempty"`
	AttemptSeq                       int       `json:"attempt_seq"`
	CacheStatus                      string    `json:"cache_status,omitempty"`
	CacheReadTokens                  int       `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens                 int       `json:"cache_write_tokens,omitempty"`
	CopilotInitiator                 string    `json:"copilot_initiator,omitempty"`
	AgentName                        string    `json:"agent_name,omitempty"`
	AgentRole                        string    `json:"agent_role,omitempty"`
	EVOContext                       string    `json:"evo_context,omitempty"`
	CreatedAt                        time.Time `json:"created_at"`
}

// Cache status constants — v1 parity (src/execution/coordinator.js)
const (
	CacheStatusHit    = "HIT"
	CacheStatusMiss   = "MISS"
	CacheStatusBypass = "BYPASS"
)

// Billing mode constants — mirrored from v1 store.js
const (
	BillingModeCopilotSubscription  = "copilot_subscription"
	BillingModeCodexSubscription    = "codex_subscription"
	BillingModeMeridianSubscription = "meridian_subscription"
	BillingModeOpenAIAPI            = "openai_api"
	BillingModeGoogleAPI            = "google_api"
	BillingModeOpenRouterAPI        = "openrouter_api"
	BillingModeBedrockAPI           = "bedrock_api"
	BillingModeUnknown              = "unknown"
)

// Cost truth source constants — mirrored from v1 store.js
const (
	CostTruthNone           = "none"
	CostTruthLocalEstimate  = "local_estimate"
	CostTruthLocalInference = "local_inference"
	CostTruthOfficialHeader = "official_header"
	CostTruthPolicy         = "policy"
)

// Observability confidence constants — mirrored from v1 store.js
const (
	ObsConfidenceReliable    = "reliable"
	ObsConfidenceApproximate = "approximate"
	ObsConfidenceUnsupported = "unsupported"
	ObsConfidenceUnknown     = "unknown"
)

// Billing mode for OpenCode subscription.
const BillingModeOpenCodeSubscription = "opencode_subscription"

// Auth source constants — classifies how the request was authenticated upstream.
const (
	AuthSourceSubscriptionToken = "subscription_token"
	AuthSourceAPIKey            = "api_key"
	AuthSourceAWSCredentials    = "aws_credentials"
	AuthSourceUnknown           = "unknown"
)

// DeriveAuthSource returns how the upstream provider was authenticated.
func DeriveAuthSource(provider string) string {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "claude-max", "copilot", "codex", "opencode":
		return AuthSourceSubscriptionToken
	case "bedrock":
		return AuthSourceAWSCredentials
	case "openai", "google", "gemini", "openrouter", "anthropic":
		return AuthSourceAPIKey
	default:
		return AuthSourceUnknown
	}
}

// DeriveUpstreamHost returns the known upstream host for a provider.
func DeriveUpstreamHost(provider string) string {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "claude-max":
		return "api.anthropic.com"
	case "copilot":
		return "api.individual.githubcopilot.com"
	case "codex":
		return "codex-backend"
	case "opencode":
		return "opencode.ai"
	case "openai":
		return "api.openai.com"
	case "anthropic":
		return "api.anthropic.com"
	case "google", "gemini":
		return "generativelanguage.googleapis.com"
	case "openrouter":
		return "openrouter.ai"
	case "bedrock":
		return "bedrock-runtime.us-east-1.amazonaws.com"
	default:
		return ""
	}
}

// Copilot initiator constants — v1 parity (src/providers/copilot.js)
const (
	CopilotInitiatorUser  = "user"  // premium request
	CopilotInitiatorAgent = "agent" // free request
)

// DetectCopilotInitiator inspects the request body to classify Copilot requests
// as premium (user-initiated) or free (agent-initiated).
// Returns "" for non-Copilot providers.
func DetectCopilotInitiator(provider string, body []byte) string {
	if provider != "copilot" {
		return ""
	}
	var req struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) == 0 {
		return CopilotInitiatorUser // default to premium if unparseable
	}
	lastRole := req.Messages[len(req.Messages)-1].Role
	if lastRole == "tool" || lastRole == "assistant" {
		return CopilotInitiatorAgent
	}
	return CopilotInitiatorUser
}

// DeriveBillingMode returns the billing mode for a given provider name.
func DeriveBillingMode(provider string) string {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "claude-max", "anthropic", "meridian":
		return BillingModeMeridianSubscription
	case "codex":
		return BillingModeCodexSubscription
	case "copilot":
		return BillingModeCopilotSubscription
	case "opencode":
		return BillingModeOpenCodeSubscription
	case "openai":
		return BillingModeOpenAIAPI
	case "google", "gemini":
		return BillingModeGoogleAPI
	case "openrouter":
		return BillingModeOpenRouterAPI
	case "bedrock":
		return BillingModeBedrockAPI
	default:
		return BillingModeUnknown
	}
}

// DeriveObservabilityConfidence returns how trustworthy usage/cost data is for a provider.
func DeriveObservabilityConfidence(provider string) string {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "openai":
		return ObsConfidenceReliable
	case "google", "gemini", "openrouter", "bedrock":
		return ObsConfidenceReliable
	case "copilot":
		return ObsConfidenceApproximate
	case "claude-max", "anthropic", "meridian":
		return ObsConfidenceApproximate
	case "codex":
		return ObsConfidenceUnsupported
	case "opencode":
		return ObsConfidenceApproximate
	default:
		return ObsConfidenceUnknown
	}
}

// DeriveCostTruthSource returns how cost was determined for a given provider.
func DeriveCostTruthSource(provider string) string {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "openai", "google", "gemini", "openrouter", "bedrock":
		return CostTruthLocalEstimate
	case "copilot", "claude-max", "anthropic", "meridian":
		return CostTruthPolicy
	case "codex":
		return CostTruthNone
	case "opencode":
		return CostTruthPolicy
	default:
		return CostTruthNone
	}
}
