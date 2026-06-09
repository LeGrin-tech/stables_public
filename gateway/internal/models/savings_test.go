package models

import "testing"

func TestEstimateSavings_DirectMode(t *testing.T) {
	s := EstimateSavings("openai", "gpt-4o", 1000, 500, "direct", "")
	if s.StrategyConfidence != ConfidenceNone {
		t.Errorf("direct mode should have no savings, got confidence=%q", s.StrategyConfidence)
	}
	if s.ProjectedSavingsUSD != 0 {
		t.Errorf("direct mode savings should be 0, got %.6f", s.ProjectedSavingsUSD)
	}
}

func TestEstimateSavings_EmptyMode(t *testing.T) {
	s := EstimateSavings("openai", "gpt-4o", 1000, 500, "", "")
	if s.StrategyConfidence != ConfidenceNone {
		t.Errorf("empty mode should have no savings, got confidence=%q", s.StrategyConfidence)
	}
}

func TestEstimateSavings_FreeProvider(t *testing.T) {
	// copilot is free, reference for openai family is gpt-4o
	s := EstimateSavings("copilot", "gpt-4o", 1000, 500, "smart", "cheap-first")
	if s.ProjectedSavingsUSD <= 0 {
		t.Errorf("free provider should have positive savings, got %.6f", s.ProjectedSavingsUSD)
	}
	if s.StrategyConfidence != ConfidenceHigh {
		t.Errorf("confidence = %q, want high", s.StrategyConfidence)
	}
	// Savings should equal the API reference cost (since actual cost = 0)
	if s.ProjectedSavingsUSD != s.APIReferenceCost {
		t.Errorf("savings=%.6f should equal ref cost=%.6f for free provider", s.ProjectedSavingsUSD, s.APIReferenceCost)
	}
}

func TestEstimateSavings_PaidProvider(t *testing.T) {
	// openai API used directly — no savings
	s := EstimateSavings("openai", "gpt-4o", 1000, 500, "auto", "")
	if s.ProjectedSavingsUSD != 0 {
		t.Errorf("paid provider should have 0 savings, got %.6f", s.ProjectedSavingsUSD)
	}
}

func TestEstimateSavings_ClaudeFamily(t *testing.T) {
	s := EstimateSavings("claude-max", "claude-sonnet-4-20250514", 1000, 500, "free", "")
	if s.ProjectedSavingsUSD <= 0 {
		t.Errorf("claude-max should save vs API, got %.6f", s.ProjectedSavingsUSD)
	}
	if s.StrategyConfidence != ConfidenceHigh {
		t.Errorf("confidence = %q, want high", s.StrategyConfidence)
	}
}

func TestEstimateSavings_RouterModePseudo(t *testing.T) {
	s := EstimateSavings("copilot", "smart/cheap-first", 1000, 500, "smart", "cheap-first")
	if s.ProjectedSavingsUSD <= 0 {
		t.Errorf("smart pseudo-model should have savings, got %.6f", s.ProjectedSavingsUSD)
	}
}

func TestModelFamilyForSavings(t *testing.T) {
	tests := []struct {
		model string
		want  string
	}{
		{"claude-3-opus-20240229", "claude"},
		{"gpt-4o", "openai"},
		{"o1-mini", "openai"},
		{"gemini-2.5-flash", "gemini"},
		{"auto", "openai"},
		{"smart/advisory", "openai"},
		{"unknown", "openai"},
	}
	for _, tt := range tests {
		got := modelFamilyForSavings(tt.model)
		if got != tt.want {
			t.Errorf("model=%q: got %q, want %q", tt.model, got, tt.want)
		}
	}
}

func TestAPIReferenceModel(t *testing.T) {
	tests := []struct {
		model        string
		wantModel    string
		wantProvider string
	}{
		{"claude-3-opus-20240229", "claude-sonnet-4-20250514", "anthropic"},
		{"gpt-4o", "gpt-4o", "openai"},
		{"gemini-2.5-flash", "gemini-2.5-flash", "gemini"},
	}
	for _, tt := range tests {
		m, p := apiReferenceModel(tt.model)
		if m != tt.wantModel || p != tt.wantProvider {
			t.Errorf("model=%q: got (%q,%q), want (%q,%q)", tt.model, m, p, tt.wantModel, tt.wantProvider)
		}
	}
}
