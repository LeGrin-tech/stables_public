package codex

import (
	"encoding/json"
	"strings"
	"testing"
)

// SECTION: collectCodexResponse integration tests (io.Reader input)

// TestCollectCodexResponse_TextOnly verifies a response with only text deltas.
func TestCollectCodexResponse_TextOnly(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-1","model":"gpt-4","status":"in_progress"}}

event: response.output_text.delta
data: {"delta":"Hello"}

event: response.output_text.delta
data: {"delta":" world"}

event: response.completed
data: {"response":{"id":"resp-1","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	if msg["content"] != "Hello world" {
		t.Errorf("expected content 'Hello world', got %v", msg["content"])
	}
	if got["model"] != "gpt-4" {
		t.Errorf("expected model 'gpt-4', got %v", got["model"])
	}
}

// TestCollectCodexResponse_ToolCallsOnly verifies a response with tool calls and argument deltas.
func TestCollectCodexResponse_ToolCallsOnly(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-2","model":"gpt-4"}}

event: response.output_item.added
data: {"item":{"type":"function_call","id":"item-1","call_id":"call-abc","name":"get_weather","arguments":""}}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":"{\"city\":"}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":"\"NYC\"}"}

event: response.completed
data: {"response":{"id":"resp-2","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	tcs := msg["tool_calls"].([]map[string]interface{})
	if len(tcs) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tcs))
	}
	fn := tcs[0]["function"].(map[string]interface{})
	if fn["name"] != "get_weather" {
		t.Errorf("expected tool name 'get_weather', got %v", fn["name"])
	}
	if fn["arguments"] != `{"city":"NYC"}` {
		t.Errorf("expected arguments '{\"city\":\"NYC\"}', got %v", fn["arguments"])
	}
}

// TestCollectCodexResponse_MixedTextAndToolCalls verifies both text and tool calls in one response.
func TestCollectCodexResponse_MixedTextAndToolCalls(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-3","model":"gpt-4"}}

event: response.output_text.delta
data: {"delta":"Sure, let me check that."}

event: response.output_item.added
data: {"item":{"type":"function_call","call_id":"call-xyz","name":"search","arguments":"{\"query\":\"go\"}"}}

event: response.completed
data: {"response":{"id":"resp-3","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	tcs := msg["tool_calls"].([]map[string]interface{})
	if len(tcs) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tcs))
	}
	fn := tcs[0]["function"].(map[string]interface{})
	if fn["name"] != "search" {
		t.Errorf("expected tool name 'search', got %v", fn["name"])
	}
}

// TestCollectCodexResponse_UsageParsing verifies usage fields are correctly extracted.
func TestCollectCodexResponse_UsageParsing(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-4","model":"gpt-4","usage":{"input_tokens":10,"output_tokens":20,"total_tokens":30}}}

event: response.completed
data: {"response":{"id":"resp-4","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	usage := got["usage"].(map[string]interface{})
	if usage["prompt_tokens"].(int) != 10 {
		t.Errorf("expected prompt_tokens 10, got %v", usage["prompt_tokens"])
	}
	if usage["completion_tokens"].(int) != 20 {
		t.Errorf("expected completion_tokens 20, got %v", usage["completion_tokens"])
	}
	if usage["total_tokens"].(int) != 30 {
		t.Errorf("expected total_tokens 30, got %v", usage["total_tokens"])
	}
}

// TestCollectCodexResponse_UsageComputed verifies total_tokens is computed when missing.
func TestCollectCodexResponse_UsageComputed(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-5","model":"gpt-4","usage":{"input_tokens":5,"output_tokens":15}}}

event: response.completed
data: {"response":{"id":"resp-5","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	usage := got["usage"].(map[string]interface{})
	if usage["total_tokens"].(int) != 20 {
		t.Errorf("expected total_tokens 20 (computed), got %v", usage["total_tokens"])
	}
}

// TestCollectCodexResponse_IncompleteStatus verifies incomplete status yields finish_reason "length".
func TestCollectCodexResponse_IncompleteStatus(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-6","model":"gpt-4","status":"incomplete"}}

event: response.output_text.delta
data: {"delta":"Partial"}

event: response.completed
data: {"response":{"id":"resp-6","status":"incomplete"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	fr := choices[0].(map[string]interface{})["finish_reason"]
	if fr != "length" {
		t.Errorf("expected finish_reason 'length', got %v", fr)
	}
}

// TestCollectCodexResponse_NestedResponseObject verifies nested response object in event data.
func TestCollectCodexResponse_NestedResponseObject(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-7","model":"claude-3","status":"completed","usage":{"input_tokens":2,"output_tokens":5}}}

event: response.completed
data: {"response":{"id":"resp-7","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got["id"] != "resp-7" {
		t.Errorf("expected id 'resp-7', got %v", got["id"])
	}
}

// TestCollectCodexResponse_EmptyArgumentsInToolCall verifies tool call with empty arguments gets "{}".
func TestCollectCodexResponse_EmptyArgumentsInToolCall(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-8","model":"gpt-4"}}

event: response.output_item.added
data: {"item":{"type":"function_call","call_id":"call-empty","name":"noop","arguments":""}}

event: response.completed
data: {"response":{"id":"resp-8","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	tcs := msg["tool_calls"].([]map[string]interface{})
	fn := tcs[0]["function"].(map[string]interface{})
	if fn["arguments"] != "{}" {
		t.Errorf("expected arguments '{}', got %v", fn["arguments"])
	}
}

// TestCollectCodexResponse_UnknownEvent verifies unknown events are silently ignored.
func TestCollectCodexResponse_UnknownEvent(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-9","model":"gpt-4"}}

event: unknown.event
data: {"some":"data"}

event: response.output_text.delta
data: {"delta":"Hello"}

event: response.completed
data: {"response":{"id":"resp-9","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	if msg["content"] != "Hello" {
		t.Errorf("expected content 'Hello', got %v", msg["content"])
	}
}

// TestCollectCodexResponse_MalformedJSON verifies malformed JSON in data is silently skipped.
func TestCollectCodexResponse_MalformedJSON(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-10","model":"gpt-4"}}

event: response.output_text.delta
data: not-valid-json

event: response.output_text.delta
data: {"delta":"Works"}

event: response.completed
data: {"response":{"id":"resp-10","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	if msg["content"] != "Works" {
		t.Errorf("expected content 'Works', got %v", msg["content"])
	}
}

// TestCollectCodexResponse_DefaultID verifies a default ID is generated when none provided.
func TestCollectCodexResponse_DefaultID(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"model":"gpt-4"}}

event: response.completed
data: {"response":{"status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	id := got["id"].(string)
	if !strings.HasPrefix(id, "codex-") {
		t.Errorf("expected id to start with 'codex-', got %v", id)
	}
}

// TestCollectCodexResponse_NoDataLines verifies events with data but empty lines are handled.
func TestCollectCodexResponse_NoDataLines(t *testing.T) {
	// language=none
	sse := `event: response.created
data: {"response":{"id":"resp-11","model":"gpt-4"}}

event: response.output_text.delta
data: 

event: response.completed
data: {"response":{"id":"resp-11","status":"completed"}}
`
	got, err := collectCodexResponse(strings.NewReader(sse), "test-model")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got["id"] != "resp-11" {
		t.Errorf("expected id 'resp-11', got %v", got["id"])
	}
}

// SECTION: codexState.handleEvent unit tests

func TestHandleEvent_ResponseCreated(t *testing.T) {
	s := &codexState{model: "base-model", toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.created", `{"response":{"id":"new-id","model":"new-model","status":"active"}}`)
	if s.id != "new-id" {
		t.Errorf("expected id 'new-id', got %q", s.id)
	}
	if s.model != "new-model" {
		t.Errorf("expected model 'new-model', got %q", s.model)
	}
	if s.status != "active" {
		t.Errorf("expected status 'active', got %q", s.status)
	}
}

func TestHandleEvent_ResponseCreatedWithUsage(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.created", `{"response":{"id":"id-1","usage":{"input_tokens":5,"output_tokens":10,"total_tokens":15}}}`)
	if s.usage["input_tokens"] != float64(5) {
		t.Errorf("expected input_tokens 5, got %v", s.usage["input_tokens"])
	}
}

func TestHandleEvent_OutputTextDelta(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.output_text.delta", `{"delta":"hello"}`)
	s.handleEvent("response.output_text.delta", `{"delta":" world"}`)
	if s.text != "hello world" {
		t.Errorf("expected 'hello world', got %q", s.text)
	}
}

func TestHandleEvent_OutputItemAdded_FunctionCall(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.output_item.added", `{"item":{"type":"function_call","call_id":"cc-1","name":"fn","arguments":"{}"}}`)
	if len(s.toolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(s.toolCalls))
	}
	if s.toolCalls[0]["id"] != "cc-1" {
		t.Errorf("expected call id 'cc-1', got %v", s.toolCalls[0]["id"])
	}
	fn := s.toolCalls[0]["function"].(map[string]interface{})
	if fn["name"] != "fn" {
		t.Errorf("expected name 'fn', got %v", fn["name"])
	}
}

func TestHandleEvent_OutputItemAdded_NonFunctionCall(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.output_item.added", `{"item":{"type":"text","content":"hello"}}`)
	if len(s.toolCalls) != 0 {
		t.Errorf("expected 0 tool calls for non-function type, got %d", len(s.toolCalls))
	}
}

func TestHandleEvent_OutputItemAdded_UsesIdAsFallback(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	s.handleEvent("response.output_item.added", `{"item":{"type":"function_call","id":"item-x","name":"fallback","arguments":""}}`)
	if len(s.toolCalls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(s.toolCalls))
	}
	if s.toolCallIndexByItemID["item-x"] != 0 {
		t.Errorf("expected item index 0 for item-x, got %v", s.toolCallIndexByItemID["item-x"])
	}
}

func TestHandleEvent_FunctionCallArgumentsDelta(t *testing.T) {
	s := &codexState{
		toolCallIndexByItemID: map[string]int{"item-y": 0},
		toolCalls: []map[string]interface{}{
			{"id": "c1", "type": "function", "function": map[string]interface{}{"name": "test", "arguments": `{"a":`}},
		},
	}
	// delta is "1}" so arguments become {"a":1}
	s.handleEvent("response.function_call_arguments.delta", `{"item_id":"item-y","delta":"1}"}`)
	fn := s.toolCalls[0]["function"].(map[string]interface{})
	if fn["arguments"] != `{"a":1}` {
		t.Errorf("expected arguments '{\"a\":1}', got %v", fn["arguments"])
	}
}

func TestHandleEvent_FunctionCallArgumentsDelta_NoItemID(t *testing.T) {
	s := &codexState{
		toolCallIndexByItemID: make(map[string]int),
		toolCalls: []map[string]interface{}{
			{"id": "c1", "type": "function", "function": map[string]interface{}{"name": "test", "arguments": "a"}},
		},
	}
	// no item_id — should append to last tool call
	s.handleEvent("response.function_call_arguments.delta", `{"delta":"b"}`)
	fn := s.toolCalls[0]["function"].(map[string]interface{})
	if fn["arguments"] != "ab" {
		t.Errorf("expected arguments 'ab', got %v", fn["arguments"])
	}
}

func TestHandleEvent_MalformedData(t *testing.T) {
	s := &codexState{toolCallIndexByItemID: make(map[string]int)}
	// should not panic, just skip
	s.handleEvent("response.created", "not json at all")
	s.handleEvent("response.created", "")
	if s.id != "" {
		t.Errorf("expected empty id after bad data, got %q", s.id)
	}
}

// SECTION: codexState.buildResponse unit tests

func TestBuildResponse_TextOnly(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		text:  "hello",
	}
	got := s.buildResponse()
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	if msg["content"] != "hello" {
		t.Errorf("expected content 'hello', got %v", msg["content"])
	}
	fr := choices[0].(map[string]interface{})["finish_reason"]
	if fr != "stop" {
		t.Errorf("expected finish_reason 'stop', got %v", fr)
	}
}

func TestBuildResponse_ToolCallsPresent(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		toolCalls: []map[string]interface{}{
			{"id": "c1", "type": "function", "function": map[string]interface{}{"name": "fn", "arguments": ""}},
		},
	}
	got := s.buildResponse()
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	fr := choices[0].(map[string]interface{})["finish_reason"]
	if fr != "tool_calls" {
		t.Errorf("expected finish_reason 'tool_calls', got %v", fr)
	}
	if msg["content"] != nil {
		t.Errorf("expected nil content with tool calls, got %v", msg["content"])
	}
	fn := msg["tool_calls"].([]map[string]interface{})[0]["function"].(map[string]interface{})
	if fn["arguments"] != "{}" {
		t.Errorf("expected empty arguments to become '{}', got %v", fn["arguments"])
	}
}

func TestBuildResponse_ToolCallsWithText(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		text:  "Here is the result",
		toolCalls: []map[string]interface{}{
			{"id": "c1", "type": "function", "function": map[string]interface{}{"name": "fn", "arguments": "{}"}},
		},
	}
	got := s.buildResponse()
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	// when both text and tool calls, content should be the text
	if msg["content"] != "Here is the result" {
		t.Errorf("expected content 'Here is the result', got %v", msg["content"])
	}
}

func TestBuildResponse_EmptyToolCallsStayEmpty(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		toolCalls: []map[string]interface{}{
			{"id": "c1", "type": "function", "function": map[string]interface{}{"name": "fn", "arguments": "already-set"}},
		},
	}
	got := s.buildResponse()
	choices := got["choices"].([]interface{})
	msg := choices[0].(map[string]interface{})["message"].(map[string]interface{})
	fn := msg["tool_calls"].([]map[string]interface{})[0]["function"].(map[string]interface{})
	if fn["arguments"] != "already-set" {
		t.Errorf("expected non-empty arguments to stay, got %v", fn["arguments"])
	}
}

func TestBuildResponse_UsageFields(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		usage: map[string]interface{}{"input_tokens": float64(7), "output_tokens": float64(13)},
	}
	got := s.buildResponse()
	usage := got["usage"].(map[string]interface{})
	if usage["prompt_tokens"].(int) != 7 {
		t.Errorf("expected prompt_tokens 7, got %v", usage["prompt_tokens"])
	}
	if usage["completion_tokens"].(int) != 13 {
		t.Errorf("expected completion_tokens 13, got %v", usage["completion_tokens"])
	}
	if usage["total_tokens"].(int) != 20 {
		t.Errorf("expected total_tokens 20, got %v", usage["total_tokens"])
	}
}

func TestBuildResponse_UsageFloatValues(t *testing.T) {
	s := &codexState{
		id:    "test-id",
		model: "gpt-4",
		usage: map[string]interface{}{"input_tokens": float64(1.5), "output_tokens": float64(2.5)}, // float64 from JSON
	}
	got := s.buildResponse()
	usage := got["usage"].(map[string]interface{})
	if usage["prompt_tokens"] != 1 {
		t.Errorf("expected prompt_tokens 1, got %v", usage["prompt_tokens"])
	}
	if usage["completion_tokens"] != 2 {
		t.Errorf("expected completion_tokens 2, got %v", usage["completion_tokens"])
	}
}

func TestBuildResponse_ObjectField(t *testing.T) {
	s := &codexState{id: "test-id", model: "gpt-4"}
	got := s.buildResponse()
	if got["object"] != "chat.completion" {
		t.Errorf("expected object 'chat.completion', got %v", got["object"])
	}
}

// SECTION: jsonInt edge cases

func TestJsonInt_NilMap(t *testing.T) {
	if jsonInt(nil, "key") != 0 {
		t.Error("expected 0 for nil map")
	}
}

func TestJsonInt_MissingKey(t *testing.T) {
	m := map[string]interface{}{"other": float64(5)}
	if jsonInt(m, "missing") != 0 {
		t.Error("expected 0 for missing key")
	}
}

func TestJsonInt_FloatValue(t *testing.T) {
	m := map[string]interface{}{"key": float64(42)}
	if jsonInt(m, "key") != 42 {
		t.Errorf("expected 42, got %v", jsonInt(m, "key"))
	}
}

func TestJsonInt_IntValue(t *testing.T) {
	m := map[string]interface{}{"key": 42}
	if jsonInt(m, "key") != 42 {
		t.Errorf("expected 42, got %v", jsonInt(m, "key"))
	}
}

func TestJsonInt_JsonNumberValue(t *testing.T) {
	m := map[string]interface{}{"key": json.Number("99")}
	if jsonInt(m, "key") != 99 {
		t.Errorf("expected 99, got %v", jsonInt(m, "key"))
	}
}

func TestJsonInt_UnknownType(t *testing.T) {
	m := map[string]interface{}{"key": "string"}
	if jsonInt(m, "key") != 0 {
		t.Errorf("expected 0 for unknown type, got %v", jsonInt(m, "key"))
	}
}
