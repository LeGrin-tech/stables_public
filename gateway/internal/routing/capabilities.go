package routing

import "strings"

// ProviderCapability flags what a provider supports.
type ProviderCapability struct {
	ToolCalls       bool
	Streaming       bool
	Vision          bool
	Thinking        bool
	Embeddings      bool
	TTS             bool
	STT             bool
	ImageGeneration bool
}

// ProviderCapabilities maps provider names to their capability sets.
// This is the canonical capability matrix for routing decisions.
// Default: unknown providers are assumed to NOT support tool calls (strict policy).
var ProviderCapabilities = map[string]ProviderCapability{
	// Subscription providers — no modality support (chat-only)
	"claude-max": {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},
	"anthropic":  {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},
	"meridian":   {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},
	// EVO-11: Vision=false — normalizeContent() drops image_url parts silently;
	// Codex backend (chatgpt.com/backend-api/codex/responses) has no vision support.
	"codex": {ToolCalls: true, Streaming: true, Vision: false, Thinking: false},
	// copilot: Thinking=false — GitHub Copilot does not expose a model-aware thinking/budget_tokens
	// API. Setting true globally would route thinking-capable requests to Copilot incorrectly.
	// Revisit per-model when Copilot exposes extended thinking for specific models.
	"copilot":  {ToolCalls: true, Streaming: true, Vision: true, Thinking: false},
	"opencode": {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},

	// API providers (via Bifrost)
	// OpenAI: full modality support (embeddings, TTS, STT, image generation)
	"openai": {
		ToolCalls: true, Streaming: true, Vision: true, Thinking: true,
		Embeddings: true, TTS: true, STT: true, ImageGeneration: true,
	},
	// Gemini: embeddings + image generation; no TTS/STT in gateway contract
	"gemini": {
		ToolCalls: true, Streaming: true, Vision: true, Thinking: false,
		Embeddings: true, ImageGeneration: true,
	},
	"openrouter": {ToolCalls: true, Streaming: true, Vision: true, Thinking: false},
	// MiniMax: TTS + image generation; no embeddings/STT in gateway contract
	"minimax": {
		ToolCalls: true, Streaming: true, Vision: true, Thinking: true,
		TTS: true, ImageGeneration: true,
	},
	// Bedrock: conservative default (safe for Nova models which reject tool calls).
	// For per-model truth, use BedrockModelCapabilities(modelAlias).
	"bedrock": {ToolCalls: false, Streaming: true, Vision: false, Thinking: false},
}

var providerAliases = map[string]string{
	"openai-api": "openai",
}

// CanonicalProviderName normalizes display/runtime aliases to provider IDs used
// by routing policy, usage classification, and Bifrost account lookup.
func CanonicalProviderName(provider string) string {
	if canonical, ok := providerAliases[provider]; ok {
		return canonical
	}
	return provider
}

// SupportsToolCalls returns whether a provider supports tool/function calling.
func SupportsToolCalls(provider string) bool {
	provider = CanonicalProviderName(provider)
	if cap, ok := ProviderCapabilities[provider]; ok {
		return cap.ToolCalls
	}
	return false // strict default: unknown providers don't support tool calls
}

// SupportsToolCallsForModel returns whether a specific provider+model combination
// supports tool/function calling. For Bedrock, this uses per-model capability truth
// instead of the conservative provider-level default, so Claude models on Bedrock
// are not incorrectly skipped. For all other providers, delegates to SupportsToolCalls.
func SupportsToolCallsForModel(provider, model string) bool {
	if provider == "bedrock" {
		return BedrockModelCapabilities(model).ToolCalls
	}
	return SupportsToolCalls(provider)
}

// SupportsStreaming returns whether a provider supports streaming responses.
func SupportsStreaming(provider string) bool {
	provider = CanonicalProviderName(provider)
	if cap, ok := ProviderCapabilities[provider]; ok {
		return cap.Streaming
	}
	return true // safe default: most providers support streaming
}

// SupportsModality returns whether a provider supports the given modality.
// Canonical modality strings: "embeddings", "tts", "stt", "image_generation".
// Strict false defaults: unknown provider → false, unknown modality → false.
func SupportsModality(provider, modality string) bool {
	provider = CanonicalProviderName(provider)
	cap, ok := ProviderCapabilities[provider]
	if !ok {
		return false
	}
	switch modality {
	case "embeddings":
		return cap.Embeddings
	case "tts":
		return cap.TTS
	case "stt":
		return cap.STT
	case "image_generation":
		return cap.ImageGeneration
	default:
		return false
	}
}

// bedrockModelCapabilities maps Bedrock model aliases (as used in the router,
// e.g. "claude-opus-4.7") to their truthful capability sets.
//
// Truth basis:
//   - Claude models on Bedrock: tool calls ✓, vision ✓, thinking ✓ (opus/sonnet only)
//   - Nova Micro/Lite: no tool calls, no vision, no thinking
//   - Nova Pro: vision ✓, tool calls ✓ (Bedrock Converse API supports them — P10.78)
//   - Nova 2 Lite: same restriction as Nova v1 Lite
var bedrockModelCapabilities = map[string]ProviderCapability{
	// Anthropic Claude via Bedrock — full capability
	"claude-opus-4.7":   {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},
	"claude-sonnet-4.6": {ToolCalls: true, Streaming: true, Vision: true, Thinking: true},
	// Haiku 4.5 does not support extended thinking (budget_tokens param rejected by Bedrock)
	"claude-haiku-4.5": {ToolCalls: true, Streaming: true, Vision: true, Thinking: false},

	// Amazon Nova — tool calls rejected at parseChatRequest layer for safety
	// Exception: Nova Pro supports tool calls via Bedrock Converse API (P10.78).
	"nova-micro":  {ToolCalls: false, Streaming: true, Vision: false, Thinking: false},
	"nova-lite":   {ToolCalls: false, Streaming: true, Vision: false, Thinking: false},
	"nova-pro":    {ToolCalls: true, Streaming: true, Vision: true, Thinking: false},
	"nova-2-lite": {ToolCalls: false, Streaming: true, Vision: false, Thinking: false},
}

// BedrockModelCapabilities returns the truthful capability set for a specific
// Bedrock model alias (e.g. "claude-opus-4.7" or "bedrock/claude-opus-4.7").
// Falls back to the conservative provider-level default for unknown aliases.
func BedrockModelCapabilities(modelAlias string) ProviderCapability {
	alias := strings.TrimPrefix(modelAlias, "bedrock/")
	if cap, ok := bedrockModelCapabilities[alias]; ok {
		return cap
	}
	// Conservative default: unknown Bedrock model → no tool calls, no vision, no thinking
	return ProviderCapabilities["bedrock"]
}

// BedrockModelAliases returns the sorted list of known Bedrock model aliases.
// Used by observability endpoints to expose per-model capability truth.
func BedrockModelAliases() []string {
	aliases := make([]string, 0, len(bedrockModelCapabilities))
	for alias := range bedrockModelCapabilities {
		aliases = append(aliases, alias)
	}
	return aliases
}
