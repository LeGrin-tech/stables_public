package models

import (
	"math"
	"testing"
)

func TestEstimateCostUSD_SubscriptionFree(t *testing.T) {
	free := []string{"copilot", "codex", "opencode", "claude-max", "meridian", "openai-pro-1"}
	for _, p := range free {
		cost := EstimateCostUSD(p, "gpt-4o", 1000, 500)
		if cost != 0 {
			t.Errorf("provider %q should be free, got %.6f", p, cost)
		}
	}
}

func TestEstimateCostUSD_KnownModels(t *testing.T) {
	tests := []struct {
		provider  string
		model     string
		tokensIn  int
		tokensOut int
		wantMin   float64
		wantMax   float64
	}{
		{"openai", "gpt-4o", 1000, 500, 0.007, 0.008},                              // 1000*2.5e-6 + 500*10e-6 = 0.0025+0.005 = 0.0075
		{"openai", "gpt-4o-mini", 1000, 500, 0.0004, 0.0005},                       // 1000*0.15e-6 + 500*0.6e-6 = 0.00015+0.0003 = 0.00045
		{"anthropic", "claude-sonnet-4-20250514", 1000, 500, 0.010, 0.011},         // 1000*3e-6 + 500*15e-6 = 0.003+0.0075 = 0.0105
		{"gemini", "gemini-2.5-flash", 1000, 500, 0.0004, 0.0005},                  // 1000*0.15e-6 + 500*0.6e-6 = 0.00045
		{"openrouter", "openrouter/x-ai/grok-4-fast", 1000, 500, 0.00044, 0.00046}, // 1000*0.20e-6 + 500*0.50e-6 = 0.00045
		{"bedrock", "amazon.nova-lite-v1:0", 1000, 500, 0.00017, 0.00019},          // 1000*0.06e-6 + 500*0.24e-6 = 0.00018
		{"bedrock", "bedrock/nova-2-lite", 1000, 500, 0.00029, 0.00031},            // 1000*0.10e-6 + 500*0.40e-6 = 0.00030
	}
	for _, tt := range tests {
		cost := EstimateCostUSD(tt.provider, tt.model, tt.tokensIn, tt.tokensOut)
		if cost < tt.wantMin || cost > tt.wantMax {
			t.Errorf("%s/%s: cost=%.6f, want [%.6f, %.6f]", tt.provider, tt.model, cost, tt.wantMin, tt.wantMax)
		}
	}
}

func TestEstimateCostUSD_PrefixMatch(t *testing.T) {
	// Versioned model name should match base model
	cost := EstimateCostUSD("openai", "gpt-4o-2024-08-06", 1000, 500)
	if cost == 0 {
		t.Error("versioned gpt-4o model should have non-zero cost")
	}
	// Should match the gpt-4o pricing
	expected := EstimateCostUSD("openai", "gpt-4o", 1000, 500)
	if math.Abs(cost-expected) > 0.0001 {
		t.Errorf("versioned cost=%.6f, base cost=%.6f", cost, expected)
	}
}

func TestEstimateCostUSD_UnknownModel(t *testing.T) {
	cost := EstimateCostUSD("openai", "totally-unknown-model", 1000, 500)
	if cost != 0 {
		t.Errorf("unknown model should return 0, got %.6f", cost)
	}
}

func TestEstimateCostUSD_ZeroTokens(t *testing.T) {
	cost := EstimateCostUSD("openai", "gpt-4o", 0, 0)
	if cost != 0 {
		t.Errorf("zero tokens should be zero cost, got %.6f", cost)
	}
}

func TestEstimateCostUSD_EmbeddingsOutputFree(t *testing.T) {
	cost := EstimateCostUSD("openai", "text-embedding-3-small", 1000, 0)
	if cost == 0 {
		t.Error("embedding input should have non-zero cost")
	}
	// Output tokens should not contribute
	costWithOutput := EstimateCostUSD("openai", "text-embedding-3-small", 1000, 500)
	if cost != costWithOutput {
		t.Errorf("embedding output should be free: %.6f != %.6f", cost, costWithOutput)
	}
}

func TestResolveCostAlias(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"claude-sonnet-4-6", "claude-sonnet-4-20250514"},
		{"meridian/claude-sonnet-4-6", "claude-sonnet-4-20250514"},
		{"claude-opus-4-6", "claude-3-opus-20240229"},
		{"bedrock/claude-opus-4.7", "anthropic.claude-opus-4-7"},
		{"bedrock/nova-lite", "amazon.nova-lite-v1:0"},
		{"bedrock/nova-2-lite", "us.amazon.nova-2-lite-v1:0"},
		{"openrouter/x-ai/grok-4-fast", "openrouter/x-ai/grok-4-fast"},
		{"meridian/gpt-4o", "gpt-4o"}, // generic meridian/ strip
		{"gpt-4o", "gpt-4o"},          // passthrough
	}
	for _, tt := range tests {
		got := resolveCostAlias(tt.input)
		if got != tt.want {
			t.Errorf("resolveCostAlias(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestEstimateCostUSD_BedrockAlias(t *testing.T) {
	cost := EstimateCostUSD("bedrock", "bedrock/claude-opus-4.7", 1000, 500)
	if cost == 0 {
		t.Fatal("expected non-zero Bedrock alias cost")
	}
}

func TestEstimateCostUSD_CostAliases(t *testing.T) {
	// claude-sonnet-4-6 should resolve to claude-sonnet-4-20250514 pricing
	cost := EstimateCostUSD("anthropic", "claude-sonnet-4-6", 1000, 500)
	expected := EstimateCostUSD("anthropic", "claude-sonnet-4-20250514", 1000, 500)
	if cost == 0 || math.Abs(cost-expected) > 0.0001 {
		t.Errorf("alias cost=%.6f, canonical=%.6f", cost, expected)
	}
}

func TestEstimateCostUSD_GPT41(t *testing.T) {
	cost := EstimateCostUSD("openai", "gpt-4.1", 1000, 500)
	if cost == 0 {
		t.Error("gpt-4.1 should have non-zero cost")
	}
	// gpt-4.1: 1000*2e-6 + 500*8e-6 = 0.002+0.004 = 0.006
	if math.Abs(cost-0.006) > 0.001 {
		t.Errorf("gpt-4.1 cost=%.6f, want ~0.006", cost)
	}
}

func TestMatchModelPrefix_LongestMatch(t *testing.T) {
	// "gpt-4o-mini" should match "gpt-4o-mini" not "gpt-4o"
	cost := EstimateCostUSD("openai", "gpt-4o-mini-2024-07-18", 1000, 500)
	miniCost := EstimateCostUSD("openai", "gpt-4o-mini", 1000, 500)
	if math.Abs(cost-miniCost) > 0.0001 {
		t.Errorf("should match gpt-4o-mini not gpt-4o: got %.6f, want %.6f", cost, miniCost)
	}
}
