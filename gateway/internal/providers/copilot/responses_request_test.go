package copilot

import (
	"encoding/json"
	"fmt"
	"testing"
)

// SECTION: Request conversion — basic message mapping

// TestConvertToResponsesRequest_BasicMessages verifies chat messages are
// translated to the Responses API input format.
func TestConvertToResponsesRequest_BasicMessages(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "system", "content": "You are helpful."},
			{"role": "user", "content": "Hello"}
		],
		"max_tokens": 100
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}

	if req["model"] != testModelGPT55 {
		t.Errorf("model = %v, want gpt-5.5", req["model"])
	}
	if _, ok := req["input"]; !ok {
		t.Error("output must have 'input' field")
	}
	if _, ok := req["max_output_tokens"]; !ok {
		t.Error("output must have 'max_output_tokens' field (translated from max_tokens)")
	}
	if _, hasMaxTokens := req["max_tokens"]; hasMaxTokens {
		t.Error("output must NOT have 'max_tokens' field")
	}
}

// TestConvertToResponsesRequest_MaxCompletionTokens verifies max_completion_tokens
// is also translated to max_output_tokens.
func TestConvertToResponsesRequest_MaxCompletionTokens(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [{"role": "user", "content": "Hi"}],
		"max_completion_tokens": 200
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}

	maxOut, ok := req["max_output_tokens"].(float64)
	if !ok {
		t.Fatalf("max_output_tokens missing or wrong type: %v", req["max_output_tokens"])
	}
	if maxOut != 200 {
		t.Errorf("max_output_tokens = %v, want 200", maxOut)
	}
}

// TestConvertToResponsesRequest_StripsUnsupportedFields verifies fields that
// Responses API does not accept are removed.
func TestConvertToResponsesRequest_StripsUnsupportedFields(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [{"role": "user", "content": "Hi"}],
		"parallel_tool_calls": true,
		"service_tier": "auto",
		"store": true,
		"metadata": {"key": "val"}
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}

	for _, field := range []string{"parallel_tool_calls", "service_tier", "store", "metadata", "messages"} {
		if _, ok := req[field]; ok {
			t.Errorf("field %q must be stripped from Responses API request", field)
		}
	}
}

// SECTION: Request conversion — tools and tool_choice

// TestConvertToResponsesRequest_ToolsConversion verifies Chat Completions
// tools schema is converted to the Responses API function tool shape.
func TestConvertToResponsesRequest_ToolsConversion(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [{"role": "user", "content": "What is the weather?"}],
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "get_weather",
					"description": "Get current weather",
					"parameters": {
						"type": "object",
						"properties": {"location": {"type": "string"}},
						"required": ["location"]
					}
				}
			}
		],
		"tool_choice": "auto"
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	tools, _ := req["tools"].([]interface{})
	if len(tools) == 0 {
		t.Fatal("tools missing or empty in Responses request")
	}

	tool := tools[0].(map[string]interface{})
	// Responses API function tool shape: {type:"function", name:..., description:..., parameters:...}
	if tool["type"] != "function" {
		t.Errorf("tool type = %v, want function", tool["type"])
	}
	if tool["name"] != "get_weather" {
		t.Errorf("tool name = %v, want get_weather", tool["name"])
	}
	if tool["description"] != "Get current weather" {
		t.Errorf("tool description = %v, want 'Get current weather'", tool["description"])
	}
	if tool["parameters"] == nil {
		t.Error("tool parameters must be present")
	}
	// Must NOT have nested "function" wrapper
	if _, hasFn := tool["function"]; hasFn {
		t.Error("Responses tool must NOT have nested 'function' wrapper; fields must be at top level")
	}
}

// TestConvertToResponsesRequest_ToolRoleMessage verifies that a Chat Completions
// message with role "tool" is converted to a Responses API function_call_output
// item with call_id and output, NOT serialized as a role:tool message.
func TestConvertToResponsesRequest_ToolRoleMessage(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [
			{"role": "user", "content": "What is the weather?"},
			{"role": "assistant", "content": null, "tool_calls": [
				{"id": "call_abc", "type": "function", "function": {"name": "get_weather", "arguments": "{\"location\":\"Paris\"}"}}
			]},
			{"role": "tool", "tool_call_id": "call_abc", "content": "{\"temp\":\"22C\"}"}
		]
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	input, _ := req["input"].([]interface{})
	if len(input) == 0 {
		t.Fatal("input empty")
	}

	// Find the function_call_output item
	var fcOut map[string]interface{}
	for _, item := range input {
		m, _ := item.(map[string]interface{})
		if m["type"] == "function_call_output" {
			fcOut = m
			break
		}
	}
	if fcOut == nil {
		t.Fatal("no function_call_output item found in input; tool message must be converted")
	}
	if fcOut["call_id"] != "call_abc" {
		t.Errorf("call_id = %v, want call_abc", fcOut["call_id"])
	}
	if fcOut["output"] != `{"temp":"22C"}` {
		t.Errorf("output = %v, want {\"temp\":\"22C\"}", fcOut["output"])
	}
	// Must NOT appear as role:tool
	for _, item := range input {
		m, _ := item.(map[string]interface{})
		if m["role"] == "tool" {
			t.Error("input must NOT contain a role:tool message; must be function_call_output")
		}
	}
}

// TestConvertToolsToResponses_PreservesStrict verifies that the Chat tool
// function's "strict" field is preserved in the Responses API tool shape.
func TestConvertToolsToResponses_PreservesStrict(t *testing.T) {
	chatBody := []byte(fmt.Sprintf(`{
		"model": %q,
		"messages": [{"role": "user", "content": "Call the tool."}],
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "strict_tool",
					"description": "A strict tool",
					"parameters": {"type": "object", "properties": {}, "additionalProperties": false},
					"strict": true
				}
			}
		]
	}`, testModelGPT55))

	out, err := convertToResponsesRequest(chatBody)
	if err != nil {
		t.Fatalf("convertToResponsesRequest error: %v", err)
	}

	var req map[string]interface{}
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	tools, _ := req["tools"].([]interface{})
	if len(tools) == 0 {
		t.Fatal("tools missing in Responses request")
	}
	tool := tools[0].(map[string]interface{})
	strict, hasStrict := tool["strict"]
	if !hasStrict {
		t.Fatal("strict field must be preserved in Responses API tool shape")
	}
	if strict != true {
		t.Errorf("strict = %v, want true", strict)
	}
}
