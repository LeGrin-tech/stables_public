package handlers

import (
	"encoding/json"
	"testing"
)

// TestRewriteGPT5MaxTokens_GPT55_RewritesMaxTokens verifies that for openai/gpt-5.5,
// max_tokens is renamed to max_completion_tokens in the outbound body.
// RED: fails before rewriteGPT5MaxTokens is implemented.
func TestRewriteGPT5MaxTokens_GPT55_RewritesMaxTokens(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":      "gpt-5.5",
		"max_tokens": 1024,
		"messages":   []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5.5")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should be absent after rewrite for gpt-5.5")
	}
	if v, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present after rewrite for gpt-5.5")
	} else if v != float64(1024) {
		t.Errorf("max_completion_tokens = %v, want 1024", v)
	}
}

// TestRewriteGPT5MaxTokens_GPT54_RewritesMaxTokens verifies gpt-5.4 also gets rewritten.
func TestRewriteGPT5MaxTokens_GPT54_RewritesMaxTokens(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":      "gpt-5.4",
		"max_tokens": 512,
		"messages":   []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5.4")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should be absent after rewrite for gpt-5.4")
	}
	if _, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present after rewrite for gpt-5.4")
	}
}

// TestRewriteGPT5MaxTokens_GPT5Mini_RewritesMaxTokens verifies gpt-5-mini also gets rewritten.
func TestRewriteGPT5MaxTokens_GPT5Mini_RewritesMaxTokens(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":      "gpt-5-mini",
		"max_tokens": 256,
		"messages":   []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5-mini")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should be absent after rewrite for gpt-5-mini")
	}
	if _, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present after rewrite for gpt-5-mini")
	}
}

// TestRewriteGPT5MaxTokens_PreservesExistingMaxCompletionTokens verifies that if
// max_completion_tokens is already present, it is NOT overwritten.
func TestRewriteGPT5MaxTokens_PreservesExistingMaxCompletionTokens(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":                 "gpt-5.5",
		"max_tokens":            1024,
		"max_completion_tokens": 2048,
		"messages":              []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5.5")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// max_completion_tokens should be preserved at 2048, not overwritten by max_tokens
	if v, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present")
	} else if v != float64(2048) {
		t.Errorf("max_completion_tokens = %v, want 2048 (should not be overwritten)", v)
	}
	// max_tokens should be removed (it was present but max_completion_tokens took priority)
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should be removed even when max_completion_tokens was already present")
	}
}

// TestRewriteGPT5MaxTokens_NonGPT5_Unchanged verifies that gpt-4o keeps max_tokens.
func TestRewriteGPT5MaxTokens_NonGPT5_Unchanged(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":      "gpt-4o",
		"max_tokens": 1024,
		"messages":   []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-4o")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if v, ok := req["max_tokens"]; !ok {
		t.Error("max_tokens should be preserved for gpt-4o")
	} else if v != float64(1024) {
		t.Errorf("max_tokens = %v, want 1024", v)
	}
	if _, ok := req["max_completion_tokens"]; ok {
		t.Error("max_completion_tokens should NOT be added for gpt-4o")
	}
}

// TestRewriteGPT5MaxTokens_NoMaxTokens_Noop verifies that if max_tokens is absent,
// the body is returned unchanged for GPT-5 models.
func TestRewriteGPT5MaxTokens_NoMaxTokens_Noop(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":    "gpt-5.5",
		"messages": []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5.5")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should not appear")
	}
	if _, ok := req["max_completion_tokens"]; ok {
		t.Error("max_completion_tokens should not be injected when max_tokens was absent")
	}
}

// TestRewriteGPT5MaxTokens_StreamPreservesOtherFields verifies stream and tools are untouched.
func TestRewriteGPT5MaxTokens_StreamPreservesOtherFields(t *testing.T) {
	body := mustMarshal(map[string]interface{}{
		"model":      "gpt-5.5",
		"max_tokens": 500,
		"stream":     true,
		"tools": []interface{}{
			map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name": "get_weather",
				},
			},
		},
		"tool_choice": "auto",
		"messages":    []interface{}{},
	})
	out := rewriteGPT5MaxTokens(body, "gpt-5.5")
	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// max_tokens rewritten
	if _, ok := req["max_tokens"]; ok {
		t.Error("max_tokens should be absent")
	}
	if _, ok := req["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present")
	}
	// stream preserved
	if v, ok := req["stream"].(bool); !ok || !v {
		t.Error("stream should be preserved as true")
	}
	// tools preserved
	if _, ok := req["tools"]; !ok {
		t.Error("tools should be preserved")
	}
	// tool_choice preserved
	if v, ok := req["tool_choice"].(string); !ok || v != "auto" {
		t.Error("tool_choice should be preserved as 'auto'")
	}
}

// mustMarshal is a test helper that panics on marshal error.
func mustMarshal(v interface{}) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
