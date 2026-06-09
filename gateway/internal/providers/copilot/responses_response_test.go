package copilot

import (
	"encoding/json"
	"fmt"
	"testing"
)

// SECTION: Response conversion — basic message output

// TestConvertResponsesResponseToChat verifies a Responses API output is
// translated back to Chat Completions format.
func TestConvertResponsesResponseToChat(t *testing.T) {
	// Minimal OpenAI Responses API response shape
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_abc123",
		"object": "response",
		"model": %q,
		"output": [
			{
				"type": "message",
				"role": "assistant",
				"content": [{"type": "output_text", "text": "Hello there!"}]
			}
		],
		"usage": {"input_tokens": 10, "output_tokens": 5}
	}`, testModelGPT55))

	chatResp, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err != nil {
		t.Fatalf("convertResponsesResponseToChat error: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(chatResp, &resp); err != nil {
		t.Fatalf("unmarshal chat response: %v", err)
	}

	if resp["object"] != "chat.completion" {
		t.Errorf("object = %v, want chat.completion", resp["object"])
	}
	choices, ok := resp["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatal("choices missing or empty")
	}
	choice := choices[0].(map[string]interface{})
	msg, ok := choice["message"].(map[string]interface{})
	if !ok {
		t.Fatal("message missing in choice")
	}
	if msg["role"] != "assistant" {
		t.Errorf("role = %v, want assistant", msg["role"])
	}
	if msg["content"] != "Hello there!" {
		t.Errorf("content = %v, want 'Hello there!'", msg["content"])
	}
}

// SECTION: Response conversion — function_call output

// TestConvertResponsesResponseToChat_FunctionCall verifies that a Responses API
// output item of type "function_call" is translated to Chat Completions
// message.tool_calls[] with correct id/type/function fields and
// finish_reason="tool_calls".
func TestConvertResponsesResponseToChat_FunctionCall(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_fc1",
		"object": "response",
		"model": %q,
		"output": [
			{
				"type": "function_call",
				"id": "call_abc",
				"call_id": "call_abc",
				"name": "get_weather",
				"arguments": "{\"location\":\"Paris\"}"
			}
		],
		"usage": {"input_tokens": 8, "output_tokens": 12}
	}`, testModelGPT55))

	chatResp, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err != nil {
		t.Fatalf("convertResponsesResponseToChat error: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(chatResp, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	choices, _ := resp["choices"].([]interface{})
	if len(choices) == 0 {
		t.Fatal("choices empty")
	}
	choice := choices[0].(map[string]interface{})

	if choice["finish_reason"] != "tool_calls" {
		t.Errorf("finish_reason = %v, want tool_calls", choice["finish_reason"])
	}

	msg, _ := choice["message"].(map[string]interface{})
	toolCalls, _ := msg["tool_calls"].([]interface{})
	if len(toolCalls) == 0 {
		t.Fatal("tool_calls missing or empty")
	}

	tc := toolCalls[0].(map[string]interface{})
	if tc["id"] != "call_abc" {
		t.Errorf("tool_call id = %v, want call_abc", tc["id"])
	}
	if tc["type"] != "function" {
		t.Errorf("tool_call type = %v, want function", tc["type"])
	}
	fn, _ := tc["function"].(map[string]interface{})
	if fn["name"] != "get_weather" {
		t.Errorf("function.name = %v, want get_weather", fn["name"])
	}
	if fn["arguments"] != `{"location":"Paris"}` {
		t.Errorf("function.arguments = %v, want {\"location\":\"Paris\"}", fn["arguments"])
	}
}

// SECTION: Response conversion — reasoning items (skippable)

// TestConvertResponsesResponseToChat_ReasoningThenMessage verifies that a
// Responses API output with [reasoning, message] converts successfully and
// returns the message content (reasoning is skipped, not an error).
func TestConvertResponsesResponseToChat_ReasoningThenMessage(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_rm1",
		"object": "response",
		"model": %q,
		"output": [
			{"type": "reasoning", "summary": [{"type": "summary_text", "text": "thinking..."}]},
			{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "The answer is 42."}]}
		],
		"usage": {"input_tokens": 10, "output_tokens": 8}
	}`, testModelGPT55))

	chatResp, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err != nil {
		t.Fatalf("convertResponsesResponseToChat must not error on [reasoning, message]: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(chatResp, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	choices, _ := resp["choices"].([]interface{})
	if len(choices) == 0 {
		t.Fatal("choices empty")
	}
	msg, _ := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	if msg["content"] != "The answer is 42." {
		t.Errorf("content = %v, want 'The answer is 42.'", msg["content"])
	}
}

// TestConvertResponsesResponseToChat_ReasoningThenFunctionCall verifies that a
// Responses API output with [reasoning, function_call] converts successfully and
// returns tool_calls (reasoning is skipped, not an error).
func TestConvertResponsesResponseToChat_ReasoningThenFunctionCall(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_rfc1",
		"object": "response",
		"model": %q,
		"output": [
			{"type": "reasoning", "summary": [{"type": "summary_text", "text": "I should call get_weather."}]},
			{"type": "function_call", "call_id": "call_xyz", "name": "get_weather", "arguments": "{\"city\":\"Tokyo\"}"}
		],
		"usage": {"input_tokens": 12, "output_tokens": 15}
	}`, testModelGPT55))

	chatResp, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err != nil {
		t.Fatalf("convertResponsesResponseToChat must not error on [reasoning, function_call]: %v", err)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(chatResp, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	choices, _ := resp["choices"].([]interface{})
	if len(choices) == 0 {
		t.Fatal("choices empty")
	}
	choice := choices[0].(map[string]interface{})
	if choice["finish_reason"] != "tool_calls" {
		t.Errorf("finish_reason = %v, want tool_calls", choice["finish_reason"])
	}
	msg, _ := choice["message"].(map[string]interface{})
	toolCalls, _ := msg["tool_calls"].([]interface{})
	if len(toolCalls) == 0 {
		t.Fatal("tool_calls missing or empty")
	}
	tc := toolCalls[0].(map[string]interface{})
	if tc["id"] != "call_xyz" {
		t.Errorf("tool_call id = %v, want call_xyz", tc["id"])
	}
	fn, _ := tc["function"].(map[string]interface{})
	if fn["name"] != "get_weather" {
		t.Errorf("function.name = %v, want get_weather", fn["name"])
	}
}

// SECTION: Response conversion — unknown output item types (fail loud)

// TestConvertResponsesResponseToChat_UnknownItemFails verifies that a truly
// unknown Responses output item type returns a typed error instead of silently
// producing empty content. Note: "reasoning" is a known skippable type and
// must NOT trigger this error — use a genuinely unknown type here.
func TestConvertResponsesResponseToChat_UnknownItemFails(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_unk1",
		"object": "response",
		"model": %q,
		"output": [
			{"type": "totally_unknown_future_type", "data": "something"}
		],
		"usage": {"input_tokens": 5, "output_tokens": 3}
	}`, testModelGPT55))

	_, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err == nil {
		t.Fatal("convertResponsesResponseToChat must return an error for unknown output item type")
	}
}

// TestConvertResponsesResponseToChat_TrulyUnknownTypeFails verifies that a
// genuinely unknown output item type (not "reasoning") still errors loud.
func TestConvertResponsesResponseToChat_TrulyUnknownTypeFails(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_unk2",
		"object": "response",
		"model": %q,
		"output": [
			{"type": "image_output", "url": "https://example.com/img.png"}
		],
		"usage": {"input_tokens": 5, "output_tokens": 3}
	}`, testModelGPT55))

	_, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err == nil {
		t.Fatal("convertResponsesResponseToChat must return an error for unknown output item type 'image_output'")
	}
}

// SECTION: Response conversion — non-object output[] entries (fail loud)

// TestConvertResponsesResponseToChat_NonObjectOutputEntry verifies that a
// non-object entry in output[] causes an error (not silent skip).
func TestConvertResponsesResponseToChat_NonObjectOutputEntry(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_bad1",
		"object": "response",
		"model": %q,
		"output": ["not-an-object"],
		"usage": {"input_tokens": 1, "output_tokens": 1}
	}`, testModelGPT55))
	_, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err == nil {
		t.Fatal("must return error when output[] contains a non-object entry")
	}
}

// TestConvertResponsesResponseToChat_NullOutputEntry verifies that a null
// entry in output[] causes an error (not silent skip).
func TestConvertResponsesResponseToChat_NullOutputEntry(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_bad2",
		"object": "response",
		"model": %q,
		"output": [null],
		"usage": {"input_tokens": 1, "output_tokens": 1}
	}`, testModelGPT55))
	_, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err == nil {
		t.Fatal("must return error when output[] contains a null entry")
	}
}

// TestConvertResponsesResponseToChat_NumberOutputEntry verifies that a numeric
// entry in output[] causes an error.
func TestConvertResponsesResponseToChat_NumberOutputEntry(t *testing.T) {
	responsesResp := []byte(fmt.Sprintf(`{
		"id": "resp_bad3",
		"object": "response",
		"model": %q,
		"output": [42],
		"usage": {"input_tokens": 1, "output_tokens": 1}
	}`, testModelGPT55))
	_, err := convertResponsesResponseToChat(responsesResp, testModelGPT55)
	if err == nil {
		t.Fatal("must return error when output[] contains a numeric entry")
	}
}
