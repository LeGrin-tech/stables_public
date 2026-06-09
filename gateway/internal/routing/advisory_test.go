package routing

import (
	"testing"
)

func TestClassifyRequest_Simple(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	c := ClassifyRequest(body, false)
	if c.Complexity != ComplexitySimple {
		t.Errorf("complexity = %q, want simple", c.Complexity)
	}
	if c.MessageCount != 1 {
		t.Errorf("message_count = %d, want 1", c.MessageCount)
	}
}

func TestClassifyRequest_ToolUse(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	c := ClassifyRequest(body, true)
	if c.Complexity != ComplexityMedium {
		t.Errorf("complexity = %q, want medium", c.Complexity)
	}
	if c.Reason != "tool use" {
		t.Errorf("reason = %q", c.Reason)
	}
}

func TestClassifyRequest_ReasoningMarkers(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"Please think through step by step and then analyze the architecture tradeoffs of distributed caching vs database consistency"}]}`)
	c := ClassifyRequest(body, false)
	if c.Complexity != ComplexityReasoning {
		t.Errorf("complexity = %q, want reasoning (2+ reasoning markers)", c.Complexity)
	}
}

func TestClassifyRequest_TechnicalComplex(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"Implement a distributed microservice architecture with kubernetes deployment, oauth jwt authentication, graphql api layer, and caching protocol for database consistency"}]}`)
	c := ClassifyRequest(body, false)
	if c.Complexity != ComplexityComplex && c.Complexity != ComplexityReasoning {
		t.Errorf("complexity = %q, want complex or reasoning (heavy technical terms)", c.Complexity)
	}
	if c.Score <= 0 {
		t.Errorf("score should be positive, got %f", c.Score)
	}
}

func TestClassifyRequest_CodePresence(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"Refactor this class to implement the async function with algorithm optimization and debug the race condition"}]}`)
	c := ClassifyRequest(body, false)
	if c.Complexity == ComplexitySimple {
		t.Errorf("complexity = %q, should be above simple with code + technical patterns", c.Complexity)
	}
}

func TestClassifyRequest_ToolUseBump(t *testing.T) {
	// Simple prompt but with tools → bumped to medium
	body := []byte(`{"messages":[{"role":"user","content":"hello"}]}`)
	c := ClassifyRequest(body, true)
	if c.Complexity != ComplexityMedium {
		t.Errorf("complexity = %q, want medium (tool use bump)", c.Complexity)
	}
}

func TestAdvisorySelectAll_Simple(t *testing.T) {
	candidates := []ProviderEntry{
		{Name: "copilot", Type: TypeSubscription},
		{Name: "claude-max", Type: TypeSubscription},
	}
	result := AdvisorySelectAll(candidates, AdvisoryClassification{Complexity: ComplexitySimple})
	// Simple: no reordering
	if result[0].Name != "copilot" {
		t.Errorf("simple should preserve order, got %s first", result[0].Name)
	}
}

func TestAdvisorySelectAll_Complex(t *testing.T) {
	candidates := []ProviderEntry{
		{Name: "bedrock", Type: TypeSubscription},    // no thinking
		{Name: "claude-max", Type: TypeSubscription}, // has thinking
	}
	result := AdvisorySelectAll(candidates, AdvisoryClassification{Complexity: ComplexityComplex})
	// Complex: claude-max (thinking=true) should come first
	if result[0].Name != "claude-max" {
		t.Errorf("complex should prefer capable, got %s first", result[0].Name)
	}
}

func TestAdvisorySelectAll_Medium(t *testing.T) {
	candidates := []ProviderEntry{
		{Name: "copilot", Type: TypeSubscription},
		{Name: "claude-max", Type: TypeSubscription},
	}
	result := AdvisorySelectAll(candidates, AdvisoryClassification{Complexity: ComplexityMedium})
	// Medium: preserve order
	if result[0].Name != "copilot" {
		t.Errorf("medium should preserve order, got %s first", result[0].Name)
	}
}

func TestAdvisorySelectAll_SingleCandidate(t *testing.T) {
	candidates := []ProviderEntry{{Name: "copilot"}}
	result := AdvisorySelectAll(candidates, AdvisoryClassification{Complexity: ComplexityComplex})
	if len(result) != 1 || result[0].Name != "copilot" {
		t.Error("single candidate should be unchanged")
	}
}

func TestRecommendFromChain_SkipsIncompatibleAndRanksWithoutMutatingBaseline(t *testing.T) {
	chain := []ChainStep{
		{Provider: "copilot", Models: []string{"copilot/claude-sonnet-4.6"}},
		{Provider: "codex", Models: []string{"codex/claude-sonnet-4.6"}},
		{Provider: "opencode", Models: []string{"minimax/minimax-m2.5"}},
	}
	rec := RecommendFromChain(chain, AdvisoryClassification{Complexity: ComplexityReasoning})

	if rec.RecommendedProvider != "opencode" {
		t.Fatalf("RecommendedProvider = %q, want opencode", rec.RecommendedProvider)
	}
	if rec.IncompatibleSkippedCount != 1 || rec.IncompatibleSkipped[0] != "codex" {
		t.Fatalf("skipped = %d/%v, want codex incompatible skip", rec.IncompatibleSkippedCount, rec.IncompatibleSkipped)
	}
	if chain[0].Provider != "copilot" {
		t.Fatalf("baseline chain mutated, first provider = %q", chain[0].Provider)
	}
}
