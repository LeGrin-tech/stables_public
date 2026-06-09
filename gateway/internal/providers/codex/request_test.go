package codex

import (
	"encoding/json"
	"testing"
)

// SECTION: normalizeTools tests (0% → 100%)

func TestNormalizeTools_FunctionWithAllFields(t *testing.T) {
	// Test function tool with description, parameters, and strict
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name":        "get_weather",
				"description": "Get current weather",
				"parameters": map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"city": map[string]interface{}{"type": "string"},
					},
				},
				"strict": true,
			},
		},
	}
	result := normalizeTools(tools)
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	normalized := result[0].(map[string]interface{})
	if normalized["type"] != "function" {
		t.Errorf("expected type=function, got %v", normalized["type"])
	}
	if normalized["name"] != "get_weather" {
		t.Errorf("expected name=get_weather, got %v", normalized["name"])
	}
	if normalized["description"] != "Get current weather" {
		t.Errorf("expected description, got %v", normalized["description"])
	}
	if normalized["strict"] != true {
		t.Errorf("expected strict=true, got %v", normalized["strict"])
	}
	params, ok := normalized["parameters"].(map[string]interface{})
	if !ok {
		t.Fatal("expected parameters to be map")
	}
	if params["type"] != "object" {
		t.Errorf("expected parameters.type=object, got %v", params["type"])
	}
}

func TestNormalizeTools_FunctionWithoutOptionalFields(t *testing.T) {
	// Test function tool with only name (no description, parameters, strict)
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name": "simple_tool",
			},
		},
	}
	result := normalizeTools(tools)
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	normalized := result[0].(map[string]interface{})
	if normalized["name"] != "simple_tool" {
		t.Errorf("expected name=simple_tool, got %v", normalized["name"])
	}
	// description and parameters should be absent (not nil)
	if _, ok := normalized["description"]; ok {
		t.Error("description should not be present when not provided")
	}
}

func TestNormalizeTools_NonFunctionToolPassthrough(t *testing.T) {
	// Test that non-function tools pass through unchanged
	tools := []interface{}{
		map[string]interface{}{
			"type": "other_type",
			"data": "value",
		},
	}
	result := normalizeTools(tools)
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	if result[0].(map[string]interface{})["type"] != "other_type" {
		t.Error("non-function tool should pass through unchanged")
	}
}

func TestNormalizeTools_FunctionWithoutFunctionKey(t *testing.T) {
	// Test type=function but missing function key - passes through unchanged
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
		},
	}
	result := normalizeTools(tools)
	if len(result) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(result))
	}
	// Should pass through as-is
}

func TestNormalizeTools_EmptyToolsArray(t *testing.T) {
	tools := []interface{}{}
	result := normalizeTools(tools)
	if len(result) != 0 {
		t.Fatalf("expected 0 tools, got %d", len(result))
	}
}

func TestNormalizeTools_MultipleMixedTools(t *testing.T) {
	tools := []interface{}{
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name": "tool_a",
			},
		},
		map[string]interface{}{
			"type": "other",
		},
		map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name":        "tool_b",
				"description": "A description",
			},
		},
	}
	result := normalizeTools(tools)
	if len(result) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(result))
	}
}

// SECTION: normalizeToolChoice tests (0% → 100%)

func TestNormalizeToolChoice_FunctionWithName(t *testing.T) {
	// Test function tool_choice with specific function name
	tc := map[string]interface{}{
		"type": "function",
		"function": map[string]interface{}{
			"name": "get_weather",
		},
	}
	result := normalizeToolChoice(tc)
	normalized := result.(map[string]interface{})
	if normalized["type"] != "function" {
		t.Errorf("expected type=function, got %v", normalized["type"])
	}
	if normalized["name"] != "get_weather" {
		t.Errorf("expected name=get_weather, got %v", normalized["name"])
	}
}

func TestNormalizeToolChoice_StringPassthrough(t *testing.T) {
	// Test that string values like "auto", "none", "required" pass through
	for _, val := range []string{"auto", "none", "required"} {
		result := normalizeToolChoice(val)
		if result != val {
			t.Errorf("expected %q to pass through unchanged, got %v", val, result)
		}
	}
}

func TestNormalizeToolChoice_FunctionWithoutName(t *testing.T) {
	// Test function tool_choice with missing name - returns original
	tc := map[string]interface{}{
		"type": "function",
		"function": map[string]interface{}{
			"description": "no name",
		},
	}
	result := normalizeToolChoice(tc)
	normalized := result.(map[string]interface{})
	// Should return original since name is missing
	if normalized["type"] != "function" {
		t.Error("expected type=function in result")
	}
}

func TestNormalizeToolChoice_NonFunctionMapPassthrough(t *testing.T) {
	// Test non-function map passes through unchanged
	tc := map[string]interface{}{
		"type": "unknown",
		"data": "value",
	}
	result := normalizeToolChoice(tc)
	if result.(map[string]interface{})["type"] != "unknown" {
		t.Error("non-function map should pass through")
	}
}

// SECTION: normalizeContent tests (15.8% → higher)

func TestNormalizeContent_Nil(t *testing.T) {
	result := normalizeContent(nil)
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

func TestNormalizeContent_String(t *testing.T) {
	result := normalizeContent("hello world")
	if result != "hello world" {
		t.Errorf("expected 'hello world', got %q", result)
	}
}

func TestNormalizeContent_PartsWithText(t *testing.T) {
	// Test content as array of parts with text type
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Hello"},
		map[string]interface{}{"type": "text", "text": " World"},
	}
	result := normalizeContent(content)
	if result != "Hello World" {
		t.Errorf("expected 'Hello World', got %q", result)
	}
}

func TestNormalizeContent_PartsWithMixedTypes(t *testing.T) {
	// Test content parts with non-text types that should be skipped
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Hello"},
		map[string]interface{}{"type": "image", "data": "abc123"},
		map[string]interface{}{"type": "text", "text": " World"},
	}
	result := normalizeContent(content)
	if result != "Hello World" {
		t.Errorf("expected 'Hello World', got %q", result)
	}
}

func TestNormalizeContent_PartsWithInvalidItems(t *testing.T) {
	// Test that non-map items in parts are skipped
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Valid"},
		"not a map",
		123,
		map[string]interface{}{"type": "text", "text": " End"},
	}
	result := normalizeContent(content)
	if result != "Valid End" {
		t.Errorf("expected 'Valid End', got %q", result)
	}
}

func TestNormalizeContent_UnknownTypeFallsBackToSprintf(t *testing.T) {
	// Test that unknown content types fall back to fmt.Sprintf
	content := map[string]interface{}{"unknown": "value"}
	result := normalizeContent(content)
	if result != `map[unknown:value]` {
		t.Errorf("expected 'map[unknown:value]', got %q", result)
	}
}

func TestNormalizeContent_NilInPartsSkipped(t *testing.T) {
	// Test that nil values in parts are handled
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Hello"},
		nil,
	}
	result := normalizeContent(content)
	if result != "Hello" {
		t.Errorf("expected 'Hello', got %q", result)
	}
}

func TestNormalizeContent_EmptyPartsArray(t *testing.T) {
	content := []interface{}{}
	result := normalizeContent(content)
	if result != "" {
		t.Errorf("expected empty string, got %q", result)
	}
}

// SECTION: convertToCodexRequest tests (40.7% → higher)

func TestConvertToCodexRequest_InvalidJSON(t *testing.T) {
	_, err := convertToCodexRequest([]byte(`{invalid json`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestConvertToCodexRequest_SystemMessage(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"system","content":"You are helpful"},{"role":"user","content":"hi"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["instructions"] != "You are helpful" {
		t.Errorf("expected instructions='You are helpful', got %v", req["instructions"])
	}
}

func TestConvertToCodexRequest_DeveloperMessage(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"developer","content":"You are helpful"},{"role":"user","content":"hi"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["instructions"] != "You are helpful" {
		t.Errorf("expected instructions='You are helpful', got %v", req["instructions"])
	}
}

func TestConvertToCodexRequest_MultipleSystemMessages(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"system","content":"First"},{"role":"system","content":"Second"},{"role":"user","content":"hi"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["instructions"] != "First\nSecond" {
		t.Errorf("expected 'First\\nSecond', got %v", req["instructions"])
	}
}

func TestConvertToCodexRequest_ToolRole(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"tool","tool_call_id":"call_123","content":"weather is nice"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	if len(input) != 1 {
		t.Fatalf("expected 1 input, got %d", len(input))
	}
	msg := input[0].(map[string]interface{})
	if msg["type"] != "function_call_output" {
		t.Errorf("expected type=function_call_output, got %v", msg["type"])
	}
	if msg["call_id"] != "call_123" {
		t.Errorf("expected call_id=call_123, got %v", msg["call_id"])
	}
	if msg["output"] != "weather is nice" {
		t.Errorf("expected output='weather is nice', got %v", msg["output"])
	}
}

func TestConvertToCodexRequest_AssistantWithToolCalls(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"assistant","content":"Let me check","tool_calls":[{"id":"call_1","function":{"name":"get_weather","arguments":"{}"}}]}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	// Should have message + function call
	if len(input) != 2 {
		t.Fatalf("expected 2 inputs (message + function call), got %d", len(input))
	}
	fnCall := input[1].(map[string]interface{})
	if fnCall["type"] != "function_call" {
		t.Errorf("expected type=function_call, got %v", fnCall["type"])
	}
	if fnCall["call_id"] != "call_1" {
		t.Errorf("expected call_id=call_1, got %v", fnCall["call_id"])
	}
	if fnCall["name"] != "get_weather" {
		t.Errorf("expected name=get_weather, got %v", fnCall["name"])
	}
	if fnCall["arguments"] != "{}" {
		t.Errorf("expected arguments={}, got %v", fnCall["arguments"])
	}
}

func TestConvertToCodexRequest_AssistantWithToolCallsEmptyContent(t *testing.T) {
	// Test assistant message with tool calls but empty content - should not add empty message
	body := `{"model":"gpt-4o","messages":[{"role":"assistant","content":"","tool_calls":[{"id":"call_1","function":{"name":"get_weather","arguments":"{}"}}]}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	// Should only have function call (no empty message)
	if len(input) != 1 {
		t.Fatalf("expected 1 input (only function call), got %d", len(input))
	}
}

func TestConvertToCodexRequest_AssistantWithEmptyToolCalls(t *testing.T) {
	// Test assistant message with empty tool_calls array - should add regular message
	body := `{"model":"gpt-4o","messages":[{"role":"assistant","content":"hello","tool_calls":[]}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	if len(input) != 1 {
		t.Fatalf("expected 1 input, got %d", len(input))
	}
}

func TestConvertToCodexRequest_AssistantWithNilToolCalls(t *testing.T) {
	// Test assistant message with nil tool_calls
	body := `{"model":"gpt-4o","messages":[{"role":"assistant","content":"hello","tool_calls":null}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	if len(input) != 1 {
		t.Fatalf("expected 1 input, got %d", len(input))
	}
}

func TestConvertToCodexRequest_WithTools(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"get_weather","description":"Get weather"}}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	tools, ok := req["tools"]
	if !ok {
		t.Fatal("expected tools in request")
	}
	toolsArr := tools.([]interface{})
	if len(toolsArr) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(toolsArr))
	}
}

func TestConvertToCodexRequest_WithToolChoice(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tool_choice":"required"}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["tool_choice"] != "required" {
		t.Errorf("expected tool_choice=required, got %v", req["tool_choice"])
	}
}

func TestConvertToCodexRequest_WithReasoningEffort(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"high"}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	reasoning, ok := req["reasoning"].(map[string]interface{})
	if !ok {
		t.Fatal("expected reasoning map")
	}
	if reasoning["effort"] != "high" {
		t.Errorf("expected effort=high, got %v", reasoning["effort"])
	}
}

func TestConvertToCodexRequest_WithReasoningObject(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"reasoning":{"effort":"low"}}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	reasoning, ok := req["reasoning"].(map[string]interface{})
	if !ok {
		t.Fatal("expected reasoning map")
	}
	if reasoning["effort"] != "low" {
		t.Errorf("expected effort=low, got %v", reasoning["effort"])
	}
}

func TestConvertToCodexRequest_WithTopP(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"top_p":0.9}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["top_p"] != 0.9 {
		t.Errorf("expected top_p=0.9, got %v", req["top_p"])
	}
}

func TestConvertToCodexRequest_TemperatureStrippedForGpt54(t *testing.T) {
	// Temperature should be stripped for gpt-5.4 models
	body := `{"model":"gpt-5.4","messages":[{"role":"user","content":"hi"}],"temperature":0.5}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if _, ok := req["temperature"]; ok {
		t.Error("temperature should be stripped for gpt-5.4")
	}
}

func TestConvertToCodexRequest_TemperatureStrippedForGpt54WithSuffix(t *testing.T) {
	// Temperature should be stripped for gpt-5.4-* models
	body := `{"model":"gpt-5.4-high","messages":[{"role":"user","content":"hi"}],"temperature":0.5}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if _, ok := req["temperature"]; ok {
		t.Error("temperature should be stripped for gpt-5.4-high")
	}
}

func TestConvertToCodexRequest_TemperaturePreservedForOtherModels(t *testing.T) {
	// Temperature should be preserved for non-gpt-5.4 models
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0.7}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["temperature"] != 0.7 {
		t.Errorf("expected temperature=0.7, got %v", req["temperature"])
	}
}

func TestConvertToCodexRequest_ModelCodexPrefix(t *testing.T) {
	// Model prefix "codex/" should be stripped
	body := `{"model":"codex/gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["model"] != "gpt-4o" {
		t.Errorf("expected model=gpt-4o (stripped codex/), got %v", req["model"])
	}
}

func TestConvertToCodexRequest_AlwaysStreams(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":false}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	// Codex backend always streams
	if req["stream"] != true {
		t.Errorf("expected stream=true (always), got %v", req["stream"])
	}
}

func TestConvertToCodexRequest_StoreFalse(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if req["store"] != false {
		t.Errorf("expected store=false, got %v", req["store"])
	}
}

func TestConvertToCodexRequest_EmptyMessages(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	// When messages is empty array, input is nil slice which marshals to null
	input := req["input"]
	if input != nil {
		t.Errorf("expected nil input for empty messages, got %v", input)
	}
}

func TestConvertToCodexRequest_InvalidMessageType(t *testing.T) {
	// Messages that are not maps should be skipped
	body := `{"model":"gpt-4o","messages":["invalid",123,null,{"role":"user","content":"valid"}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	if len(input) != 1 {
		t.Errorf("expected 1 valid input, got %d", len(input))
	}
}

func TestConvertToCodexRequest_UserContentAsParts(t *testing.T) {
	// Test user message with content as array of parts
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":[{"type":"text","text":"Hello"},{"type":"text","text":" World"}]}]}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	input := req["input"].([]interface{})
	msg := input[0].(map[string]interface{})
	if msg["content"] != "Hello World" {
		t.Errorf("expected content='Hello World', got %v", msg["content"])
	}
}

// EVO-11: Document that image_url parts are silently dropped by normalizeContent.
// This is the root cause of the false Vision capability — Codex cannot forward images.
func TestNormalizeContent_ImageURL_SilentlyDropped(t *testing.T) {
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Describe this image:"},
		map[string]interface{}{
			"type": "image_url",
			"image_url": map[string]interface{}{
				"url": "data:image/png;base64,iVBORw0KGgo=",
			},
		},
	}
	result := normalizeContent(content)
	// Only the text part survives — image_url is dropped without error.
	// This documents why Vision=false for Codex (EVO-11).
	if result != "Describe this image:" {
		t.Errorf("expected only text part, got %q", result)
	}
}

// TestConvertToCodexRequest_TemperatureStrippedForGpt55 verifies gpt-5.5 also
// has temperature stripped (same Codex backend restriction as gpt-5.4).
func TestConvertToCodexRequest_TemperatureStrippedForGpt55(t *testing.T) {
	body := `{"model":"gpt-5.5","messages":[{"role":"user","content":"hi"}],"temperature":0.5}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if _, ok := req["temperature"]; ok {
		t.Error("temperature should be stripped for gpt-5.5")
	}
}

// TestConvertToCodexRequest_TemperatureStrippedForGpt55WithSuffix verifies
// gpt-5.5-* variants also strip temperature.
func TestConvertToCodexRequest_TemperatureStrippedForGpt55WithSuffix(t *testing.T) {
	body := `{"model":"gpt-5.5-high","messages":[{"role":"user","content":"hi"}],"temperature":0.5}`
	result, err := convertToCodexRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	var req map[string]interface{}
	if err := json.Unmarshal(result, &req); err != nil {
		t.Fatal(err)
	}
	if _, ok := req["temperature"]; ok {
		t.Error("temperature should be stripped for gpt-5.5-high")
	}
}
