package models

// StrategyConfidence labels how confident the savings estimate is.
const (
	ConfidenceHigh   = "high"   // both actual and projected costs are from known pricing
	ConfidenceMedium = "medium" // one side is estimated
	ConfidenceLow    = "low"    // significant estimation or unknown model
	ConfidenceNone   = "none"   // no savings calculation possible
)

// SavingsEstimate holds the projected savings and confidence for a request.
type SavingsEstimate struct {
	ProjectedSavingsUSD float64
	StrategyConfidence  string
	APIReferenceCost    float64 // what it would cost on the cheapest API provider
}

// EstimateSavings calculates how much a free/subscription-routed request saved
// compared to the cheapest available API provider for the same model family.
//
// Logic:
// - If the request went to a paid API provider, savings = 0 (no savings)
// - If the request went to a free subscription provider, savings = API reference cost
// - Reference cost uses the canonical API model for the same family
func EstimateSavings(provider, model string, tokensIn, tokensOut int, routerMode, smartStrategy string) SavingsEstimate {
	// Only calculate savings for routed requests (smart/auto/free/mini modes)
	if routerMode == "" || routerMode == "direct" {
		return SavingsEstimate{StrategyConfidence: ConfidenceNone}
	}

	actualCost := EstimateCostUSD(provider, model, tokensIn, tokensOut)

	// Find the reference API cost for this model family
	refModel, refProvider := apiReferenceModel(model)
	if refModel == "" {
		return SavingsEstimate{
			StrategyConfidence: ConfidenceLow,
		}
	}

	refCost := EstimateCostUSD(refProvider, refModel, tokensIn, tokensOut)
	savings := refCost - actualCost
	if savings < 0 {
		savings = 0
	}

	confidence := ConfidenceHigh
	if refCost == 0 {
		confidence = ConfidenceLow
	} else if actualCost == 0 && refCost > 0 {
		confidence = ConfidenceHigh // subscription→API comparison is well-understood
	}

	return SavingsEstimate{
		ProjectedSavingsUSD: savings,
		StrategyConfidence:  confidence,
		APIReferenceCost:    refCost,
	}
}

// apiReferenceModel returns the canonical API model and provider for cost comparison.
// Maps model families to their standard API-priced equivalent.
func apiReferenceModel(model string) (refModel, refProvider string) {
	family := modelFamilyForSavings(model)
	switch family {
	case "claude":
		return "claude-sonnet-4-20250514", "anthropic"
	case "openai":
		return "gpt-4o", "openai"
	case "gemini":
		return "gemini-2.5-flash", "gemini"
	default:
		return "", ""
	}
}

// modelFamilyForSavings extracts the model family for savings comparison.
func modelFamilyForSavings(model string) string {
	// Router mode pseudo-models
	switch model {
	case "auto", "mini", "free", "smart", "smart/advisory", "smart/cheap-first":
		return "openai" // default reference family for router modes
	}

	switch {
	case len(model) >= 7 && model[:7] == "claude-":
		return "claude"
	case len(model) >= 4 && (model[:4] == "gpt-" || model[:2] == "o1" || model[:2] == "o3"):
		return "openai"
	case len(model) >= 7 && model[:7] == "gemini-":
		return "gemini"
	default:
		return "openai" // safe default
	}
}
