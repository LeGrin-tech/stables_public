package handlers

// RED tests for EVO-18: Responses API SSE function/tool-call streaming.
//
// These tests MUST FAIL until the following are implemented:
//   1. validateResponsesStreamRequest allows tools+tool_choice when streaming
//   2. chatStreamDelta extended with ToolCalls field
//   3. handleStream detects tool-call chunks and emits function_call events
//   4. Parallel tool-call (index > 0) rejected with response.error
//
// Required Responses API SSE event sequence for a single tool call:
//   response.created
//   response.output_item.added        (type=function_call, status=in_progress)
//   response.function_call_arguments.delta  (one per chunk)
//   response.function_call_arguments.done
//   response.output_item.done         (type=function_call, with name+call_id)
//   response.completed                (output[0].type=function_call)

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Helpers: mock tool-call SSE streams
// ---------------------------------------------------------------------------

// toolCallSSEBody builds a Chat Completions SSE stream that streams a single
// function call with argument chunks. This mirrors real OpenAI streaming output.
//
// OpenAI tool-call streaming format:
//
//	chunk 1: choices[0].delta.tool_calls[0] = {index:0, id:"call_abc", type:"function", function:{name:"get_weather", arguments:""}}
//	chunk 2: choices[0].delta.tool_calls[0] = {index:0, function:{arguments:"{\"loc"}}
//	chunk 3: choices[0].delta.tool_calls[0] = {index:0, function:{arguments:"ation\": \"NYC\"}"}}
//	finish:  choices[0].finish_reason = "tool_calls"
func toolCallSSEBody(chatID, model, callID, funcName string, argChunks []string) string {
	var sb strings.Builder

	// First chunk: tool_call header (id, name, empty arguments)
	firstChunk := map[string]interface{}{
		"id":    chatID,
		"model": model,
		"choices": []map[string]interface{}{{
			"index": 0,
			"delta": map[string]interface{}{
				"role": "assistant",
				"tool_calls": []map[string]interface{}{{
					"index": 0,
					"id":    callID,
					"type":  "function",
					"function": map[string]interface{}{
						"name":      funcName,
						"arguments": "",
					},
				}},
			},
			"finish_reason": nil,
		}},
	}
	b, _ := json.Marshal(firstChunk)
	fmt.Fprintf(&sb, "data: %s\n\n", b)

	// Argument delta chunks
	for _, arg := range argChunks {
		argChunk := map[string]interface{}{
			"id":    chatID,
			"model": model,
			"choices": []map[string]interface{}{{
				"index": 0,
				"delta": map[string]interface{}{
					"tool_calls": []map[string]interface{}{{
						"index": 0,
						"function": map[string]interface{}{
							"arguments": arg,
						},
					}},
				},
				"finish_reason": nil,
			}},
		}
		b, _ := json.Marshal(argChunk)
		fmt.Fprintf(&sb, "data: %s\n\n", b)
	}

	// Finish chunk
	finishChunk := map[string]interface{}{
		"id":    chatID,
		"model": model,
		"choices": []map[string]interface{}{{
			"index":         0,
			"delta":         map[string]interface{}{},
			"finish_reason": "tool_calls",
		}},
	}
	b, _ = json.Marshal(finishChunk)
	fmt.Fprintf(&sb, "data: %s\n\n", b)

	sb.WriteString("data: [DONE]\n\n")
	return sb.String()
}

// parallelToolCallSSEBody builds a Chat SSE stream with two tool calls (index 0 and 1).
// This should trigger the parallel-tool-call rejection.
func parallelToolCallSSEBody(chatID, model string) string {
	var sb strings.Builder

	// First tool call (index 0)
	chunk1 := map[string]interface{}{
		"id":    chatID,
		"model": model,
		"choices": []map[string]interface{}{{
			"index": 0,
			"delta": map[string]interface{}{
				"role": "assistant",
				"tool_calls": []map[string]interface{}{{
					"index": 0,
					"id":    "call_aaa",
					"type":  "function",
					"function": map[string]interface{}{
						"name":      "func_a",
						"arguments": "",
					},
				}},
			},
			"finish_reason": nil,
		}},
	}
	b, _ := json.Marshal(chunk1)
	fmt.Fprintf(&sb, "data: %s\n\n", b)

	// Second tool call (index 1) — this should trigger rejection
	chunk2 := map[string]interface{}{
		"id":    chatID,
		"model": model,
		"choices": []map[string]interface{}{{
			"index": 0,
			"delta": map[string]interface{}{
				"tool_calls": []map[string]interface{}{{
					"index": 1,
					"id":    "call_bbb",
					"type":  "function",
					"function": map[string]interface{}{
						"name":      "func_b",
						"arguments": "",
					},
				}},
			},
			"finish_reason": nil,
		}},
	}
	b, _ = json.Marshal(chunk2)
	fmt.Fprintf(&sb, "data: %s\n\n", b)

	sb.WriteString("data: [DONE]\n\n")
	return sb.String()
}

// mockToolCallChatHandler returns a handler that streams a single tool call.
func mockToolCallChatHandler(chatID, model, callID, funcName string, argChunks []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, toolCallSSEBody(chatID, model, callID, funcName, argChunks))
	}
}

// mockParallelToolCallChatHandler returns a handler that streams two tool calls.
func mockParallelToolCallChatHandler(chatID, model string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, parallelToolCallSSEBody(chatID, model))
	}
}

// responsesStreamRequestWithTools builds a streaming Responses API request body with tools.
func responsesStreamRequestWithTools(model string) string {
	return fmt.Sprintf(`{
		"model": %q,
		"input": [{"type":"message","role":"user","content":"What is the weather in NYC?"}],
		"stream": true,
		"tools": [{"type":"function","name":"get_weather","parameters":{"type":"object","properties":{"location":{"type":"string"}}}}],
		"tool_choice": "auto"
	}`, model)
}

// ---------------------------------------------------------------------------
// Test 1: Tools allowed by stream validation
// ---------------------------------------------------------------------------

// TestValidateResponsesStreamRequest_ToolsAllowedForStreaming verifies that
// after EVO-18, tools and tool_choice are NO LONGER rejected for streaming.
func TestValidateResponsesStreamRequest_ToolsAllowedForStreaming(t *testing.T) {
	req := &responsesRequest{
		Model:      "gpt-4o",
		Stream:     true,
		Tools:      []json.RawMessage{json.RawMessage(`{"type":"function","name":"get_weather"}`)},
		ToolChoice: json.RawMessage(`"auto"`),
		Input:      []responsesInputItem{{Type: "message", Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	err := validateResponsesStreamRequest(req)
	if err != nil {
		t.Errorf("expected nil error for streaming + tools (EVO-18 allows this), got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Test 2: Single tool-call stream emits correct ordered Responses events
// ---------------------------------------------------------------------------

// TestResponsesSSE_ToolCallEventSequence verifies the full event sequence for
// a single function call streamed via Responses API SSE.
func TestResponsesSSE_ToolCallEventSequence(t *testing.T) {
	chatHandler := mockToolCallChatHandler(
		"chatcmpl-tc1", "gpt-4o",
		"call_abc123", "get_weather",
		[]string{`{"loc`, `ation": "NYC"}`},
	)
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequestWithTools("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
	}

	events := parseSSEEvents(w.Body.String())
	if len(events) == 0 {
		t.Fatal("no SSE events received")
	}

	wantSequence := []string{
		"response.created",
		"response.output_item.added",             // type=function_call
		"response.function_call_arguments.delta", // first arg chunk
		"response.function_call_arguments.delta", // second arg chunk
		"response.function_call_arguments.done",
		"response.output_item.done",
		"response.completed",
	}

	if len(events) != len(wantSequence) {
		t.Errorf("event count = %d, want %d; events: %v", len(events), len(wantSequence), eventTypes(events))
	}

	for i, want := range wantSequence {
		if i >= len(events) {
			t.Errorf("missing event[%d]: want %q", i, want)
			continue
		}
		if events[i].Event != want {
			t.Errorf("event[%d] = %q, want %q", i, events[i].Event, want)
		}
	}
}

// ---------------------------------------------------------------------------
// Test 3: output_item.added has type=function_call
// ---------------------------------------------------------------------------

// TestResponsesSSE_ToolCallOutputItemAdded verifies that the output_item.added
// event for a tool call carries type=function_call and status=in_progress.
func TestResponsesSSE_ToolCallOutputItemAdded(t *testing.T) {
	chatHandler := mockToolCallChatHandler(
		"chatcmpl-tc2", "gpt-4o",
		"call_def456", "search",
		[]string{`{"query": "test"}`},
	)
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequestWithTools("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	var itemAddedEvent *sseEvent
	for i := range events {
		if events[i].Event == "response.output_item.added" {
			itemAddedEvent = &events[i]
			break
		}
	}
	if itemAddedEvent == nil {
		t.Fatalf("no response.output_item.added event found; events: %v", eventTypes(events))
	}

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(itemAddedEvent.Data), &payload); err != nil {
		t.Fatalf("output_item.added has invalid JSON: %v", err)
	}

	item, ok := payload["item"].(map[string]interface{})
	if !ok {
		t.Fatalf("output_item.added missing 'item' object; payload: %v", payload)
	}

	if item["type"] != "function_call" {
		t.Errorf("item.type = %v, want function_call", item["type"])
	}
	if item["status"] != "in_progress" {
		t.Errorf("item.status = %v, want in_progress", item["status"])
	}
	if item["name"] == nil || item["name"] == "" {
		t.Errorf("item.name is missing or empty; item: %v", item)
	}
}

// ---------------------------------------------------------------------------
// Test 4: Arguments delta chunks accumulate correctly
// ---------------------------------------------------------------------------

// TestResponsesSSE_ToolCallArgumentsAccumulation verifies that:
//   - Each response.function_call_arguments.delta carries the incremental chunk
//   - The response.function_call_arguments.done carries the full accumulated arguments
//   - The response.completed output[0] has the full arguments
func TestResponsesSSE_ToolCallArgumentsAccumulation(t *testing.T) {
	argChunks := []string{`{"loc`, `ation": `, `"NYC"}`}
	wantFullArgs := `{"location": "NYC"}`

	chatHandler := mockToolCallChatHandler(
		"chatcmpl-tc3", "gpt-4o",
		"call_ghi789", "get_weather",
		argChunks,
	)
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequestWithTools("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	// Collect delta texts
	var accumulated string
	for _, ev := range events {
		if ev.Event != "response.function_call_arguments.delta" {
			continue
		}
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
			t.Errorf("delta event has invalid JSON: %v", err)
			continue
		}
		delta, ok := payload["delta"].(string)
		if !ok {
			t.Errorf("delta event missing string 'delta' field; payload: %v", payload)
			continue
		}
		accumulated += delta
	}

	if accumulated != wantFullArgs {
		t.Errorf("accumulated arguments = %q, want %q", accumulated, wantFullArgs)
	}

	// Check response.function_call_arguments.done carries full args
	var doneEvent *sseEvent
	for i := range events {
		if events[i].Event == "response.function_call_arguments.done" {
			doneEvent = &events[i]
			break
		}
	}
	if doneEvent == nil {
		t.Fatal("no response.function_call_arguments.done event found")
	}

	var donePayload map[string]interface{}
	if err := json.Unmarshal([]byte(doneEvent.Data), &donePayload); err != nil {
		t.Fatalf("arguments.done has invalid JSON: %v", err)
	}

	args, _ := donePayload["arguments"].(string)
	if args != wantFullArgs {
		t.Errorf("arguments.done.arguments = %q, want %q", args, wantFullArgs)
	}
}

// ---------------------------------------------------------------------------
// Test 5: response.completed contains function_call output item
// ---------------------------------------------------------------------------

// TestResponsesSSE_ToolCallCompletedEvent verifies that response.completed
// contains output[0] with type=function_call, name, call_id, and arguments.
func TestResponsesSSE_ToolCallCompletedEvent(t *testing.T) {
	chatHandler := mockToolCallChatHandler(
		"chatcmpl-tc4", "gpt-4o",
		"call_jkl012", "get_weather",
		[]string{`{"location": "Paris"}`},
	)
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequestWithTools("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	var completedEvent *sseEvent
	for i := range events {
		if events[i].Event == "response.completed" {
			completedEvent = &events[i]
			break
		}
	}
	if completedEvent == nil {
		t.Fatal("no response.completed event found")
	}

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(completedEvent.Data), &payload); err != nil {
		t.Fatalf("response.completed has invalid JSON: %v", err)
	}

	resp, ok := payload["response"].(map[string]interface{})
	if !ok {
		t.Fatalf("response.completed missing 'response' object; payload: %v", payload)
	}

	output, ok := resp["output"].([]interface{})
	if !ok || len(output) == 0 {
		t.Fatalf("response.completed 'output' missing or empty; resp: %v", resp)
	}

	firstOutput, ok := output[0].(map[string]interface{})
	if !ok {
		t.Fatalf("output[0] is not an object")
	}

	if firstOutput["type"] != "function_call" {
		t.Errorf("output[0].type = %v, want function_call", firstOutput["type"])
	}
	if firstOutput["name"] == nil || firstOutput["name"] == "" {
		t.Errorf("output[0].name is missing; output[0]: %v", firstOutput)
	}
	if firstOutput["call_id"] == nil || firstOutput["call_id"] == "" {
		t.Errorf("output[0].call_id is missing; output[0]: %v", firstOutput)
	}
	if firstOutput["arguments"] == nil {
		t.Errorf("output[0].arguments is missing; output[0]: %v", firstOutput)
	}
}

// ---------------------------------------------------------------------------
// Test 6: Parallel tool calls (index > 0) rejected with response.error
// ---------------------------------------------------------------------------

// TestResponsesSSE_ParallelToolCallRejected verifies that when the upstream
// stream contains a tool_call with index > 0 (parallel calls), the handler
// emits a response.error event with code=unsupported_streaming_feature and
// does NOT emit response.completed.
func TestResponsesSSE_ParallelToolCallRejected(t *testing.T) {
	chatHandler := mockParallelToolCallChatHandler("chatcmpl-parallel1", "gpt-4o")
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequestWithTools("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (SSE errors are in-band); body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	var errorEvent *sseEvent
	for i := range events {
		if events[i].Event == "response.error" {
			errorEvent = &events[i]
			break
		}
	}
	if errorEvent == nil {
		t.Fatalf("no response.error event found for parallel tool calls; events: %v", eventTypes(events))
	}

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(errorEvent.Data), &payload); err != nil {
		t.Fatalf("response.error has invalid JSON: %v", err)
	}

	// Must carry unsupported_streaming_feature code
	code, _ := payload["code"].(string)
	if code != "unsupported_streaming_feature" {
		// Also check inside error object
		errObj, _ := payload["error"].(map[string]interface{})
		if errObj != nil {
			code, _ = errObj["code"].(string)
		}
	}
	if code != "unsupported_streaming_feature" {
		t.Errorf("response.error code = %q, want unsupported_streaming_feature; payload: %v", code, payload)
	}

	// response.completed must NOT appear
	for _, ev := range events {
		if ev.Event == "response.completed" {
			t.Error("response.completed must not be emitted after parallel tool call rejection")
		}
	}
}

// ---------------------------------------------------------------------------
// Test 7: Existing text stream tests remain unaffected (regression guard)
// ---------------------------------------------------------------------------

// TestResponsesSSE_TextStreamUnchanged verifies that a plain text streaming
// request (no tools) still works correctly after EVO-18 changes.
func TestResponsesSSE_TextStreamUnchanged(t *testing.T) {
	chatHandler := mockStreamingChatHandler(
		"chatcmpl-text1", "gpt-4o",
		[]string{"Hello", " world"},
		"stop",
	)
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequest("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	// Must still have the text streaming sequence
	wantSequence := []string{
		"response.created",
		"response.output_item.added",
		"response.content_part.added",
		"response.output_text.delta",
		"response.output_text.delta",
		"response.content_part.done",
		"response.output_item.done",
		"response.completed",
	}

	if len(events) != len(wantSequence) {
		t.Errorf("event count = %d, want %d; events: %v", len(events), len(wantSequence), eventTypes(events))
	}

	for i, want := range wantSequence {
		if i >= len(events) {
			t.Errorf("missing event[%d]: want %q", i, want)
			continue
		}
		if events[i].Event != want {
			t.Errorf("event[%d] = %q, want %q", i, events[i].Event, want)
		}
	}
}
