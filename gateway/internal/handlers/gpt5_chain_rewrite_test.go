package handlers

import (
	"encoding/json"
	"testing"
)

// TestRewriteGPT5MaxTokens_FallbackChain_GPT55Step verifies that when a fallback chain
// step lands on a GPT-5 family model, rewriteGPT5MaxTokens is applied AFTER
// rewriteModelInBody — i.e., the composed rewrite produces a body with
// max_completion_tokens and no max_tokens.
//
// This is the regression test for the review finding: routeViaChain called
// rewriteModelInBody but did NOT call rewriteGPT5MaxTokens for each step.
func TestRewriteGPT5MaxTokens_FallbackChain_GPT55Step(t *testing.T) {
	// Simulate the original body with the initial (non-GPT-5) model
	originalBody := mustMarshal(map[string]interface{}{
		"model":      "gpt-4o",
		"max_tokens": 1024,
		"messages":   []interface{}{},
	})

	// Step 1: chain rewrites model to gpt-5.5 (as routeViaChain does)
	stepModel := "gpt-5.5"
	stepBody := rewriteModelInBody(originalBody, stepModel)

	// Step 2: GPT-5 max_tokens rewrite must also be applied (the missing step)
	stepBody = rewriteGPT5MaxTokens(stepBody, stepModel)

	var req map[string]interface{}
	if err := json.Unmarshal(stepBody, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens must be absent after chain step rewrite for gpt-5.5")
	}
	if v, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens must be present after chain step rewrite for gpt-5.5")
	} else if v != float64(1024) {
		t.Errorf("max_completion_tokens = %v, want 1024", v)
	}
	if v, ok := req["model"].(string); !ok || v != "gpt-5.5" {
		t.Errorf("model = %v, want gpt-5.5", req["model"])
	}
}

// TestRewriteGPT5MaxTokens_FallbackChain_NonGPT5Step verifies that when a fallback
// chain step lands on a non-GPT-5 model, max_tokens is preserved unchanged.
func TestRewriteGPT5MaxTokens_FallbackChain_NonGPT5Step(t *testing.T) {
	originalBody := mustMarshal(map[string]interface{}{
		"model":      "gpt-5.5",
		"max_tokens": 512,
		"messages":   []interface{}{},
	})

	stepModel := "gpt-4o"
	stepBody := rewriteModelInBody(originalBody, stepModel)
	stepBody = rewriteGPT5MaxTokens(stepBody, stepModel)

	var req map[string]interface{}
	if err := json.Unmarshal(stepBody, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if v, ok := req["max_tokens"]; !ok {
		t.Error("max_tokens must be preserved for non-GPT-5 chain step")
	} else if v != float64(512) {
		t.Errorf("max_tokens = %v, want 512", v)
	}
	if _, ok := req["max_completion_tokens"]; ok {
		t.Error("max_completion_tokens must NOT be added for non-GPT-5 chain step")
	}
}

// TestRewriteGPT5MaxTokens_FallbackChain_GPT5MiniStep verifies gpt-5-mini in a chain step.
func TestRewriteGPT5MaxTokens_FallbackChain_GPT5MiniStep(t *testing.T) {
	originalBody := mustMarshal(map[string]interface{}{
		"model":      "claude-3-5-sonnet",
		"max_tokens": 2048,
		"messages":   []interface{}{},
	})

	stepModel := "gpt-5-mini"
	stepBody := rewriteModelInBody(originalBody, stepModel)
	stepBody = rewriteGPT5MaxTokens(stepBody, stepModel)

	var req map[string]interface{}
	if err := json.Unmarshal(stepBody, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens must be absent for gpt-5-mini chain step")
	}
	if v, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens must be present for gpt-5-mini chain step")
	} else if v != float64(2048) {
		t.Errorf("max_completion_tokens = %v, want 2048", v)
	}
}

// TestRewriteGPT5MaxTokens_FallbackChain_NoMaxTokens_Noop verifies that if the original
// body has no max_tokens, a GPT-5 chain step does not inject max_completion_tokens.
func TestRewriteGPT5MaxTokens_FallbackChain_NoMaxTokens_Noop(t *testing.T) {
	originalBody := mustMarshal(map[string]interface{}{
		"model":    "gpt-4o",
		"messages": []interface{}{},
	})

	stepModel := "gpt-5.5"
	stepBody := rewriteModelInBody(originalBody, stepModel)
	stepBody = rewriteGPT5MaxTokens(stepBody, stepModel)

	var req map[string]interface{}
	if err := json.Unmarshal(stepBody, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should not appear")
	}
	if _, ok := req["max_completion_tokens"]; ok {
		t.Error("max_completion_tokens should not be injected when max_tokens was absent")
	}
}
