package handlers

import (
	"encoding/json"
	"strings"
)

// injectAnthropicCacheControl auto-injects cache_control breakpoints into Anthropic
// request bodies for prompt caching. Modifies system prompt and last tool when content
// exceeds model-specific token thresholds.
//
// V1 parity: buildSystemPrompt() + autoCacheTools() in providers/anthropic.js.
// Prompt caching can reduce cached token costs by ~90%.
func injectAnthropicCacheControl(body []byte, model string) []byte {
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		return body
	}

	modified := false

	// 1. System prompt injection
	if raw, ok := req["system"]; ok {
		if injected, changed := injectSystemCache(raw, model); changed {
			req["system"] = injected
			modified = true
		}
	}

	// 2. Last tool injection
	if raw, ok := req["tools"]; ok {
		if injected, changed := injectToolsCache(raw, model); changed {
			req["tools"] = injected
			modified = true
		}
	}

	if !modified {
		return body
	}

	out, err := json.Marshal(req)
	if err != nil {
		return body
	}
	return out
}

// cacheMinTokens returns the minimum token count for Anthropic prompt caching
// to be effective for a given model family.
func cacheMinTokens(model string) int {
	switch {
	case modelContains(model, "opus"), modelContains(model, "haiku-4-5"):
		return 4096
	case modelContains(model, "sonnet"):
		return 2048
	default:
		return 1024
	}
}

// estimateTokens gives a rough token count (~4 chars per token for English).
func estimateTokens(text string) int {
	return (len(text) + 3) / 4
}

// injectSystemCache wraps a string system prompt with cache_control when it
// exceeds the model's caching threshold. If system is already an array (client
// sent structured content), it's left as-is.
func injectSystemCache(raw json.RawMessage, model string) (json.RawMessage, bool) {
	// Try as string first
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		if estimateTokens(str) < cacheMinTokens(model) {
			return raw, false
		}
		wrapped := []map[string]interface{}{
			{
				"type":          "text",
				"text":          str,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		}
		out, err := json.Marshal(wrapped)
		if err != nil {
			return raw, false
		}
		return out, true
	}

	// Already array — don't modify (client may have own cache_control)
	return raw, false
}

// injectToolsCache adds cache_control to the last tool if the tools array
// serialization exceeds the model's caching threshold.
func injectToolsCache(raw json.RawMessage, model string) (json.RawMessage, bool) {
	if estimateTokens(string(raw)) < cacheMinTokens(model) {
		return raw, false
	}

	var tools []map[string]interface{}
	if err := json.Unmarshal(raw, &tools); err != nil || len(tools) == 0 {
		return raw, false
	}

	// Check if last tool already has cache_control
	if _, exists := tools[len(tools)-1]["cache_control"]; exists {
		return raw, false
	}

	tools[len(tools)-1]["cache_control"] = map[string]string{"type": "ephemeral"}
	out, err := json.Marshal(tools)
	if err != nil {
		return raw, false
	}
	return out, true
}

// modelContains checks if model name contains substr.
func modelContains(model, substr string) bool {
	return strings.Contains(model, substr)
}
