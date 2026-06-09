package minimax

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestStripProviderPrefix(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		// bare version SKUs must be normalised to canonical MiniMax- prefix
		{"normalises M2.7-highspeed to canonical", `{"model":"minimax/M2.7-highspeed","messages":[]}`, "MiniMax-M2.7-highspeed"},
		{"normalises M2.5 to canonical", `{"model":"minimax/M2.5","messages":[]}`, "MiniMax-M2.5"},
		// already-canonical names must pass through unchanged
		{"passes through canonical MiniMax-M2.5", `{"model":"minimax/MiniMax-M2.5","messages":[]}`, "MiniMax-M2.5"},
		{"passes through canonical MiniMax-M2.7-highspeed", `{"model":"minimax/MiniMax-M2.7-highspeed","messages":[]}`, "MiniMax-M2.7-highspeed"},
		// bare already-canonical SKU (no minimax/ prefix) must pass through unchanged
		{"passes through bare canonical sku", `{"model":"MiniMax-M2.5","messages":[]}`, "MiniMax-M2.5"},
		{"passes through unrelated provider", `{"model":"copilot/gpt-4","messages":[]}`, "copilot/gpt-4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := stripProviderPrefix([]byte(tc.in))
			var m map[string]interface{}
			if err := json.Unmarshal(out, &m); err != nil {
				t.Fatalf("output not valid JSON: %v", err)
			}
			if m["model"] != tc.want {
				t.Errorf("model = %v, want %q", m["model"], tc.want)
			}
		})
	}
}

func TestStripProviderPrefix_InvalidJSON(t *testing.T) {
	out := stripProviderPrefix([]byte("not json"))
	if string(out) != "not json" {
		t.Errorf("bad JSON should pass through unchanged")
	}
}

func TestCanonicalMinimaxSKU(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		// bare version SKUs get the MiniMax- prefix
		{"M2.7-highspeed", "MiniMax-M2.7-highspeed"},
		{"M2.5", "MiniMax-M2.5"},
		{"M2.0", "MiniMax-M2.0"},
		// already-canonical names pass through unchanged
		{"MiniMax-M2.5", "MiniMax-M2.5"},
		{"MiniMax-M2.7-highspeed", "MiniMax-M2.7-highspeed"},
		// unrecognised names pass through unchanged
		{"minimax-m2.5", "minimax-m2.5"},
		{"some-other-model", "some-other-model"},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got := canonicalMinimaxSKU(tc.in)
			if got != tc.want {
				t.Errorf("canonicalMinimaxSKU(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// SECTION: instrumentation helper tests

func TestShortReqID(t *testing.T) {
	id1 := shortReqID()
	id2 := shortReqID()

	// Should be 8 hex characters
	if len(id1) != 8 {
		t.Errorf("shortReqID() len = %d, want 8", len(id1))
	}

	// Should be valid hex
	_, err := parseHex(id1)
	if err != nil {
		t.Errorf("shortReqID() = %q is not valid hex: %v", id1, err)
	}

	// Should generate unique IDs
	if id1 == id2 {
		t.Errorf("shortReqID() generated duplicate IDs: %q == %q", id1, id2)
	}
}

func parseHex(s string) ([]byte, error) {
	// Simple hex validation
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return nil, fmt.Errorf("invalid hex char: %c", c)
		}
	}
	return nil, nil
}

func TestEstimateTokensIn(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		minTokens int // minimum expected token count
	}{
		{
			name:      "short message",
			body:      `{"model":"test","messages":[{"role":"user","content":"hi"}]}`,
			minTokens: 0, // "hi" = 2 chars, 2/4 = 0
		},
		{
			name:      "longer message",
			body:      `{"model":"test","messages":[{"role":"user","content":"Hello, how are you today?"}]}`,
			minTokens: 6, // "Hello, how are you today?" = 26 chars, 26/4 = 6
		},
		{
			name:      "system message counted",
			body:      `{"model":"test","system":"You are a helpful assistant.","messages":[{"role":"user","content":"hi"}]}`,
			minTokens: 7, // "You are a helpful assistant." = 29 chars, "hi" = 2 chars, total 31/4 = 7
		},
		{
			name:      "invalid JSON",
			body:      `not json`,
			minTokens: 0,
		},
		{
			name:      "empty messages",
			body:      `{"model":"test","messages":[]}`,
			minTokens: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := estimateTokensIn([]byte(tc.body))
			if got < tc.minTokens {
				t.Errorf("estimateTokensIn(%q) = %d, want >= %d", tc.body, got, tc.minTokens)
			}
		})
	}
}

// TestEstimateTokensIn_ToolsNotIgnored demonstrates that the tools field must be counted
// in token estimation. This is a regression test for the MiniMax 400 hotfix where
// tools payloads were being ignored, causing underestimation.
func TestEstimateTokensIn_ToolsNotIgnored(t *testing.T) {
	// A large tools array - each tool has name, description, and parameters schema
	// This is a realistic tool definition that would be sent to an Anthropic-compatible API
	toolsJSON := `[
		{"type":"function","function":{"name":"get_weather","description":"Get current weather for a location","parameters":{"type":"object","properties":{"location":{"type":"string","description":"City name"},"unit":{"type":"string","enum":["celsius","fahrenheit"]}},"required":["location"]}}},
		{"type":"function","function":{"name":"search_code","description":"Search across code repositories","parameters":{"type":"object","properties":{"query":{"type":"string","description":"Search query"},"repos":{"type":"array","items":{"type":"string"},"description":"List of repository names"}},"required":["query"]}}},
		{"type":"function","function":{"name":"execute_command","description":"Execute a shell command on the remote system","parameters":{"type":"object","properties":{"command":{"type":"string","description":"The command to execute"},"timeout":{"type":"number","description":"Timeout in seconds"}},"required":["command"]}}}
	]`

	// Body with messages only (small)
	messagesOnlyBody := `{"model":"test","messages":[{"role":"user","content":"hi"}]}`

	// Body with large tools array - tools alone are ~500 chars
	bodyWithLargeTools := fmt.Sprintf(`{"model":"test","messages":[{"role":"user","content":"hi"}],"tools":%s}`, toolsJSON)

	// Body with small messages but large tools should estimate higher than messages only
	tokensMessagesOnly := estimateTokensIn([]byte(messagesOnlyBody))
	tokensWithTools := estimateTokensIn([]byte(bodyWithLargeTools))

	// The tools field is ~500 chars, so it should add ~125 tokens
	if tokensWithTools <= tokensMessagesOnly {
		t.Errorf("estimateTokensIn with tools should count tools content: got withTools=%d, messagesOnly=%d; want withTools > messagesOnly",
			tokensWithTools, tokensMessagesOnly)
	}

	// Additional verification: body with large tools should have meaningful token count
	// The tools alone are ~500 chars = ~125 tokens minimum
	if tokensWithTools < 100 {
		t.Errorf("estimateTokensIn with large tools should be at least 100 tokens, got %d", tokensWithTools)
	}
}

// TestEstimateTokensIn_ContentBlocksNotIgnored verifies that messages with content as
// an array of content blocks (Anthropic format) are properly counted.
func TestEstimateTokensIn_ContentBlocksNotIgnored(t *testing.T) {
	// Anthropic format: content is an array of content blocks, not a string
	anthropicBody := `{
		"model":"test",
		"messages":[
			{"role":"user","content":[{"type":"text","text":"Hello"}]},
			{"role":"assistant","content":[{"type":"text","text":"Hi there!"},{"type":"tool_use","id":"call_123","name":"get_weather","input":{"location":"NYC"}}]},
			{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_123","content":"Sunny, 72°F"}]}
		]
	}`

	tokens := estimateTokensIn([]byte(anthropicBody))

	// "Hello" + "Hi there!" = 5 + 10 = 15 chars + tool content ~50 chars = ~65 chars / 4 = ~16 tokens minimum
	if tokens < 10 {
		t.Errorf("estimateTokensIn with Anthropic content blocks should count text content, got %d tokens", tokens)
	}
}
