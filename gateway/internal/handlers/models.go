package handlers

import (
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/routing"
)

const (
	providerAnthropic  = "anthropic"
	providerBedrock    = "bedrock"
	providerClaudeMax  = "claude-max"
	providerCodex      = "codex"
	providerCopilot    = "copilot"
	providerGemini     = "gemini"
	providerMiniMax    = "minimax"
	providerOpenAI     = "openai"
	providerOpenCode   = "opencode"
	providerOpenRouter = "openrouter"
	providerRouter     = "router"

	protocolAnthropic       = "anthropic"
	protocolOpenAI          = "openai"
	endpointChatCompletions = "/v1/chat/completions"
	objectList              = "list"
	objectModel             = "model"
	capabilityChat          = "chat"
	sampleHelloContent      = "Hello!"
	roleAssistant           = "assistant"
	roleUser                = "user"

	// Sample model IDs used in contract examples (prevent S1192 duplicate-literal violations).
	sampleModelGPT4o           = "gpt-4o"
	sampleModelClaudeSonnet46  = "claude-sonnet-4-6"
	sampleModelEmbedding3Small = "text-embedding-3-small"
	sampleResponseID           = "chatcmpl-123"
	sampleObjectChatCompletion = "chat.completion"
	prefixOpenCode             = "opencode/"
)

const (
	errMsgModelRequired           = "model is required"
	errMsgInvalidJSON             = "invalid JSON"
	errMsgLoopDetected            = "Loop detected: identical requests repeated"
	errMsgBareModelRejected       = "bare model not allowed: use provider/model format (e.g., minimax/M2.7-highspeed) or router mode (e.g., router/auto)"
	errTypeLoopDetected           = "loop_detected"
	integrationSubscriptionPlugin = "subscription_plugin"
	integrationBifrostAPI         = "bifrost_api"
	operationMessages             = "messages"
	operationChatCompletions      = "chat.completions"
	errMsgNoChainForRouterMode    = "no chain configured for router mode"
	executionModeSingleCallStrict = "single-call-strict"

	// Response header names
	headerXRequestID              = "X-Request-ID"
	headerXDefaultModelApplied    = "X-Default-Model-Applied"
	headerXCMLLoopDetected        = "X-CML-Loop-Detected"
	headerXStablesRetry           = "X-Stables-Retry"
	headerXCache                  = "X-Cache"
	headerXProviderUsed           = "X-Provider-Used"
	headerXDedup                  = "X-Dedup"
	headerXProviderPrefixResolved = "X-Provider-Prefix-Resolved"
	headerXPreferredProvider      = "X-Preferred-Provider"
	headerXExecutionMode          = "X-Execution-Mode"
	headerXRouterMode             = "X-Router-Mode"
	headerXSmartDecision          = "X-Smart-Decision"
	headerXSmartPrimaryTarget     = "X-Smart-Primary-Target"
	headerXSmartStrategy          = "X-Smart-Strategy"
)

// SpecialFields describes provider-specific field behaviors.
type SpecialFields struct {
	TemperatureClamp *[2]float64 `json:"temperature_clamp,omitempty"` // e.g., [0.01, 1.0] for MiniMax
	RejectParams     []string    `json:"reject_params,omitempty"`     // params this model rejects
	MaxTokensField   string      `json:"max_tokens_field,omitempty"`  // "max_completion_tokens" for Copilot
	ModelIsPseudo    bool        `json:"model_is_pseudo,omitempty"`   // router models use pseudo-names
}

// Contract describes the wire protocol and example payloads for a model.
type Contract struct {
	Protocol        string                 `json:"protocol"`                   // "openai" or "anthropic"
	Endpoint        string                 `json:"endpoint"`                   // always /v1/chat/completions
	RequestExample  map[string]interface{} `json:"request_example,omitempty"`  // example request body
	ResponseExample map[string]interface{} `json:"response_example,omitempty"` // example response body
	SpecialFields   *SpecialFields         `json:"special_fields,omitempty"`   // nil if no quirks
}

// ModelEntry describes a routable model in the catalog (legacy flat format).
type ModelEntry struct {
	ID           string    `json:"id"`
	Object       string    `json:"object"`
	Created      int       `json:"created"`
	OwnedBy      string    `json:"owned_by"`
	Capabilities []string  `json:"capabilities"`
	Contract     *Contract `json:"contract,omitempty"`
}

// RequestType defines a reusable request payload shape.
type RequestType struct {
	Name          string                 `json:"name"`
	Protocol      string                 `json:"protocol"`
	Endpoint      string                 `json:"endpoint"`
	Example       map[string]interface{} `json:"example"`
	SpecialFields *SpecialFields         `json:"special_fields,omitempty"`
}

// ResponseType defines a reusable response payload shape.
type ResponseType struct {
	Name     string                 `json:"name"`
	Protocol string                 `json:"protocol"`
	Example  map[string]interface{} `json:"example"`
}

// ProviderEntry defines routing/integration metadata for a provider.
type ProviderEntry struct {
	Name                 string   `json:"name"`
	RoutingHint          string   `json:"routing_hint"`
	BillingMode          string   `json:"billing_mode"`
	AuthType             string   `json:"auth_type"`
	EndpointInstructions string   `json:"endpoint_instructions"`
	Capabilities         []string `json:"capabilities"`
}

// CatalogModelEntry describes a model in the catalog format, referencing shared types.
type CatalogModelEntry struct {
	Object           string            `json:"object"`
	Provider         string            `json:"provider"`
	RequestType      string            `json:"request_type"`
	ResponseType     string            `json:"response_type"`
	Capabilities     []string          `json:"capabilities"`
	PricePlaceholder *PricePlaceholder `json:"price_placeholder,omitempty"`
	Availability     string            `json:"availability"`
	AvgResponseMs    *int              `json:"avg_response_ms"`
	SpecialFields    *SpecialFields    `json:"special_fields,omitempty"`
}

// PricePlaceholder is a static placeholder for price information.
type PricePlaceholder struct {
	Input  float64 `json:"input"`
	Output float64 `json:"output"`
	Unit   string  `json:"unit"`
}

// ModelCatalogData contains the structured catalog sections.
type ModelCatalogData struct {
	RequestTypes  map[string]RequestType       `json:"request_types"`
	ResponseTypes map[string]ResponseType      `json:"response_types"`
	Providers     map[string]ProviderEntry     `json:"providers"`
	Models        map[string]CatalogModelEntry `json:"models"`
}

// ModelCatalogResponse is the top-level response for the catalog format.
type ModelCatalogResponse struct {
	Object string           `json:"object"`
	Data   ModelCatalogData `json:"data"`
}

// ModelCatalog is the static list of models this gateway can route.
// Uses provider/model format matching v1 convention.
var ModelCatalog = []ModelEntry{
	// Codex (ChatGPT/Codex subscription)
	{ID: "codex/gpt-5.5", OwnedBy: providerCodex},
	{ID: "codex/gpt-5.4", OwnedBy: providerCodex},
	{ID: "codex/gpt-5-mini", OwnedBy: providerCodex},
	{ID: "codex/o4-mini", OwnedBy: providerCodex},

	// OpenAI (pay-as-you-go)
	{ID: "openai/gpt-5.5", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-5.4", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-5-mini", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-4o", OwnedBy: providerOpenAI},
	{ID: "openai/o3", OwnedBy: providerOpenAI},
	{ID: "openai/o4-mini", OwnedBy: providerOpenAI},
	// OpenAI TTS (text-to-speech); Codex/Copilot do not expose TTS.
	{ID: "openai/tts-1", OwnedBy: providerOpenAI},
	{ID: "openai/tts-1-hd", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-4o-mini-tts", OwnedBy: providerOpenAI},
	// OpenAI STT (speech-to-text / transcription); Codex/Copilot do not expose STT.
	{ID: "openai/whisper-1", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-4o-transcribe", OwnedBy: providerOpenAI},
	{ID: "openai/gpt-4o-mini-transcribe", OwnedBy: providerOpenAI},
	// OpenAI embedding model IDs; Codex/Copilot do not expose embeddings.
	{ID: "openai/text-embedding-3-small", OwnedBy: providerOpenAI},
	{ID: "openai/text-embedding-3-large", OwnedBy: providerOpenAI},
	{ID: "openai/text-embedding-ada-002", OwnedBy: providerOpenAI},

	// Claude Max / Meridian (Anthropic subscription)
	{ID: "claude-max/claude-sonnet-4-6", OwnedBy: providerClaudeMax},
	{ID: "claude-max/claude-haiku-4-5", OwnedBy: providerClaudeMax},
	{ID: "claude-max/claude-opus-4-6", OwnedBy: providerClaudeMax},

	// Anthropic (paid API)
	{ID: "anthropic/claude-sonnet-4-6", OwnedBy: providerAnthropic},
	{ID: "anthropic/claude-haiku-4-5", OwnedBy: providerAnthropic},
	{ID: "anthropic/claude-opus-4-6", OwnedBy: providerAnthropic},

	// Amazon Bedrock (AWS-hosted model access)
	{ID: "bedrock/claude-opus-4.7", OwnedBy: providerBedrock},
	{ID: "bedrock/claude-sonnet-4.6", OwnedBy: providerBedrock},
	{ID: "bedrock/claude-haiku-4.5", OwnedBy: providerBedrock},
	{ID: "bedrock/nova-micro", OwnedBy: providerBedrock},
	{ID: "bedrock/nova-lite", OwnedBy: providerBedrock},
	{ID: "bedrock/nova-pro", OwnedBy: providerBedrock},
	{ID: "bedrock/nova-2-lite", OwnedBy: providerBedrock},

	// Gemini (Google)
	{ID: "gemini/gemini-2.5-flash", OwnedBy: providerGemini},
	{ID: "gemini/gemini-2.5-pro", OwnedBy: providerGemini},

	// MiniMax (pay-as-you-go)
	{ID: "minimax/M2.7-highspeed", OwnedBy: providerMiniMax},
	{ID: "minimax/M2.7", OwnedBy: providerMiniMax},

	// Copilot (GitHub Copilot) — verified 2026-05-10 against api.githubcopilot.com/models.
	// Native models pass through verbatim; max_completion_tokens injected by rewriteMaxTokens.
	// gpt-5 and claude-opus-4.6 are absent from upstream catalog and are not advertised.
	{ID: "copilot/gpt-5.5", OwnedBy: providerCopilot}, // /responses endpoint only; see responses_adapter.go
	{ID: "copilot/gpt-5.4", OwnedBy: providerCopilot},
	{ID: "copilot/gpt-5-mini", OwnedBy: providerCopilot},
	{ID: "copilot/gpt-4o", OwnedBy: providerCopilot},
	{ID: "copilot/claude-sonnet-4.6", OwnedBy: providerCopilot},
	{ID: "copilot/claude-opus-4.5", OwnedBy: providerCopilot},
	{ID: "copilot/claude-opus-4.7", OwnedBy: providerCopilot},
	{ID: "copilot/claude-haiku-4.5", OwnedBy: providerCopilot},
	{ID: "copilot/xai/grok-3-mini", OwnedBy: providerCopilot},
	{ID: "copilot/xai/grok-3", OwnedBy: providerCopilot},

	// OpenCode (Zen API)
	{ID: "opencode/mimo-v2-pro-free", OwnedBy: providerOpenCode},
	{ID: "opencode/minimax-m2.5", OwnedBy: providerOpenCode},
	{ID: "opencode/gpt-5-nano", OwnedBy: providerOpenCode},

	// OpenRouter (marketplace)
	{ID: "openrouter/meta-llama/llama-3.3-70b-instruct:free", OwnedBy: providerOpenRouter},
	{ID: "openrouter/google/gemma-3-27b-it:free", OwnedBy: providerOpenRouter},
	{ID: "openrouter/x-ai/grok-3-mini", OwnedBy: providerOpenRouter},
	{ID: "openrouter/x-ai/grok-4-fast", OwnedBy: providerOpenRouter},
	{ID: "openrouter/x-ai/grok-4.20", OwnedBy: providerOpenRouter},

	// Router pseudo-models
	{ID: "router/auto", OwnedBy: providerRouter},
	{ID: "router/mini", OwnedBy: providerRouter},
	{ID: "router/free", OwnedBy: providerRouter},
	{ID: "router/smart", OwnedBy: providerRouter},
}

// capabilitiesFor derives capabilities from the provider capability matrix.
func capabilitiesFor(provider string) []string {
	cap, ok := routing.ProviderCapabilities[provider]
	if !ok {
		// Router pseudo-models
		if provider == providerRouter {
			return []string{"routing"}
		}
		return []string{capabilityChat}
	}
	caps := []string{capabilityChat}
	if cap.ToolCalls {
		caps = append(caps, "tools")
	}
	if cap.Vision {
		caps = append(caps, "vision")
	}
	if cap.Thinking {
		caps = append(caps, "thinking")
	}
	return caps
}

var openAIContract = Contract{
	Protocol: protocolOpenAI,
	Endpoint: endpointChatCompletions,
	RequestExample: map[string]interface{}{
		"model": sampleModelGPT4o,
		"messages": []map[string]string{
			{"role": roleUser, "content": sampleHelloContent},
		},
		"temperature": 0.7,
		"max_tokens":  256,
	},
	ResponseExample: map[string]interface{}{
		"id":      sampleResponseID,
		"object":  sampleObjectChatCompletion,
		"created": 1234567890,
		"model":   sampleModelGPT4o,
		"choices": []map[string]interface{}{
			{
				"index": 0,
				"message": map[string]string{
					"role":          roleAssistant,
					"content":       sampleHelloContent,
					"finish_reason": "stop",
				},
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     10,
			"completion_tokens": 20,
			"total_tokens":      30,
		},
	},
}

var anthropicContract = Contract{
	Protocol: protocolAnthropic,
	Endpoint: endpointChatCompletions,
	RequestExample: map[string]interface{}{
		"model": sampleModelClaudeSonnet46,
		"messages": []map[string]string{
			{"role": roleUser, "content": sampleHelloContent},
		},
		"temperature": 0.7,
		"max_tokens":  1024,
	},
	ResponseExample: map[string]interface{}{
		"id":      sampleResponseID,
		"object":  sampleObjectChatCompletion,
		"created": 1234567890,
		"model":   sampleModelClaudeSonnet46,
		"choices": []map[string]interface{}{
			{
				"index": 0,
				"message": map[string]string{
					"role":          roleAssistant,
					"content":       sampleHelloContent,
					"finish_reason": "stop",
				},
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     10,
			"completion_tokens": 20,
			"total_tokens":      30,
		},
	},
}

var minimaxSpecialFields = &SpecialFields{
	TemperatureClamp: &[2]float64{0.01, 1.0},
}

var codexSpecialFields = &SpecialFields{
	RejectParams: []string{"temperature"},
}

var copilotSpecialFields = &SpecialFields{
	MaxTokensField: "max_completion_tokens",
}

var routerSpecialFields = &SpecialFields{
	ModelIsPseudo: true,
}

// contractFor returns the contract template for a given model.
func contractFor(modelID, provider string) *Contract {
	// Determine effective protocol provider
	protoProvider := provider
	// MiniMax models under opencode use anthropic protocol
	if provider == providerOpenCode && len(modelID) > len(prefixOpenCode) {
		suffix := modelID[len(prefixOpenCode):]
		if len(suffix) >= 7 && suffix[:7] == providerMiniMax {
			protoProvider = providerMiniMax
		}
	}

	switch protoProvider {
	case providerAnthropic, providerClaudeMax, providerMiniMax:
		c := anthropicContract
		if protoProvider == providerMiniMax {
			c.SpecialFields = minimaxSpecialFields
		}
		if provider == providerClaudeMax {
			// Meridian-specific: same protocol but may have quirks
		}
		return &c
	case providerCodex:
		c := openAIContract
		c.SpecialFields = codexSpecialFields
		return &c
	case providerCopilot:
		c := openAIContract
		c.SpecialFields = copilotSpecialFields
		return &c
	case providerRouter:
		c := openAIContract
		c.SpecialFields = routerSpecialFields
		return &c
	case providerOpenAI, providerGemini, providerOpenCode, providerOpenRouter, providerBedrock:
		return &openAIContract
	default:
		return &openAIContract
	}
}

// contractForLegacy returns the contract for a model in the legacy format.
// Non-chat modality models (embeddings, STT, TTS) return nil — they have no
// chat/tools/vision contract and advertising one would be misleading.
func contractForLegacy(modelID, provider string) *Contract {
	if modalityFor(modelID) != "" {
		return nil
	}
	return contractFor(modelID, provider)
}

// --- Catalog format types and data ---

const (
	requestTypeOpenAI         = "chat_completions_openai"
	requestTypeAnthropic      = "chat_completions_anthropic"
	requestTypeEmbeddings     = "embeddings_openai"
	requestTypeTranscription  = "transcription_openai"
	requestTypeSpeech         = "speech_openai"
	responseTypeOpenAI        = "chat_completions_openai"
	responseTypeAnthropic     = "chat_completions_anthropic"
	responseTypeEmbeddings    = "embeddings_openai"
	responseTypeTranscription = "transcription_openai"
	responseTypeSpeech        = "speech_openai"
	billingModeSubscription   = "subscription"
	billingModePayAsYouGo     = "pay_as_you_go"
	authTypeAPIKey            = "api_key"
	authTypeBearer            = "bearer"
	availabilityStable        = "stable"
	availabilityBeta          = "beta"
	priceUnitPerMillion       = "per_million_tokens"
)

// Static price placeholders (to be replaced with real dynamic data later)
var pricePlaceholder = &PricePlaceholder{Input: 0, Output: 0, Unit: priceUnitPerMillion}
var nilAvgResponseMs *int = nil

// Catalog request types - reusable payload definitions
var catalogRequestTypes = map[string]RequestType{
	requestTypeOpenAI: {
		Name:     requestTypeOpenAI,
		Protocol: protocolOpenAI,
		Endpoint: endpointChatCompletions,
		Example: map[string]interface{}{
			"model": sampleModelGPT4o,
			"messages": []map[string]string{
				{"role": roleUser, "content": sampleHelloContent},
			},
			"temperature": 0.7,
			"max_tokens":  256,
		},
	},
	requestTypeAnthropic: {
		Name:     requestTypeAnthropic,
		Protocol: protocolAnthropic,
		Endpoint: endpointChatCompletions,
		Example: map[string]interface{}{
			"model": sampleModelClaudeSonnet46,
			"messages": []map[string]string{
				{"role": roleUser, "content": sampleHelloContent},
			},
			"temperature": 0.7,
			"max_tokens":  1024,
		},
	},
	requestTypeEmbeddings: {
		Name:     requestTypeEmbeddings,
		Protocol: protocolOpenAI,
		Endpoint: "/v1/embeddings",
		Example: map[string]interface{}{
			"model": sampleModelEmbedding3Small,
			"input": "The quick brown fox",
		},
	},
	requestTypeTranscription: {
		Name:     requestTypeTranscription,
		Protocol: protocolOpenAI,
		Endpoint: "/v1/audio/transcriptions",
		Example: map[string]interface{}{
			"model": "whisper-1",
			"file":  "<audio file>",
		},
	},
	requestTypeSpeech: {
		Name:     requestTypeSpeech,
		Protocol: protocolOpenAI,
		Endpoint: "/v1/audio/speech",
		Example: map[string]interface{}{
			"model": "tts-1",
			"input": "Hello, world!",
			"voice": "alloy",
		},
	},
}

// Catalog response types - reusable payload definitions
var catalogResponseTypes = map[string]ResponseType{
	responseTypeOpenAI: {
		Name:     responseTypeOpenAI,
		Protocol: protocolOpenAI,
		Example: map[string]interface{}{
			"id":      sampleResponseID,
			"object":  sampleObjectChatCompletion,
			"created": 1234567890,
			"model":   sampleModelGPT4o,
			"choices": []map[string]interface{}{
				{
					"index": 0,
					"message": map[string]string{
						"role":          roleAssistant,
						"content":       sampleHelloContent,
						"finish_reason": "stop",
					},
				},
			},
			"usage": map[string]int{
				"prompt_tokens":     10,
				"completion_tokens": 20,
				"total_tokens":      30,
			},
		},
	},
	responseTypeAnthropic: {
		Name:     responseTypeAnthropic,
		Protocol: protocolAnthropic,
		Example: map[string]interface{}{
			"id":      sampleResponseID,
			"object":  sampleObjectChatCompletion,
			"created": 1234567890,
			"model":   sampleModelClaudeSonnet46,
			"choices": []map[string]interface{}{
				{
					"index": 0,
					"message": map[string]string{
						"role":          roleAssistant,
						"content":       sampleHelloContent,
						"finish_reason": "stop",
					},
				},
			},
			"usage": map[string]int{
				"prompt_tokens":     10,
				"completion_tokens": 20,
				"total_tokens":      30,
			},
		},
	},
	responseTypeEmbeddings: {
		Name:     responseTypeEmbeddings,
		Protocol: protocolOpenAI,
		Example: map[string]interface{}{
			"object": "list",
			"data": []map[string]interface{}{
				{"object": "embedding", "index": 0, "embedding": []float64{0.1, 0.2, 0.3}},
			},
			"model": sampleModelEmbedding3Small,
			"usage": map[string]int{"prompt_tokens": 5, "total_tokens": 5},
		},
	},
	responseTypeTranscription: {
		Name:     responseTypeTranscription,
		Protocol: protocolOpenAI,
		Example: map[string]interface{}{
			"text": "Hello, world!",
		},
	},
	responseTypeSpeech: {
		Name:     responseTypeSpeech,
		Protocol: protocolOpenAI,
		Example: map[string]interface{}{
			"content_type": "audio/mpeg",
			"note":         "Binary audio stream returned in response body",
		},
	},
}

// Catalog providers - routing/integration metadata
var catalogProviders = map[string]ProviderEntry{
	providerAnthropic: {
		Name:                 "Anthropic",
		RoutingHint:          "anthropic/claude-sonnet-4-6",
		BillingMode:          billingModePayAsYouGo,
		AuthType:             authTypeAPIKey,
		EndpointInstructions: "Send requests to https://api.anthropic.com/v1/messages with Authorization: Bearer <key>",
		Capabilities:         []string{"chat", "tools", "vision", "thinking"},
	},
	providerBedrock: {
		Name:                 "Amazon Bedrock",
		RoutingHint:          "bedrock/claude-opus-4.7",
		BillingMode:          billingModePayAsYouGo,
		AuthType:             "aws_sigv4",
		EndpointInstructions: "Configure AWS credentials/profile and send provider-prefixed models like bedrock/claude-opus-4.7",
		Capabilities:         []string{"chat", "streaming"},
	},
	providerClaudeMax: {
		Name:                 "Claude Max",
		RoutingHint:          "claude-max/claude-sonnet-4-6",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Use router/auto or specify provider/claude-max/claude-sonnet-4-6",
		Capabilities:         []string{"chat", "tools", "vision", "thinking"},
	},
	providerCodex: {
		Name:                 "Codex",
		RoutingHint:          "codex/gpt-5.5",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Use router/auto or specify provider/codex/gpt-5.5",
		Capabilities:         []string{"chat", "tools", "vision"},
	},
	providerCopilot: {
		Name:                 "GitHub Copilot",
		RoutingHint:          "copilot/gpt-5.4",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Use router/auto or specify provider/copilot/gpt-5.4",
		Capabilities:         []string{"chat", "tools"},
	},
	providerGemini: {
		Name:                 "Google Gemini",
		RoutingHint:          "gemini/gemini-2.5-flash",
		BillingMode:          billingModePayAsYouGo,
		AuthType:             authTypeAPIKey,
		EndpointInstructions: "Send requests via gateway to Gemini Pro API",
		Capabilities:         []string{"chat", "tools", "vision"},
	},
	providerMiniMax: {
		Name:                 "MiniMax",
		RoutingHint:          "minimax/minimax-m2.5",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Access via opencode provider or router/auto",
		Capabilities:         []string{"chat", "tools"},
	},
	providerOpenAI: {
		Name:                 "OpenAI",
		RoutingHint:          "openai/gpt-4o",
		BillingMode:          billingModePayAsYouGo,
		AuthType:             authTypeAPIKey,
		EndpointInstructions: "Send requests to https://api.openai.com/v1/chat/completions with Authorization: Bearer <key>",
		Capabilities:         []string{"chat", "tools", "vision", "thinking"},
	},
	providerOpenCode: {
		Name:                 "OpenCode",
		RoutingHint:          "opencode/mimo-v2-pro-free",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Use router/auto or specify provider/opencode/mimo-v2-pro-free",
		Capabilities:         []string{"chat", "tools"},
	},
	providerOpenRouter: {
		Name:                 "OpenRouter",
		RoutingHint:          "openrouter/meta-llama/llama-3.3-70b-instruct:free",
		BillingMode:          billingModePayAsYouGo,
		AuthType:             authTypeAPIKey,
		EndpointInstructions: "Access various models via OpenRouter marketplace through gateway",
		Capabilities:         []string{"chat", "tools", "vision"},
	},
	providerRouter: {
		Name:                 "Router",
		RoutingHint:          "router/auto",
		BillingMode:          billingModeSubscription,
		AuthType:             authTypeBearer,
		EndpointInstructions: "Use router/auto, router/mini, router/free, or router/smart for automatic routing",
		Capabilities:         []string{"routing"},
	},
}

// modalityFor returns the non-chat modality for a model ID, or "" for chat models.
// Modality is determined by the model ID suffix (after provider/ prefix).
func modalityFor(modelID string) string {
	// Strip provider prefix
	suffix := modelID
	if idx := len("openai/"); len(modelID) > idx && modelID[:idx] == "openai/" {
		suffix = modelID[idx:]
	}

	// Embedding models
	switch suffix {
	case sampleModelEmbedding3Small, "text-embedding-3-large", "text-embedding-ada-002":
		return "embeddings"
	// STT / transcription models
	case "whisper-1", "gpt-4o-transcribe", "gpt-4o-mini-transcribe":
		return "stt"
	// TTS models
	case "tts-1", "tts-1-hd", "gpt-4o-mini-tts":
		return "tts"
	}
	return ""
}

// catalogRequestTypeFor returns the request type key for a model.
// Non-chat modality models get modality-specific types; chat models use provider protocol.
func catalogRequestTypeFor(modelID, provider string) string {
	switch modalityFor(modelID) {
	case "embeddings":
		return requestTypeEmbeddings
	case "stt":
		return requestTypeTranscription
	case "tts":
		return requestTypeSpeech
	}
	switch provider {
	case providerAnthropic, providerClaudeMax, providerMiniMax:
		return requestTypeAnthropic
	default:
		return requestTypeOpenAI
	}
}

// catalogResponseTypeFor returns the response type key for a model.
// Non-chat modality models get modality-specific types; chat models use provider protocol.
func catalogResponseTypeFor(modelID, provider string) string {
	switch modalityFor(modelID) {
	case "embeddings":
		return responseTypeEmbeddings
	case "stt":
		return responseTypeTranscription
	case "tts":
		return responseTypeSpeech
	}
	switch provider {
	case providerAnthropic, providerClaudeMax, providerMiniMax:
		return responseTypeAnthropic
	default:
		return responseTypeOpenAI
	}
}

// capabilitiesForModel returns capabilities for a specific model, respecting modality.
// Non-chat modality models only advertise their modality capability.
func capabilitiesForModel(modelID, provider string) []string {
	switch modalityFor(modelID) {
	case "embeddings":
		return []string{"embeddings"}
	case "stt":
		return []string{"stt"}
	case "tts":
		return []string{"tts"}
	}
	return capabilitiesFor(provider)
}

// catalogSpecialFieldsFor returns special fields for a model, if any.
func catalogSpecialFieldsFor(modelID, provider string) *SpecialFields {
	protoProvider := provider
	if provider == providerOpenCode && len(modelID) > len(prefixOpenCode) {
		suffix := modelID[len(prefixOpenCode):]
		if len(suffix) >= 7 && suffix[:7] == providerMiniMax {
			protoProvider = providerMiniMax
		}
	}

	switch protoProvider {
	case providerMiniMax:
		return minimaxSpecialFields
	case providerCodex:
		return codexSpecialFields
	case providerCopilot:
		return copilotSpecialFields
	case providerRouter:
		return routerSpecialFields
	default:
		return nil
	}
}

// BuildCatalog builds the structured catalog from the static model list.
func BuildCatalog() ModelCatalogData {
	requestTypes := make(map[string]RequestType)
	for k, v := range catalogRequestTypes {
		requestTypes[k] = v
	}

	responseTypes := make(map[string]ResponseType)
	for k, v := range catalogResponseTypes {
		responseTypes[k] = v
	}

	providers := make(map[string]ProviderEntry)
	for k, v := range catalogProviders {
		providers[k] = v
	}

	models := make(map[string]CatalogModelEntry)
	for _, m := range ModelCatalog {
		capabilities := capabilitiesForModel(m.ID, m.OwnedBy)
		requestType := catalogRequestTypeFor(m.ID, m.OwnedBy)
		responseType := catalogResponseTypeFor(m.ID, m.OwnedBy)
		specialFields := catalogSpecialFieldsFor(m.ID, m.OwnedBy)

		models[m.ID] = CatalogModelEntry{
			Object:           objectModel,
			Provider:         m.OwnedBy,
			RequestType:      requestType,
			ResponseType:     responseType,
			Capabilities:     capabilities,
			PricePlaceholder: pricePlaceholder,
			Availability:     availabilityStable,
			AvgResponseMs:    nilAvgResponseMs,
			SpecialFields:    specialFields,
		}
	}

	return ModelCatalogData{
		RequestTypes:  requestTypes,
		ResponseTypes: responseTypes,
		Providers:     providers,
		Models:        models,
	}
}

// ListModels handles GET /v1/models — OpenAI-compatible model catalog.
// Supports two formats:
//   - Default (no params): New catalog format with request_types, response_types, providers, models
//   - ?format=legacy: Legacy flat list format for backward compatibility
func ListModels(w http.ResponseWriter, r *http.Request) {
	// Check for legacy format request
	if r.URL.Query().Get("format") == "legacy" {
		// Legacy flat list format
		models := make([]ModelEntry, len(ModelCatalog))
		for i, m := range ModelCatalog {
			models[i] = ModelEntry{
				ID:           m.ID,
				Object:       objectModel,
				Created:      0,
				OwnedBy:      m.OwnedBy,
				Capabilities: capabilitiesForModel(m.ID, m.OwnedBy),
				Contract:     contractForLegacy(m.ID, m.OwnedBy),
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"object": objectList,
			"data":   models,
		})
		return
	}

	// New catalog format (default)
	catalogData := BuildCatalog()
	writeJSON(w, http.StatusOK, ModelCatalogResponse{
		Object: "catalog",
		Data:   catalogData,
	})
}
