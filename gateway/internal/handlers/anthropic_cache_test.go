package handlers

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCacheMinTokens(t *testing.T) {
	tests := []struct {
		model string
		want  int
	}{
		{"claude-opus-4-20250514", 4096},
		{"claude-haiku-4-5-20251001", 4096},
		{"claude-sonnet-4-20250514", 2048},
		{"claude-3-haiku-20240307", 1024},
		{"gpt-4o", 1024},
	}
	for _, tc := range tests {
		got := cacheMinTokens(tc.model)
		if got != tc.want {
			t.Errorf("cacheMinTokens(%q) = %d, want %d", tc.model, got, tc.want)
		}
	}
}

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		text string
		want int
	}{
		{"", 0},
		{"hi", 1},
		{"hello world test", 4},
		{strings.Repeat("a", 4096), 1024},
	}
	for _, tc := range tests {
		got := estimateTokens(tc.text)
		if got != tc.want {
			t.Errorf("estimateTokens(%d chars) = %d, want %d", len(tc.text), got, tc.want)
		}
	}
}

func TestInjectSystemCache_ShortString(t *testing.T) {
	body := `{"model":"claude-sonnet-4-20250514","system":"short prompt","messages":[]}`
	result := injectAnthropicCacheControl([]byte(body), "claude-sonnet-4-20250514")
	// Short system prompt should NOT be modified
	var parsed map[string]json.RawMessage
	json.Unmarshal(result, &parsed)
	var sys string
	if err := json.Unmarshal(parsed["system"], &sys); err != nil {
		t.Error("expected system to remain a string for short prompts")
	}
}

func TestInjectSystemCache_LongString(t *testing.T) {
	longPrompt := strings.Repeat("You are a helpful assistant. ", 300) // ~8400 chars ≈ 2100 tokens
	body, _ := json.Marshal(map[string]interface{}{
		"model":    "claude-sonnet-4-20250514",
		"system":   longPrompt,
		"messages": []interface{}{},
	})
	result := injectAnthropicCacheControl(body, "claude-sonnet-4-20250514")

	var parsed map[string]json.RawMessage
	json.Unmarshal(result, &parsed)

	var sysArr []map[string]interface{}
	if err := json.Unmarshal(parsed["system"], &sysArr); err != nil {
		t.Fatal("expected system to be wrapped as array")
	}
	if len(sysArr) != 1 {
		t.Fatalf("expected 1 block, got %d", len(sysArr))
	}
	if sysArr[0]["type"] != "text" {
		t.Error("expected type=text")
	}
	cc, ok := sysArr[0]["cache_control"].(map[string]interface{})
	if !ok {
		t.Fatal("expected cache_control object")
	}
	if cc["type"] != "ephemeral" {
		t.Errorf("expected cache_control.type=ephemeral, got %v", cc["type"])
	}
}

func TestInjectSystemCache_AlreadyArray(t *testing.T) {
	body := `{"model":"claude-sonnet-4-20250514","system":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}],"messages":[]}`
	result := injectAnthropicCacheControl([]byte(body), "claude-sonnet-4-20250514")
	// Already array — should NOT be modified
	if string(result) != body {
		// Compare semantically since JSON marshaling may reorder
		var orig, res map[string]json.RawMessage
		json.Unmarshal([]byte(body), &orig)
		json.Unmarshal(result, &res)
		if string(orig["system"]) != string(res["system"]) {
			t.Error("array system should be left unchanged")
		}
	}
}

func TestInjectToolsCache_ShortTools(t *testing.T) {
	body := `{"model":"claude-sonnet-4-20250514","tools":[{"name":"calc","description":"add","input_schema":{"type":"object"}}],"messages":[]}`
	result := injectAnthropicCacheControl([]byte(body), "claude-sonnet-4-20250514")

	var parsed map[string]json.RawMessage
	json.Unmarshal(result, &parsed)
	var tools []map[string]interface{}
	json.Unmarshal(parsed["tools"], &tools)
	if _, ok := tools[0]["cache_control"]; ok {
		t.Error("short tools should not get cache_control")
	}
}

func TestInjectToolsCache_LongTools(t *testing.T) {
	// Create tools array that exceeds 2048*4 = 8192 chars for sonnet
	tools := make([]map[string]interface{}, 20)
	for i := range tools {
		tools[i] = map[string]interface{}{
			"name":        strings.Repeat("tool_", 50),
			"description": strings.Repeat("A long description. ", 50),
			"input_schema": map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{"x": map[string]string{"type": "string"}},
			},
		}
	}
	body, _ := json.Marshal(map[string]interface{}{
		"model":    "claude-sonnet-4-20250514",
		"tools":    tools,
		"messages": []interface{}{},
	})

	result := injectAnthropicCacheControl(body, "claude-sonnet-4-20250514")

	var parsed map[string]json.RawMessage
	json.Unmarshal(result, &parsed)
	var resultTools []map[string]interface{}
	json.Unmarshal(parsed["tools"], &resultTools)

	// Only last tool should have cache_control
	for i, tool := range resultTools {
		_, hasCC := tool["cache_control"]
		if i == len(resultTools)-1 {
			if !hasCC {
				t.Error("last tool should have cache_control")
			}
		} else if hasCC {
			t.Errorf("tool[%d] should NOT have cache_control", i)
		}
	}
}

func TestInjectToolsCache_AlreadyHasCacheControl(t *testing.T) {
	tools := make([]map[string]interface{}, 20)
	for i := range tools {
		tools[i] = map[string]interface{}{
			"name":        strings.Repeat("tool_", 50),
			"description": strings.Repeat("A long description. ", 50),
			"input_schema": map[string]interface{}{
				"type": "object",
			},
		}
	}
	// Last tool already has cache_control
	tools[len(tools)-1]["cache_control"] = map[string]string{"type": "ephemeral"}

	body, _ := json.Marshal(map[string]interface{}{
		"model":    "claude-sonnet-4-20250514",
		"tools":    tools,
		"messages": []interface{}{},
	})

	original := string(body)
	result := injectAnthropicCacheControl(body, "claude-sonnet-4-20250514")

	// Should not be modified since last tool already has cache_control
	var origParsed, resParsed map[string]json.RawMessage
	json.Unmarshal([]byte(original), &origParsed)
	json.Unmarshal(result, &resParsed)
	if string(origParsed["tools"]) != string(resParsed["tools"]) {
		t.Error("tools with existing cache_control should not be modified")
	}
}

func TestInjectAnthropicCacheControl_NoSystemNoTools(t *testing.T) {
	body := `{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"hi"}]}`
	result := injectAnthropicCacheControl([]byte(body), "claude-sonnet-4-20250514")
	if string(result) != body {
		t.Error("body without system/tools should be unchanged")
	}
}

func TestInjectAnthropicCacheControl_InvalidJSON(t *testing.T) {
	body := `not json`
	result := injectAnthropicCacheControl([]byte(body), "claude-sonnet-4-20250514")
	if string(result) != body {
		t.Error("invalid JSON should return original")
	}
}

func TestInjectAnthropicCacheControl_OpusThreshold(t *testing.T) {
	// Opus needs 4096 tokens ≈ 16384 chars. Create system with 10000 chars (~2500 tokens)
	// Should NOT inject for opus (below threshold)
	prompt := strings.Repeat("a", 10000)
	body, _ := json.Marshal(map[string]interface{}{
		"model":    "claude-opus-4-20250514",
		"system":   prompt,
		"messages": []interface{}{},
	})
	result := injectAnthropicCacheControl(body, "claude-opus-4-20250514")

	var parsed map[string]json.RawMessage
	json.Unmarshal(result, &parsed)
	var sys string
	if err := json.Unmarshal(parsed["system"], &sys); err != nil {
		t.Error("10000 chars (~2500 tokens) should be below opus threshold of 4096 tokens")
	}
}
