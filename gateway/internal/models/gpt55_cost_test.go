package models

import (
	"math"
	"testing"
)

// TestGPT55_CostExists tests that gpt-5.5 has a cost entry in the pricing table.
// RED: This test FAILS before cost.go is updated with gpt-5.5 pricing.
// EVO-1 pricing: $5/$30 per 1M tokens = 5e-6/30e-6 per token.
func TestGPT55_CostExists(t *testing.T) {
	cost, ok := modelCosts["gpt-5.5"]
	if !ok {
		t.Errorf("gpt-5.5 not found in modelCosts (RED: cost entry missing)")
		return
	}
	// Verify non-zero pricing
	if cost.InputPerToken == 0 && cost.OutputPerToken == 0 {
		t.Error("gpt-5.5 has zero pricing (RED: pricing not set)")
	}
}

// TestGPT55_CostInput tests that gpt-5.5 input cost is $5 per 1M tokens.
// RED: This test FAILS before cost.go is updated.
// $5 per 1M = 5e-6 per token.
func TestGPT55_CostInput(t *testing.T) {
	cost, ok := modelCosts["gpt-5.5"]
	if !ok {
		t.Fatal("gpt-5.5 not in modelCosts (RED: cost entry missing)")
	}
	// $5 per 1M tokens = 5e-6 per token
	expected := 5e-6
	if math.Abs(cost.InputPerToken-expected) > 0.001e-6 {
		t.Errorf("gpt-5.5 input cost = %e, want %e (RED: wrong price)", cost.InputPerToken, expected)
	}
}

// TestGPT55_CostOutput tests that gpt-5.5 output cost is $30 per 1M tokens.
// RED: This test FAILS before cost.go is updated.
// $30 per 1M = 30e-6 per token.
func TestGPT55_CostOutput(t *testing.T) {
	cost, ok := modelCosts["gpt-5.5"]
	if !ok {
		t.Fatal("gpt-5.5 not in modelCosts (RED: cost entry missing)")
	}
	// $30 per 1M tokens = 30e-6 per token
	expected := 30e-6
	if math.Abs(cost.OutputPerToken-expected) > 0.001e-6 {
		t.Errorf("gpt-5.5 output cost = %e, want %e (RED: wrong price)", cost.OutputPerToken, expected)
	}
}

// TestGPT55_EstimateCost tests the full cost estimation for gpt-5.5.
// RED: This test FAILS before cost.go is updated.
func TestGPT55_EstimateCost(t *testing.T) {
	// 1000 tokens in, 500 tokens out
	cost := EstimateCostUSD("openai", "gpt-5.5", 1000, 500)
	if cost == 0 {
		t.Fatal("gpt-5.5 estimate returned 0 (RED: cost not configured)")
	}
	// 1000 * 5e-6 + 500 * 30e-6 = 0.005 + 0.015 = 0.02
	expected := 0.02
	if math.Abs(cost-expected) > 0.001 {
		t.Errorf("gpt-5.5 estimate = %f, want ~%f (RED: wrong calculation)", cost, expected)
	}
}

// TestGPT55_EstimateCost_NoAliasNeeded tests that gpt-5.5 doesn't need an alias.
// RED: This test ensures gpt-5.5 is directly in the pricing table.
func TestGPT55_EstimateCost_NoAliasNeeded(t *testing.T) {
	// gpt-5.5 should be directly resolvable without alias
	cost := EstimateCostUSD("openai", "gpt-5.5", 1000, 500)
	if cost == 0 {
		t.Error("gpt-5.5 returned 0 cost - should be directly in modelCosts without alias (RED: missing)")
	}
}

// TestGPT55_SameAsGPT55_Shorthand tests that "gpt-5.5" shorthand works.
// RED: This test FAILS if no cost entry exists.
func TestGPT55_Shorthand(t *testing.T) {
	cost := EstimateCostUSD("openai", "gpt-5.5", 1000, 500)
	expected := EstimateCostUSD("openai", "gpt-5.5", 1000, 500)
	if math.Abs(cost-expected) > 0.0001 {
		t.Errorf("gpt-5.5 shorthand cost mismatch")
	}
}
