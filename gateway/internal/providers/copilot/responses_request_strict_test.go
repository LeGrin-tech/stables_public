package copilot

import (
	"fmt"
	"testing"
)

// SECTION: Malformed tool_calls in request — strict validation

// TestConvertToResponsesRequest_MalformedToolCall_NotObject verifies that a
// non-object tool_calls entry causes an error (not silent skip).
func TestConvertToResponsesRequest_MalformedToolCall_NotObject(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": ["not-an-object"]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry is not an object")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_MissingID verifies that a
// tool_calls entry with missing/empty id returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_MissingID(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"type": "function", "function": {"name": "fn", "arguments": "{}"}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has missing id/call_id")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_EmptyID verifies that a
// tool_calls entry with an empty string id returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_EmptyID(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "", "type": "function", "function": {"name": "fn", "arguments": "{}"}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has empty id")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_MissingFunction verifies that
// a tool_calls entry without a function object returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_MissingFunction(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "call_1", "type": "function"}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has missing function object")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_MissingFunctionName verifies
// that a tool_calls entry with missing/empty function.name returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_MissingFunctionName(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "", "arguments": "{}"}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has empty function.name")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_MissingArguments verifies
// that a tool_calls entry with missing function.arguments returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_MissingArguments(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "fn"}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has missing function.arguments")
	}
}

// TestConvertToResponsesRequest_MalformedToolCall_NonStringArguments verifies
// that a tool_calls entry with non-string function.arguments returns an error.
func TestConvertToResponsesRequest_MalformedToolCall_NonStringArguments(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "fn", "arguments": 42}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err == nil {
		t.Fatal("must return error when tool_calls entry has non-string function.arguments")
	}
}

// TestConvertToResponsesRequest_ValidToolCall_EmptyArguments verifies that an
// empty string for function.arguments is accepted (valid JSON empty args).
func TestConvertToResponsesRequest_ValidToolCall_EmptyArguments(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "assistant", "tool_calls": [
				{"id": "call_1", "type": "function", "function": {"name": "fn", "arguments": ""}}
			]}
		]
	}`, testModelGPT55))
	_, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("must NOT return error for empty string function.arguments: %v", err)
	}
}
