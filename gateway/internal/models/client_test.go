package models

import (
	"encoding/json"
	"testing"
)

func TestFallbackChainJSON_Empty(t *testing.T) {
	c := &Client{}
	got := string(c.FallbackChainJSON())
	if got != "null" {
		t.Errorf("expected null for nil chain, got %s", got)
	}
}

func TestFallbackChainJSON_WithSteps(t *testing.T) {
	c := &Client{
		FallbackChain: []FallbackStep{
			{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
			{Provider: "codex", Models: []string{"gpt-5.4"}},
		},
	}
	got := c.FallbackChainJSON()
	var parsed []FallbackStep
	if err := json.Unmarshal(got, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(parsed) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(parsed))
	}
	if parsed[0].Provider != "copilot" {
		t.Errorf("step[0].Provider = %q, want copilot", parsed[0].Provider)
	}
	if parsed[1].Models[0] != "gpt-5.4" {
		t.Errorf("step[1].Models[0] = %q, want gpt-5.4", parsed[1].Models[0])
	}
}

func TestParseFallbackChain_Valid(t *testing.T) {
	data := `[{"provider":"meridian","models":["claude-opus-4-6"]},{"provider":"openrouter","models":["anthropic/claude-opus-4-6"]}]`
	chain := ParseFallbackChain([]byte(data))
	if len(chain) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(chain))
	}
	if chain[0].Provider != "meridian" {
		t.Errorf("step[0].Provider = %q, want meridian", chain[0].Provider)
	}
}

func TestParseFallbackChain_Empty(t *testing.T) {
	chain := ParseFallbackChain(nil)
	if chain != nil {
		t.Errorf("expected nil for nil input, got %v", chain)
	}
}

func TestParseFallbackChain_Invalid(t *testing.T) {
	chain := ParseFallbackChain([]byte("{invalid"))
	if chain != nil {
		t.Errorf("expected nil for invalid JSON, got %v", chain)
	}
}

func TestIsStrategyEnabled_Default(t *testing.T) {
	c := DefaultSmartConfig()
	if !c.IsStrategyEnabled("cheap-first") {
		t.Error("cheap-first should be enabled by default")
	}
	if !c.IsStrategyEnabled("advisory") {
		t.Error("advisory should be enabled by default")
	}
	if c.IsStrategyEnabled("unknown") {
		t.Error("unknown strategy should not be enabled")
	}
}

func TestIsStrategyEnabled_GlobalDisabled(t *testing.T) {
	c := DefaultSmartConfig()
	c.Enabled = false
	if c.IsStrategyEnabled("cheap-first") {
		t.Error("should be disabled when global Enabled=false")
	}
}

func TestIsStrategyEnabled_StrategyDisabled(t *testing.T) {
	c := DefaultSmartConfig()
	c.Strategies[0].Enabled = false // disable cheap-first
	if c.IsStrategyEnabled("cheap-first") {
		t.Error("cheap-first should be disabled when strategy Enabled=false")
	}
	if !c.IsStrategyEnabled("advisory") {
		t.Error("advisory should still be enabled")
	}
}
