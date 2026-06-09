package models

// SmartConfig represents the server-side Smart routing configuration.
// The router exposes a single smart mode; the strategies slice is the registry
// of experiments — any enabled strategy can win on a given request depending
// on classifier signals and client preferences. For the MVP this is
// environment-driven; a future pass will persist it in the database.
type SmartConfig struct {
	Enabled         bool             `json:"enabled"`
	DefaultStrategy string           `json:"default_strategy"`
	Strategies      []StrategyConfig `json:"strategies"`
}

// StrategyConfig describes a single Smart strategy's runtime-tunable surface.
type StrategyConfig struct {
	Name         string `json:"name"`
	Enabled      bool   `json:"enabled"`
	Description  string `json:"description"`
	PaidFallback bool   `json:"paid_fallback"`
	// Stage tells the dispatcher whether the strategy picks the provider
	// before the call ("pre") or post-processes the response after ("post").
	// Empty stage defaults to "pre" for backward compatibility.
	Stage string `json:"stage,omitempty"`
	// Status marks the implementation state so the dashboard can surface it:
	//   "ga"    — production-ready, enabled by default
	//   "beta"  — working end-to-end but under observation
	//   "alpha" — partially implemented, safe to toggle for experiments
	//   "planned" — registered so the UI lists it; wiring lives behind a stub
	Status string `json:"status,omitempty"`
}

// IsStrategyEnabled checks if a named strategy is enabled in the config.
func (c SmartConfig) IsStrategyEnabled(name string) bool {
	if !c.Enabled {
		return false
	}
	for _, s := range c.Strategies {
		if s.Name == name {
			return s.Enabled
		}
	}
	return false
}

// Strategy IDs — kept here (rather than scattered across the routing package)
// so the handler layer, the admin API, the dashboard, and the tests share a
// single source of truth. Routing-layer SmartStrategy constants alias these.
const (
	StrategyAdvisory          = "advisory"
	StrategyCheapFirst        = "cheap-first"
	StrategySubscriptionFirst = "subscription-first"
	StrategyComplexityCascade = "complexity-cascade"
	StrategyLanguageNormalise = "language-normalise"
	StrategyParallelJudge     = "parallel-judge"
	StrategyToolFirst         = "tool-first"
	StrategyCostCapped        = "cost-capped"
	StrategyContextSize       = "context-size"
	StrategySpeculative       = "speculative-prefetch"
	StrategyTinyModel         = "smart_tiny"
)

// DefaultSmartConfig returns the canonical strategy registry.
// Everything ships listed; only strategies whose dispatch path is actually
// wired end-to-end are Enabled=true so the dashboard reflects real status.
//
// Adding a strategy? Drop a row here, wire its Go implementation in
// gateway/internal/routing or the handler hook, flip Enabled+Status, update
// docs/ARCHITECTURE-SMART-ROUTING.md. Spaghetti prevention:
//   - one row per strategy, no splits
//   - Stage/Status drive UI + dispatcher without branching elsewhere
//   - strategies never mutate the profile; all state goes through usage_logs
func DefaultSmartConfig() SmartConfig {
	return SmartConfig{
		Enabled:         true,
		DefaultStrategy: StrategyCheapFirst,
		Strategies: []StrategyConfig{
			{
				Name:         StrategyCheapFirst,
				Enabled:      true,
				Description:  "Try cheapest subscription/free provider first, escalate on failure. No paid API fallback.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "ga",
			},
			{
				Name:         StrategyAdvisory,
				Enabled:      true,
				Description:  "Heuristic classifier recommends provider by prompt complexity (simple/medium/complex).",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "ga",
			},
			{
				Name:         StrategySubscriptionFirst,
				Enabled:      false,
				Description:  "Only paid-API providers after every subscription provider has failed or is out of quota.",
				PaidFallback: true,
				Stage:        "pre",
				Status:       "planned",
			},
			{
				Name:         StrategyComplexityCascade,
				Enabled:      false,
				Description:  "Tier 0 (mini) → tier 1 (sonnet-class) → tier 2 (opus/gpt-5.4) escalation gated by quality signal.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "planned",
			},
			{
				Name:         StrategyLanguageNormalise,
				Enabled:      false,
				Description:  "Post-process flaky-multilingual providers (MiniMax M2.x): detect CJK drift in English responses, rewrite via cheap subscription model.",
				PaidFallback: false,
				Stage:        "post",
				Status:       "planned",
			},
			{
				Name:         StrategyParallelJudge,
				Enabled:      true,
				Description:  "Issue to two subscription providers concurrently, judge via Opus; return winner. Max(cand_latency)+judge latency.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "beta",
			},
			{
				Name:         StrategyTinyModel,
				Enabled:      true,
				Description:  "Small local/subscription model classifies intent to pick the final provider.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "beta",
			},
			{
				Name:         StrategyToolFirst,
				Enabled:      false,
				Description:  "When prompt contains tool definitions, route to Anthropic-family providers; skip tool-weak models (MiniMax M2.x).",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "planned",
			},
			{
				Name:         StrategyCostCapped,
				Enabled:      false,
				Description:  "Hard per-request budget. Returns 402 with partial chain when the cap is reached mid-cascade.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "planned",
			},
			{
				Name:         StrategyContextSize,
				Enabled:      false,
				Description:  "Long prompts (>32K tokens) skip small-context models; short prompts prefer fastest tier.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "planned",
			},
			{
				Name:         StrategySpeculative,
				Enabled:      false,
				Description:  "Pre-warm tier-1 in parallel with tier-0; cancel tier-1 on fast tier-0 success. Latency-for-quota trade.",
				PaidFallback: false,
				Stage:        "pre",
				Status:       "planned",
			},
		},
	}
}

// RegisteredStrategy looks up the config row for a named strategy, returning
// ok=false when absent. Useful for dispatcher-layer fast-path checks without
// walking the slice twice.
func (c SmartConfig) RegisteredStrategy(name string) (StrategyConfig, bool) {
	for _, s := range c.Strategies {
		if s.Name == name {
			return s, true
		}
	}
	return StrategyConfig{}, false
}
