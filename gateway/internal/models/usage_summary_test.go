package models

import "testing"

func TestSummarizeUsage_Empty(t *testing.T) {
	s := SummarizeUsage(nil)
	if s.TotalRequests != 0 {
		t.Errorf("expected 0 requests, got %d", s.TotalRequests)
	}
}

func TestSummarizeUsage_Aggregation(t *testing.T) {
	logs := []UsageLog{
		{IsPaid: false, TokensInput: 100, TokensOutput: 50, CostUSD: 0, LatencyMs: 200, ProviderUsed: "claude-max"},
		{IsPaid: true, TokensInput: 200, TokensOutput: 100, CostUSD: 0.05, LatencyMs: 300, ProviderUsed: "anthropic"},
		{IsPaid: false, TokensInput: 150, TokensOutput: 75, CostUSD: 0, LatencyMs: 250, ProviderUsed: "claude-max", ErrorMessage: "timeout"},
	}

	s := SummarizeUsage(logs)
	if s.TotalRequests != 3 {
		t.Errorf("total: expected 3, got %d", s.TotalRequests)
	}
	if s.PaidRequests != 1 {
		t.Errorf("paid: expected 1, got %d", s.PaidRequests)
	}
	if s.UnpaidRequests != 2 {
		t.Errorf("unpaid: expected 2, got %d", s.UnpaidRequests)
	}
	if s.TotalTokensIn != 450 {
		t.Errorf("tokens_in: expected 450, got %d", s.TotalTokensIn)
	}
	if s.TotalTokensOut != 225 {
		t.Errorf("tokens_out: expected 225, got %d", s.TotalTokensOut)
	}
	if s.TotalCostUSD != 0.05 {
		t.Errorf("cost: expected 0.05, got %f", s.TotalCostUSD)
	}
	if s.ErrorCount != 1 {
		t.Errorf("errors: expected 1, got %d", s.ErrorCount)
	}
	if s.AvgLatencyMs != 250 {
		t.Errorf("avg_latency: expected 250, got %d", s.AvgLatencyMs)
	}
}

func TestBreakdownByProvider(t *testing.T) {
	logs := []UsageLog{
		{ProviderUsed: "claude-max", TokensInput: 100, TokensOutput: 50},
		{ProviderUsed: "claude-max", TokensInput: 200, TokensOutput: 100, ErrorMessage: "err"},
		{ProviderUsed: "openai-pro-1", TokensInput: 150, TokensOutput: 75, CostUSD: 0.03},
	}

	breakdown := BreakdownByProvider(logs)
	if len(breakdown) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(breakdown))
	}

	// Find claude-max in results
	var cm *ProviderBreakdown
	for i := range breakdown {
		if breakdown[i].Provider == "claude-max" {
			cm = &breakdown[i]
		}
	}
	if cm == nil {
		t.Fatal("claude-max not found in breakdown")
	}
	if cm.RequestCount != 2 {
		t.Errorf("claude-max requests: expected 2, got %d", cm.RequestCount)
	}
	if cm.TokensIn != 300 {
		t.Errorf("claude-max tokens_in: expected 300, got %d", cm.TokensIn)
	}
	if cm.ErrorCount != 1 {
		t.Errorf("claude-max errors: expected 1, got %d", cm.ErrorCount)
	}
}
