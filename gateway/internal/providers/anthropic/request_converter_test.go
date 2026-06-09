package anthropic

import (
	"encoding/json"
	"testing"
)

// SECTION: ConvertToAnthropicRequest tests

func TestConvertToAnthropicRequest_ParsesValidRequest(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"hi"}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if req["model"] != "claude-sonnet-4-20250514" {
		t.Errorf("model = %v, want claude-sonnet-4-20250514", req["model"])
	}
}

func TestConvertToAnthropicRequest_PassesThroughWhenNoConversion(t *testing.T) {
	// Request already in Anthropic format - nothing to convert
	body := []byte(`{"model":"claude-sonnet-4-20250514","max_tokens":100}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(got) != string(body) {
		t.Errorf("expected pass-through, got %s", string(got))
	}
}

func TestConvertToAnthropicRequest_ExtractsSystemMessage(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"system","content":"You are helpful"},{"role":"user","content":"hi"}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if req["system"] != "You are helpful" {
		t.Errorf("system = %v, want 'You are helpful'", req["system"])
	}
	msgs := req["messages"].([]interface{})
	if len(msgs) != 1 {
		t.Errorf("messages len = %d, want 1", len(msgs))
	}
}

func TestConvertToAnthropicRequest_ConvertsTools(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","tools":[{"type":"function","function":{"name":"get_weather","description":"Get weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	tools := req["tools"].([]interface{})
	if len(tools) != 1 {
		t.Fatalf("tools len = %d, want 1", len(tools))
	}
	tool := tools[0].(map[string]interface{})
	if tool["name"] != "get_weather" {
		t.Errorf("tool name = %v, want get_weather", tool["name"])
	}
	if tool["description"] != "Get weather" {
		t.Errorf("tool description = %v, want 'Get weather'", tool["description"])
	}
	if _, ok := tool["input_schema"]; !ok {
		t.Error("missing input_schema")
	}
}

func TestConvertToAnthropicRequest_ConvertsToolChoiceAuto(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","tool_choice":"auto"}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	tc := req["tool_choice"].(map[string]interface{})
	if tc["type"] != "auto" {
		t.Errorf("tool_choice.type = %v, want 'auto'", tc["type"])
	}
}

func TestConvertToAnthropicRequest_ConvertsToolChoiceRequired(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","tool_choice":"required"}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	tc := req["tool_choice"].(map[string]interface{})
	if tc["type"] != "any" {
		t.Errorf("tool_choice.type = %v, want 'any'", tc["type"])
	}
}

func TestConvertToAnthropicRequest_ConvertsToolChoiceFunctionObject(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","tool_choice":{"type":"function","function":{"name":"my_tool"}}}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	tc := req["tool_choice"].(map[string]interface{})
	if tc["type"] != "tool" {
		t.Errorf("tool_choice.type = %v, want 'tool'", tc["type"])
	}
	if tc["name"] != "my_tool" {
		t.Errorf("tool_choice.name = %v, want 'my_tool'", tc["name"])
	}
}

func TestConvertToAnthropicRequest_InvalidJSON_ReturnsError(t *testing.T) {
	body := []byte(`{invalid json}`)
	_, err := ConvertToAnthropicRequest(body)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

// SECTION: convertTools tests

func TestConvertTools_EmptyArray(t *testing.T) {
	tools := []interface{}{}
	got, didConvert := convertTools(tools)
	if didConvert {
		t.Error("expected no conversion for empty tools")
	}
	if len(got) != 0 {
		t.Errorf("got %d tools, want 0", len(got))
	}
}

func TestConvertTools_NonFunctionTool_PassThrough(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{"name": "already_anthropic", "description": "desc"},
	}
	got, didConvert := convertTools(tools)
	if didConvert {
		t.Error("expected no conversion for non-function tool")
	}
	if len(got) != 1 {
		t.Errorf("got %d tools, want 1", len(got))
	}
}

func TestConvertTools_FunctionToolWithMissingFunction(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{"type": "function"}, // has type but no function key
	}
	got, didConvert := convertTools(tools)
	if didConvert {
		t.Error("expected no conversion when function key missing")
	}
	if len(got) != 1 {
		t.Errorf("got %d tools, want 1", len(got))
	}
}

func TestConvertTools_FunctionToolWithNonMapFunction(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{"type": "function", "function": "not a map"},
	}
	got, didConvert := convertTools(tools)
	if didConvert {
		t.Error("expected no conversion when function is not a map")
	}
	if len(got) != 1 {
		t.Errorf("got %d tools, want 1", len(got))
	}
}

func TestConvertTools_FunctionToolMissingParameters(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name": "my_tool",
			},
		},
	}
	got, didConvert := convertTools(tools)
	if !didConvert {
		t.Error("expected conversion when parameters missing")
	}
	tool := got[0].(map[string]interface{})
	schema, ok := tool["input_schema"].(map[string]interface{})
	if !ok {
		t.Fatal("missing input_schema")
	}
	if schema["type"] != "object" {
		t.Errorf("default input_schema type = %v, want 'object'", schema["type"])
	}
}

// SECTION: convertToolChoice tests

func TestConvertToolChoice_StringAuto(t *testing.T) {
	got, didConvert := convertToolChoice("auto")
	if !didConvert {
		t.Error("expected conversion for 'auto'")
	}
	m := got.(map[string]interface{})
	if m["type"] != "auto" {
		t.Errorf("type = %v, want 'auto'", m["type"])
	}
}

func TestConvertToolChoice_StringNone(t *testing.T) {
	got, didConvert := convertToolChoice("none")
	if !didConvert {
		t.Error("expected conversion for 'none'")
	}
	m := got.(map[string]interface{})
	if m["type"] != "none" {
		t.Errorf("type = %v, want 'none'", m["type"])
	}
}

func TestConvertToolChoice_StringRequired(t *testing.T) {
	got, didConvert := convertToolChoice("required")
	if !didConvert {
		t.Error("expected conversion for 'required'")
	}
	m := got.(map[string]interface{})
	if m["type"] != "any" {
		t.Errorf("type = %v, want 'any'", m["type"])
	}
}

func TestConvertToolChoice_OtherString(t *testing.T) {
	got, didConvert := convertToolChoice("some_other_value")
	if didConvert {
		t.Error("expected no conversion for unknown string")
	}
	if got != "some_other_value" {
		t.Errorf("got %v, want original", got)
	}
}

func TestConvertToolChoice_MapFunctionWithoutName(t *testing.T) {
	tc := map[string]interface{}{
		"type":     "function",
		"function": map[string]interface{}{}, // missing name
	}
	_, didConvert := convertToolChoice(tc)
	if didConvert {
		t.Error("expected no conversion when function.name missing")
	}
}

func TestConvertToolChoice_MapNonFunctionType(t *testing.T) {
	tc := map[string]interface{}{
		"type": "some_other_type",
	}
	_, didConvert := convertToolChoice(tc)
	if didConvert {
		t.Error("expected no conversion for non-function type")
	}
}

// SECTION: convertMessages tests

func TestConvertMessages_EmptyArray(t *testing.T) {
	_, got, didConvert := convertMessages([]interface{}{})
	if didConvert {
		t.Error("expected no conversion for empty messages")
	}
	if len(got) != 0 {
		t.Errorf("got %d messages, want 0", len(got))
	}
}

func TestConvertMessages_NonMapMessage_PassThrough(t *testing.T) {
	msgs := []interface{}{"not a map"}
	_, got, didConvert := convertMessages(msgs)
	if didConvert {
		t.Error("expected no conversion for non-map message")
	}
	if len(got) != 1 {
		t.Errorf("got %d messages, want 1", len(got))
	}
}

func TestConvertMessages_SystemMessage_ExtractsContent(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{"role": "system", "content": "You are helpful"},
	}
	system, got, didConvert := convertMessages(msgs)
	if !didConvert {
		t.Error("expected conversion for system message")
	}
	if system != "You are helpful" {
		t.Errorf("system = %q, want 'You are helpful'", system)
	}
	if len(got) != 0 {
		t.Errorf("got %d messages, want 0 (system extracted)", len(got))
	}
}

func TestConvertMessages_SystemMessageEmptyContent(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{"role": "system", "content": ""},
	}
	_, got, didConvert := convertMessages(msgs)
	if !didConvert {
		t.Error("expected conversion for system message even with empty content")
	}
	if len(got) != 0 {
		t.Errorf("got %d messages, want 0", len(got))
	}
}

func TestConvertMessages_AssistantWithoutToolCalls_PassThrough(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{"role": "assistant", "content": "hello"},
	}
	_, got, didConvert := convertMessages(msgs)
	if didConvert {
		t.Error("expected no conversion for assistant message without tool_calls")
	}
	if len(got) != 1 {
		t.Errorf("got %d messages, want 1", len(got))
	}
}

func TestConvertMessages_AssistantWithToolCalls_Converts(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{
			"role":    "assistant",
			"content": "Let me check",
			"tool_calls": []interface{}{
				map[string]interface{}{
					"id": "call_1",
					"function": map[string]interface{}{
						"name":      "get_weather",
						"arguments": `{"city":"NYC"}`,
					},
				},
			},
		},
	}
	_, got, didConvert := convertMessages(msgs)
	if !didConvert {
		t.Error("expected conversion for assistant message with tool_calls")
	}
	if len(got) != 1 {
		t.Errorf("got %d messages, want 1", len(got))
	}
	msg := got[0].(map[string]interface{})
	content := msg["content"].([]interface{})
	if len(content) != 2 {
		t.Errorf("content blocks = %d, want 2 (text + tool_use)", len(content))
	}
}

func TestConvertMessages_ToolRole_ConvertsToUser(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{
			"role":         "tool",
			"tool_call_id": "call_1",
			"content":      "42 degrees",
		},
	}
	_, got, didConvert := convertMessages(msgs)
	if !didConvert {
		t.Error("expected conversion for tool message")
	}
	if len(got) != 1 {
		t.Errorf("got %d messages, want 1", len(got))
	}
	msg := got[0].(map[string]interface{})
	if msg["role"] != "user" {
		t.Errorf("role = %v, want 'user'", msg["role"])
	}
}

func TestConvertMessages_OtherRole_PassThrough(t *testing.T) {
	msgs := []interface{}{
		map[string]interface{}{"role": "developer", "content": "note"},
	}
	_, got, didConvert := convertMessages(msgs)
	if didConvert {
		t.Error("expected no conversion for developer role")
	}
	if len(got) != 1 {
		t.Errorf("got %d messages, want 1", len(got))
	}
}

// SECTION: buildAssistantContentBlocks tests

func TestBuildAssistantContentBlocks_TextOnly(t *testing.T) {
	msg := map[string]interface{}{"content": "Hello world"}
	blocks := buildAssistantContentBlocks(msg, nil)
	if len(blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(blocks))
	}
	if blocks[0].(map[string]interface{})["text"] != "Hello world" {
		t.Error("text content mismatch")
	}
}

func TestBuildAssistantContentBlocks_ToolCallsOnly(t *testing.T) {
	msg := map[string]interface{}{"content": ""}
	toolCalls := []interface{}{
		map[string]interface{}{
			"id": "call_1",
			"function": map[string]interface{}{
				"name":      "get_weather",
				"arguments": `{"city":"LA"}`,
			},
		},
	}
	blocks := buildAssistantContentBlocks(msg, toolCalls)
	if len(blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(blocks))
	}
	block := blocks[0].(map[string]interface{})
	if block["type"] != "tool_use" {
		t.Errorf("block type = %v, want 'tool_use'", block["type"])
	}
}

func TestBuildAssistantContentBlocks_BothTextAndToolCalls(t *testing.T) {
	msg := map[string]interface{}{"content": "Checking weather"}
	toolCalls := []interface{}{
		map[string]interface{}{
			"id": "call_1",
			"function": map[string]interface{}{
				"name":      "get_weather",
				"arguments": `{"city":"NYC"}`,
			},
		},
	}
	blocks := buildAssistantContentBlocks(msg, toolCalls)
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2", len(blocks))
	}
	if blocks[0].(map[string]interface{})["type"] != "text" {
		t.Error("first block should be text")
	}
	if blocks[1].(map[string]interface{})["type"] != "tool_use" {
		t.Error("second block should be tool_use")
	}
}

func TestBuildAssistantContentBlocks_Empty(t *testing.T) {
	msg := map[string]interface{}{"content": ""}
	blocks := buildAssistantContentBlocks(msg, []interface{}{})
	if len(blocks) != 0 {
		t.Errorf("got %d blocks, want 0", len(blocks))
	}
}

// SECTION: buildToolUseContentBlock tests

func TestBuildToolUseContentBlock_Valid(t *testing.T) {
	tc := map[string]interface{}{
		"id": "call_1",
		"function": map[string]interface{}{
			"name":      "get_weather",
			"arguments": `{"city":"NYC"}`,
		},
	}
	block := buildToolUseContentBlock(tc)
	if block == nil {
		t.Fatal("expected non-nil block")
	}
	b := block.(map[string]interface{})
	if b["type"] != "tool_use" {
		t.Errorf("type = %v, want 'tool_use'", b["type"])
	}
	if b["id"] != "call_1" {
		t.Errorf("id = %v, want 'call_1'", b["id"])
	}
	if b["name"] != "get_weather" {
		t.Errorf("name = %v, want 'get_weather'", b["name"])
	}
	input := b["input"].(map[string]interface{})
	if input["city"] != "NYC" {
		t.Errorf("input.city = %v, want 'NYC'", input["city"])
	}
}

func TestBuildToolUseContentBlock_NonMap(t *testing.T) {
	block := buildToolUseContentBlock("not a map")
	if block != nil {
		t.Error("expected nil for non-map input")
	}
}

func TestBuildToolUseContentBlock_MissingFunction(t *testing.T) {
	tc := map[string]interface{}{
		"id": "call_1",
	}
	block := buildToolUseContentBlock(tc)
	if block == nil {
		t.Fatal("expected non-nil block even with missing function")
	}
}

func TestBuildToolUseContentBlock_InvalidJSONArguments(t *testing.T) {
	tc := map[string]interface{}{
		"id": "call_1",
		"function": map[string]interface{}{
			"name":      "bad_json",
			"arguments": `{invalid}`,
		},
	}
	block := buildToolUseContentBlock(tc)
	if block == nil {
		t.Fatal("expected non-nil block for invalid JSON")
	}
	b := block.(map[string]interface{})
	input := b["input"].(map[string]interface{})
	if len(input) != 0 {
		t.Error("input should be empty map for invalid JSON")
	}
}

// SECTION: convertToolMessage tests

func TestConvertToolChoice_MapFunctionTypeButFunctionNotMap(t *testing.T) {
	tc := map[string]interface{}{
		"type":     "function",
		"function": "not a map",
	}
	_, didConvert := convertToolChoice(tc)
	if didConvert {
		t.Error("expected no conversion when function is not a map")
	}
}

// SECTION: convertTools - mixed array edge cases

func TestConvertTools_MixedFunctionAndNonFunction(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{"type": "function", "function": map[string]interface{}{
			"name":        "convert_me",
			"description": "desc",
			"parameters":  map[string]interface{}{"type": "object"},
		}},
		map[string]interface{}{"name": "already_anthropic", "description": "desc"},
	}
	got, didConvert := convertTools(tools)
	if !didConvert {
		t.Error("expected conversion when mixed tools include function type")
	}
	if len(got) != 2 {
		t.Errorf("got %d tools, want 2", len(got))
	}
	// First should be converted
	first := got[0].(map[string]interface{})
	if first["name"] != "convert_me" {
		t.Error("first tool should be converted")
	}
	if _, ok := first["input_schema"]; !ok {
		t.Error("first tool should have input_schema")
	}
	// Second should be passed through unchanged
	second := got[1].(map[string]interface{})
	if second["name"] != "already_anthropic" {
		t.Error("second tool should be passed through")
	}
}

// SECTION: buildAssistantContentBlocks - multiple tool_calls

func TestBuildAssistantContentBlocks_MultipleToolCalls(t *testing.T) {
	msg := map[string]interface{}{"content": "Let me check a few things"}
	toolCalls := []interface{}{
		map[string]interface{}{
			"id": "call_1",
			"function": map[string]interface{}{
				"name":      "get_weather",
				"arguments": `{"city":"NYC"}`,
			},
		},
		map[string]interface{}{
			"id": "call_2",
			"function": map[string]interface{}{
				"name":      "get_time",
				"arguments": `{"tz":"EST"}`,
			},
		},
	}
	blocks := buildAssistantContentBlocks(msg, toolCalls)
	if len(blocks) != 3 {
		t.Fatalf("got %d blocks, want 3 (text + 2 tool_use)", len(blocks))
	}
	if blocks[0].(map[string]interface{})["type"] != "text" {
		t.Error("first block should be text")
	}
	if blocks[1].(map[string]interface{})["type"] != "tool_use" {
		t.Error("second block should be tool_use")
	}
	if blocks[2].(map[string]interface{})["type"] != "tool_use" {
		t.Error("third block should be tool_use")
	}
	// Verify order
	if blocks[1].(map[string]interface{})["id"] != "call_1" {
		t.Error("first tool_use should be call_1")
	}
	if blocks[2].(map[string]interface{})["id"] != "call_2" {
		t.Error("second tool_use should be call_2")
	}
}

// SECTION: buildToolUseContentBlock - missing function/name edge cases

func TestBuildToolUseContentBlock_MissingFunctionKey(t *testing.T) {
	tc := map[string]interface{}{
		"id": "call_1",
		// no "function" key
	}
	block := buildToolUseContentBlock(tc)
	if block == nil {
		t.Fatal("expected non-nil block even with missing function")
	}
	b := block.(map[string]interface{})
	if b["type"] != "tool_use" {
		t.Errorf("type = %v, want 'tool_use'", b["type"])
	}
	if b["name"] != "" {
		t.Errorf("name = %v, want empty string", b["name"])
	}
}

func TestBuildToolUseContentBlock_MissingFunctionName(t *testing.T) {
	tc := map[string]interface{}{
		"id": "call_1",
		"function": map[string]interface{}{
			// no "name" key
			"arguments": `{"city":"NYC"}`,
		},
	}
	block := buildToolUseContentBlock(tc)
	if block == nil {
		t.Fatal("expected non-nil block even with missing function.name")
	}
	b := block.(map[string]interface{})
	if b["name"] != "" {
		t.Errorf("name = %v, want empty string", b["name"])
	}
}

// SECTION: convertToolMessage - missing fields edge cases

func TestConvertToolMessage_MissingToolCallID(t *testing.T) {
	msg := map[string]interface{}{
		// no tool_call_id
		"content": "42 degrees",
	}
	result := convertToolMessage(msg)
	content := result["content"].([]interface{})
	block := content[0].(map[string]interface{})
	if block[toolUseIDField] != "" {
		t.Errorf("tool_use_id = %v, want empty string", block[toolUseIDField])
	}
}

func TestConvertToolMessage_MissingContent(t *testing.T) {
	msg := map[string]interface{}{
		"tool_call_id": "call_1",
		// no content
	}
	result := convertToolMessage(msg)
	content := result["content"].([]interface{})
	block := content[0].(map[string]interface{})
	if block["content"] != "" {
		t.Errorf("content = %v, want empty string", block["content"])
	}
}

// SECTION: ConvertToAnthropicRequest - additional edge cases

func TestConvertToAnthropicRequest_MultipleSystemMessagesJoined(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"system","content":"You are helpful"},{"role":"system","content":"Be concise"},{"role":"user","content":"hi"}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if req["system"] != "You are helpful\nBe concise" {
		t.Errorf("system = %v, want 'You are helpful\\nBe concise'", req["system"])
	}
}

func TestConvertToAnthropicRequest_EmptyToolsArray_NoConversion(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","tools":[],"messages":[{"role":"user","content":"hi"}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should pass through unchanged since empty tools array doesn't convert
	if string(got) != string(body) {
		t.Errorf("expected pass-through for empty tools array, got %s", string(got))
	}
}

func TestConvertToAnthropicRequest_EmptyMessagesArray_NoConversion(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Empty messages - nothing to convert
	if string(got) != string(body) {
		t.Errorf("expected pass-through for empty messages, got %s", string(got))
	}
}

func TestConvertToolMessage_Valid(t *testing.T) {
	msg := map[string]interface{}{
		"tool_call_id": "call_1",
		"content":      "42 degrees",
	}
	result := convertToolMessage(msg)
	if result["role"] != "user" {
		t.Errorf("role = %v, want 'user'", result["role"])
	}
	content := result["content"].([]interface{})
	if len(content) != 1 {
		t.Fatalf("got %d content blocks, want 1", len(content))
	}
	block := content[0].(map[string]interface{})
	if block["type"] != "tool_result" {
		t.Errorf("block type = %v, want 'tool_result'", block["type"])
	}
	if block["tool_use_id"] != "call_1" {
		t.Errorf("tool_use_id = %v, want 'call_1'", block["tool_use_id"])
	}
	if block["content"] != "42 degrees" {
		t.Errorf("content = %v, want '42 degrees'", block["content"])
	}
}

// SECTION: Additional coverage for uncovered branches

func TestConvertToAnthropicRequest_InvalidJSONLargeBody_TruncatesPreview(t *testing.T) {
	// Body > 500 chars to exercise the preview truncation branch (lines 19-21)
	largeInvalid := make([]byte, 600)
	for i := range largeInvalid {
		largeInvalid[i] = 'x'
	}
	largeInvalid[0] = '{'
	largeInvalid[599] = '}'
	_, err := ConvertToAnthropicRequest(largeInvalid)
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestConvertTools_FunctionToolWithMissingDescriptionAndParameters(t *testing.T) {
	// Cover the else branch at line 87 where description is missing
	// AND parameters is missing - should use default input_schema
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name": "my_tool",
				// no description, no parameters
			},
		},
	}
	got, didConvert := convertTools(tools)
	if !didConvert {
		t.Error("expected conversion")
	}
	tool := got[0].(map[string]interface{})
	// Should have name
	if tool["name"] != "my_tool" {
		t.Errorf("name = %v, want 'my_tool'", tool["name"])
	}
	// Should NOT have description (not present)
	if _, ok := tool["description"]; ok {
		t.Error("description should not be present when missing")
	}
	// Should have default input_schema
	schema, ok := tool["input_schema"].(map[string]interface{})
	if !ok {
		t.Fatal("missing input_schema")
	}
	if schema["type"] != "object" {
		t.Errorf("default input_schema type = %v, want 'object'", schema["type"])
	}
}

func TestConvertTools_NonMapToolElement_PassThrough(t *testing.T) {
	// Cover line 71-73: when a tool element is not a map, pass it through unchanged
	tools := []interface{}{
		"not a map tool", // string instead of map
		nil,              // nil element
	}
	got, didConvert := convertTools(tools)
	if didConvert {
		t.Error("expected no conversion for non-map elements")
	}
	if len(got) != 2 {
		t.Errorf("got %d tools, want 2", len(got))
	}
}

// SECTION: Vision / image_url content block tests

func TestConvertMessages_ImageURLToAnthropicImageBlock(t *testing.T) {
	// OpenAI image_url content part → Anthropic image block with url source
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":[{"type":"text","text":"What is this?"},{"type":"image_url","image_url":{"url":"https://example.com/cat.jpg"}}]}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	msgs := req["messages"].([]interface{})
	if len(msgs) != 1 {
		t.Fatalf("messages len = %d, want 1", len(msgs))
	}
	content := msgs[0].(map[string]interface{})["content"].([]interface{})
	if len(content) != 2 {
		t.Fatalf("content blocks len = %d, want 2", len(content))
	}
	// First block: text
	textBlock := content[0].(map[string]interface{})
	if textBlock["type"] != "text" {
		t.Errorf("first block type = %v, want text", textBlock["type"])
	}
	// Second block: image with url source
	imgBlock := content[1].(map[string]interface{})
	if imgBlock["type"] != "image" {
		t.Errorf("second block type = %v, want image", imgBlock["type"])
	}
	src := imgBlock["source"].(map[string]interface{})
	if src["type"] != "url" {
		t.Errorf("source type = %v, want url", src["type"])
	}
	if src["url"] != "https://example.com/cat.jpg" {
		t.Errorf("source url = %v, want https://example.com/cat.jpg", src["url"])
	}
}

func TestConvertMessages_Base64ImageURLToAnthropicImageBlock(t *testing.T) {
	// OpenAI base64 data URL → Anthropic image block with base64 source
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBORw0KGgo="}}]}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	msgs := req["messages"].([]interface{})
	content := msgs[0].(map[string]interface{})["content"].([]interface{})
	if len(content) != 1 {
		t.Fatalf("content blocks len = %d, want 1", len(content))
	}
	imgBlock := content[0].(map[string]interface{})
	if imgBlock["type"] != "image" {
		t.Errorf("block type = %v, want image", imgBlock["type"])
	}
	src := imgBlock["source"].(map[string]interface{})
	if src["type"] != "base64" {
		t.Errorf("source type = %v, want base64", src["type"])
	}
	if src["media_type"] != "image/png" {
		t.Errorf("media_type = %v, want image/png", src["media_type"])
	}
	if src["data"] != "iVBORw0KGgo=" {
		t.Errorf("data = %v, want iVBORw0KGgo=", src["data"])
	}
}

func TestConvertMessages_StringContentPassesThrough(t *testing.T) {
	// Plain string content should still work (no regression)
	body := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"hello"}]}`)
	got, err := ConvertToAnthropicRequest(body)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(got, &req); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	msgs := req["messages"].([]interface{})
	msg := msgs[0].(map[string]interface{})
	if msg["content"] != "hello" {
		t.Errorf("content = %v, want hello", msg["content"])
	}
}
