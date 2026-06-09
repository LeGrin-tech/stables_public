package handlers

import (
	"encoding/json"
	"fmt"
)

// toolCallMeta extracts tool-call presence from a request body.
// Works for both OpenAI (tools/functions) and Anthropic (tools) formats.
type toolCallMeta struct {
	Tools     json.RawMessage `json:"tools"`
	Functions json.RawMessage `json:"functions"`
}

// hasToolCalls returns true if the request body contains tool/function definitions.
func hasToolCalls(body []byte) bool {
	var meta toolCallMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		return false
	}
	return isNonEmptyArray(meta.Tools) || isNonEmptyArray(meta.Functions)
}

// countToolCalls returns the number of tool/function definitions in the request body.
func countToolCalls(body []byte) int {
	var meta toolCallMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		return 0
	}
	if n := countArrayElements(meta.Tools); n > 0 {
		return n
	}
	return countArrayElements(meta.Functions)
}

// countArrayElements returns the number of elements in a JSON array, or 0 if not an array.
func countArrayElements(raw json.RawMessage) int {
	if !isNonEmptyArray(raw) {
		return 0
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return 0
	}
	return len(arr)
}

// extractToolChoice returns the tool_choice value from a request body.
// Returns "" if not present, or the string/object representation.
func extractToolChoice(body []byte) string {
	var meta struct {
		ToolChoice json.RawMessage `json:"tool_choice"`
	}
	if err := json.Unmarshal(body, &meta); err != nil || len(meta.ToolChoice) == 0 {
		return ""
	}
	raw := string(meta.ToolChoice)
	if raw == "null" {
		return ""
	}
	// String values: "auto", "none", "required", "any"
	var s string
	if json.Unmarshal(meta.ToolChoice, &s) == nil {
		return s
	}
	// Object value (e.g. {"type":"function","function":{"name":"..."}})
	return raw
}

// isNonEmptyArray returns true if raw is a JSON array with at least one element.
func isNonEmptyArray(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	// Skip null and empty array
	trimmed := string(raw)
	return trimmed != "null" && trimmed != "[]" && raw[0] == '['
}

// toolConformance tracks streaming tool-call conformance constraints.
// Mirrors v1: getStreamingToolConformance() + getToolConformanceError().
type toolConformance struct {
	Required           bool     // tool_choice="required" or "any" — at least one call expected
	ForcedFunctionName string   // tool_choice={"type":"function","function":{"name":"X"}} — exact name expected
	ToolNames          []string // tool function names observed during streaming
}

// parseToolConformance extracts conformance constraints from request body.
// Returns nil if no tools in request or no constraints to enforce.
func parseToolConformance(body []byte) *toolConformance {
	if !hasToolCalls(body) {
		return nil
	}
	choice := extractToolChoice(body)
	if choice == "" || choice == "auto" || choice == "none" {
		return nil
	}
	tc := &toolConformance{}
	if choice == "required" || choice == "any" {
		tc.Required = true
		return tc
	}
	// Object form: {"type":"function","function":{"name":"X"}}
	var obj struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if json.Unmarshal([]byte(choice), &obj) == nil && obj.Function.Name != "" {
		tc.Required = true
		tc.ForcedFunctionName = obj.Function.Name
	}
	return tc
}

// recordToolCall records a tool function name observed during streaming.
func (tc *toolConformance) recordToolCall(name string) {
	if tc == nil || name == "" {
		return
	}
	tc.ToolNames = append(tc.ToolNames, name)
}

// validate checks conformance after streaming completes.
// Returns "" if valid, or an error message describing the violation.
func (tc *toolConformance) validate() string {
	if tc == nil {
		return ""
	}
	if tc.Required && len(tc.ToolNames) == 0 {
		return "tool_choice requires tool calls but model produced none"
	}
	if tc.ForcedFunctionName != "" {
		for _, name := range tc.ToolNames {
			if name != tc.ForcedFunctionName {
				return fmt.Sprintf("tool_choice requires function %q but model called %q", tc.ForcedFunctionName, name)
			}
		}
	}
	return ""
}

// toolConformanceErrorChunk creates an SSE error chunk for conformance violations.
func toolConformanceErrorChunk(msg string) []byte {
	errObj := map[string]interface{}{
		"error": map[string]interface{}{
			"message": msg,
			"type":    "tool_conformance_error",
		},
	}
	data, _ := json.Marshal(errObj)
	return data
}
