package routing

import "strings"

// RouterMode defines how a request is routed through the provider lineup.
// These are first-class product surfaces with policy, economics, and observability implications.
type RouterMode string

const (
	// ModeDirect means a concrete model was requested — route to the matching provider.
	// No implicit fallback, no router magic. The requested model IS the routed model.
	ModeDirect RouterMode = "direct"

	// ModeAuto uses the client/profile's configured fallback chain.
	// This is profile-specific behavior, NOT a global complexity classifier.
	ModeAuto RouterMode = "auto"

	// ModeMini routes to the cheapest capable model for the request.
	// Typically maps to small/fast models (Haiku, GPT-4o-mini, Gemini Flash).
	ModeMini RouterMode = "mini"

	// ModeFree routes only through free/subscription providers.
	// Never falls back to paid API providers. Fails if no free path is available.
	ModeFree RouterMode = "free"

	// ModeSmart is a strategy envelope — the actual routing decision is delegated
	// to a named strategy (advisory, cheap-first, etc.).
	ModeSmart RouterMode = "smart"
)

// SmartStrategy identifies which smart routing algorithm to use.
type SmartStrategy string

const (
	// StrategyAdvisory uses a classifier to recommend the best provider/model.
	StrategyAdvisory SmartStrategy = "advisory"

	// StrategyCheapFirst tries the cheapest provider first, escalates on failure.
	StrategyCheapFirst SmartStrategy = "cheap-first"

	// Future strategies — architecture must preserve these names.
	StrategyHeuristic      SmartStrategy = "smart_heur"
	StrategyTinyModel      SmartStrategy = "smart_tiny"
	StrategyParallelJudge  SmartStrategy = "smart_parallel"
	StrategyProviderAssist SmartStrategy = "smart_prov"
)

// ChainStep defines one step in a fallback chain.
// Mirrors v1 structure: { provider: "copilot", models: ["copilot/claude-sonnet-4.6"] }
type ChainStep struct {
	Provider string   `json:"provider"`
	Models   []string `json:"models"`
}

// ResolveRouterMode determines the RouterMode from a model string.
// Accepts both "auto" and "router/auto" formats (v1 uses "router/" prefix).
func ResolveRouterMode(model string) (RouterMode, SmartStrategy) {
	// Strip "router/" prefix if present
	m := model
	if strings.HasPrefix(m, "router/") {
		m = strings.TrimPrefix(m, "router/")
	}

	switch m {
	case "auto":
		return ModeAuto, ""
	case "mini":
		return ModeMini, ""
	case "free":
		return ModeFree, ""
	case "smart":
		return ModeSmart, StrategyCheapFirst // default strategy
	case "smart/advisory":
		return ModeSmart, StrategyAdvisory
	case "smart/cheap-first":
		return ModeSmart, StrategyCheapFirst
	case "smart/tiny":
		return ModeSmart, StrategyTinyModel
	case "smart/parallel":
		return ModeSmart, StrategyParallelJudge
	default:
		return ModeDirect, ""
	}
}

// AutoDefaultChain is used when a client's fallback_chain is empty and mode is auto.
var AutoDefaultChain = []ChainStep{
	{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
	{Provider: "opencode", Models: []string{"minimax/minimax-m2.5"}},
}

// MiniChain provides cheap/free models for routine queries and classification.
var MiniChain = []ChainStep{
	{Provider: "copilot", Models: []string{"gpt-5-mini"}},
	{Provider: "copilot", Models: []string{"claude-haiku-4.5"}},
	{Provider: "opencode", Models: []string{"gpt-5-nano"}},
	{Provider: "opencode", Models: []string{"minimax-m2.5-free"}},
	{Provider: "openrouter", Models: []string{"meta-llama/llama-3.3-70b-instruct:free"}},
	{Provider: "openrouter", Models: []string{"google/gemma-3-27b-it:free"}},
}

// FreeChain provides zero-cost models only, alternating providers by power tier.
var FreeChain = []ChainStep{
	// Tier A — flagship-class free, 200k+ context
	{Provider: "opencode", Models: []string{"mimo-v2-pro-free"}},
	{Provider: "openrouter", Models: []string{"qwen/qwen3-next-80b-a3b-instruct:free"}},
	{Provider: "opencode", Models: []string{"qwen3.6-plus-free"}},
	{Provider: "openrouter", Models: []string{"nvidia/nemotron-3-super-120b-a12b:free"}},
	{Provider: "opencode", Models: []string{"kimi-k2.5-free"}},
	{Provider: "openrouter", Models: []string{"minimax/minimax-m2.5:free"}},
	// Tier B — mid
	{Provider: "opencode", Models: []string{"minimax-m2.5-free"}},
	{Provider: "openrouter", Models: []string{"openai/gpt-oss-120b:free"}},
	{Provider: "opencode", Models: []string{"glm-5-free"}},
	// Tier C — haiku-class
	{Provider: "opencode", Models: []string{"gpt-5-nano"}},
	{Provider: "openrouter", Models: []string{"meta-llama/llama-3.3-70b-instruct:free"}},
}

// ResolveChain returns the fallback chain for the given router mode.
// For auto mode, uses the client's chain (or AutoDefaultChain if empty).
// clientChain is only used for ModeAuto.
func ResolveChain(mode RouterMode, clientChain []ChainStep) []ChainStep {
	switch mode {
	case ModeAuto:
		if len(clientChain) > 0 {
			return clientChain
		}
		return AutoDefaultChain
	case ModeMini:
		return MiniChain
	case ModeFree:
		return FreeChain
	default:
		return nil
	}
}
