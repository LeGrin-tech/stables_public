package handlers

import (
	"encoding/json"
	"strings"
	"testing"
)

// Unit tests for Responses SSE streaming components.
//
// NOTE: The SSE streaming implementation does NOT exist yet.
// All tests in this file are RED — they will fail to compile or fail at
// runtime until the following are implemented:
//
//   - validateResponsesStreamRequest(*responsesRequest) error
//   - convertChatChunkToResponsesEvent(*chatStreamChunk) (*responsesSSEEvent, error)
//   - buildResponseCreatedEvent(id, model string) responsesSSEEvent
//   - buildResponseDoneEvent(id, model, status string) responsesSSEEvent
//   - buildOutputItemAddedEvent(itemIndex int) responsesSSEEvent
//   - buildTextDeltaEvent(itemIndex, contentIndex int, delta string) responsesSSEEvent
//   - buildTextDoneEvent(itemIndex, contentIndex int, text string) responsesSSEEvent
//   - buildResponseErrorEvent(code, message string) responsesSSEEvent
//   - accumulateTextDeltas(chunks []string) string
//   - responsesSSEEvent (struct with Type, Data fields)
//   - chatStreamChunk (struct matching OpenAI streaming chunk format)

// ---------------------------------------------------------------------------
// 1. Unsupported streaming feature validation
// ---------------------------------------------------------------------------

func TestValidateResponsesStreamRequest_ToolsAllowed(t *testing.T) {
	// EVO-18: tools are now allowed for streaming (single tool-call streaming supported).
	req := &responsesRequest{
		Model:  "gpt-4o",
		Stream: true,
		Tools:  []json.RawMessage{json.RawMessage(`{"type":"function","name":"get_weather"}`)},
		Input:  []responsesInputItem{{Type: "message", Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	err := validateResponsesStreamRequest(req)
	if err != nil {
		t.Errorf("expected nil error for streaming + tools (EVO-18 allows this), got: %v", err)
	}
}

func TestValidateResponsesStreamRequest_ToolChoiceAllowed(t *testing.T) {
	// EVO-18: tool_choice is now allowed for streaming.
	req := &responsesRequest{
		Model:      "gpt-4o",
		Stream:     true,
		ToolChoice: json.RawMessage(`"auto"`),
		Input:      []responsesInputItem{{Type: "message", Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	err := validateResponsesStreamRequest(req)
	if err != nil {
		t.Errorf("expected nil error for streaming + tool_choice (EVO-18 allows this), got: %v", err)
	}
}

func TestValidateResponsesStreamRequest_ReasoningRejected(t *testing.T) {
	req := &responsesRequest{
		Model:     "gpt-4o",
		Stream:    true,
		Reasoning: &responsesReasoning{Effort: "high"},
		Input:     []responsesInputItem{{Type: "message", Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	err := validateResponsesStreamRequest(req)
	if err == nil {
		t.Fatal("expected error for streaming + reasoning, got nil")
	}
	if !strings.Contains(err.Error(), "reasoning") {
		t.Errorf("error should mention 'reasoning', got: %v", err)
	}
}

func TestValidateResponsesStreamRequest_ValidRequestPasses(t *testing.T) {
	req := &responsesRequest{
		Model:  "gpt-4o",
		Stream: true,
		Input:  []responsesInputItem{{Type: "message", Role: "user", Content: json.RawMessage(`"hi"`)}},
	}

	err := validateResponsesStreamRequest(req)
	if err != nil {
		t.Errorf("expected nil error for valid streaming request, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// 2. Chat chunk → Responses SSE event conversion
// ---------------------------------------------------------------------------

func TestConvertChatChunkToResponsesEvent_TextDelta(t *testing.T) {
	chunk := &chatStreamChunk{
		ID:    "chatcmpl-abc123",
		Model: "gpt-4o",
		Choices: []chatStreamChoice{{
			Index: 0,
			Delta: chatStreamDelta{
				Role:    "assistant",
				Content: "Hello",
			},
			FinishReason: "",
		}},
	}

	event, err := convertChatChunkToResponsesEvent(chunk)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if event == nil {
		t.Fatal("expected non-nil event")
	}
	if event.Type != "response.output_text.delta" {
		t.Errorf("event type = %q, want %q", event.Type, "response.output_text.delta")
	}

	// Data must be valid JSON containing the delta text
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("event.Data is not valid JSON: %v", err)
	}
	if data["delta"] != "Hello" {
		t.Errorf("data[delta] = %v, want %q", data["delta"], "Hello")
	}
}

func TestConvertChatChunkToResponsesEvent_FinishChunk(t *testing.T) {
	chunk := &chatStreamChunk{
		ID:    "chatcmpl-abc123",
		Model: "gpt-4o",
		Choices: []chatStreamChoice{{
			Index:        0,
			Delta:        chatStreamDelta{},
			FinishReason: "stop",
		}},
	}

	event, err := convertChatChunkToResponsesEvent(chunk)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if event == nil {
		t.Fatal("expected non-nil event for finish chunk")
	}
	if event.Type != "response.output_text.done" {
		t.Errorf("event type = %q, want %q", event.Type, "response.output_text.done")
	}
}

func TestConvertChatChunkToResponsesEvent_EmptyChoices(t *testing.T) {
	chunk := &chatStreamChunk{
		ID:      "chatcmpl-abc123",
		Model:   "gpt-4o",
		Choices: []chatStreamChoice{},
	}

	// Empty choices (e.g. usage-only chunk) should return nil event without error
	event, err := convertChatChunkToResponsesEvent(chunk)
	if err != nil {
		t.Fatalf("unexpected error for empty choices: %v", err)
	}
	if event != nil {
		t.Errorf("expected nil event for empty choices chunk, got type=%q", event.Type)
	}
}

// ---------------------------------------------------------------------------
// 3. Event builder functions — structure validation
// ---------------------------------------------------------------------------

func TestBuildResponseCreatedEvent(t *testing.T) {
	event := buildResponseCreatedEvent("resp_123", "gpt-4o")

	if event.Type != "response.created" {
		t.Errorf("type = %q, want %q", event.Type, "response.created")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	if data["id"] != "resp_123" {
		t.Errorf("data[id] = %v, want %q", data["id"], "resp_123")
	}
	if data["model"] != "gpt-4o" {
		t.Errorf("data[model] = %v, want %q", data["model"], "gpt-4o")
	}
	if data["object"] != "response" {
		t.Errorf("data[object] = %v, want %q", data["object"], "response")
	}
	if data["status"] != "in_progress" {
		t.Errorf("data[status] = %v, want %q", data["status"], "in_progress")
	}
}

func TestBuildResponseDoneEvent(t *testing.T) {
	event := buildResponseDoneEvent("resp_123", "gpt-4o", "completed")

	if event.Type != "response.done" {
		t.Errorf("type = %q, want %q", event.Type, "response.done")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	if data["status"] != "completed" {
		t.Errorf("data[status] = %v, want %q", data["status"], "completed")
	}
}

func TestBuildOutputItemAddedEvent(t *testing.T) {
	event := buildOutputItemAddedEvent(0)

	if event.Type != "response.output_item.added" {
		t.Errorf("type = %q, want %q", event.Type, "response.output_item.added")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	outputIndex, ok := data["output_index"]
	if !ok {
		t.Error("data missing 'output_index'")
	}
	// JSON numbers decode as float64
	if outputIndex.(float64) != 0 {
		t.Errorf("data[output_index] = %v, want 0", outputIndex)
	}
}

func TestBuildTextDeltaEvent(t *testing.T) {
	event := buildTextDeltaEvent(0, 0, "world")

	if event.Type != "response.output_text.delta" {
		t.Errorf("type = %q, want %q", event.Type, "response.output_text.delta")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	if data["delta"] != "world" {
		t.Errorf("data[delta] = %v, want %q", data["delta"], "world")
	}
	if _, ok := data["item_index"]; !ok {
		t.Error("data missing 'item_index'")
	}
	if _, ok := data["content_index"]; !ok {
		t.Error("data missing 'content_index'")
	}
}

func TestBuildTextDoneEvent(t *testing.T) {
	event := buildTextDoneEvent(0, 0, "Hello world")

	if event.Type != "response.output_text.done" {
		t.Errorf("type = %q, want %q", event.Type, "response.output_text.done")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	if data["text"] != "Hello world" {
		t.Errorf("data[text] = %v, want %q", data["text"], "Hello world")
	}
}

func TestBuildResponseErrorEvent(t *testing.T) {
	event := buildResponseErrorEvent("server_error", "upstream timeout")

	if event.Type != "response.error" {
		t.Errorf("type = %q, want %q", event.Type, "response.error")
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(event.Data), &data); err != nil {
		t.Fatalf("Data is not valid JSON: %v", err)
	}
	if data["code"] != "server_error" {
		t.Errorf("data[code] = %v, want %q", data["code"], "server_error")
	}
	if data["message"] != "upstream timeout" {
		t.Errorf("data[message] = %v, want %q", data["message"], "upstream timeout")
	}
}

// ---------------------------------------------------------------------------
// 4. Text delta accumulation
// ---------------------------------------------------------------------------

func TestAccumulateTextDeltas(t *testing.T) {
	tests := []struct {
		name   string
		chunks []string
		want   string
	}{
		{
			name:   "single chunk",
			chunks: []string{"Hello"},
			want:   "Hello",
		},
		{
			name:   "multiple chunks",
			chunks: []string{"Hello", ", ", "world", "!"},
			want:   "Hello, world!",
		},
		{
			name:   "empty chunks ignored",
			chunks: []string{"foo", "", "bar"},
			want:   "foobar",
		},
		{
			name:   "all empty",
			chunks: []string{"", ""},
			want:   "",
		},
		{
			name:   "nil slice",
			chunks: nil,
			want:   "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := accumulateTextDeltas(tc.chunks)
			if got != tc.want {
				t.Errorf("accumulateTextDeltas(%v) = %q, want %q", tc.chunks, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 5. SSE event wire format
// ---------------------------------------------------------------------------

func TestResponsesSSEEvent_WireFormat(t *testing.T) {
	// SSE events must serialize as "event: <type>\ndata: <json>\n\n"
	event := responsesSSEEvent{
		Type: "response.output_text.delta",
		Data: `{"delta":"hi","item_index":0,"content_index":0}`,
	}

	wire := event.Format()

	if !strings.HasPrefix(wire, "event: response.output_text.delta\n") {
		t.Errorf("wire format missing event line, got: %q", wire)
	}
	if !strings.Contains(wire, "data: ") {
		t.Errorf("wire format missing data line, got: %q", wire)
	}
	if !strings.HasSuffix(wire, "\n\n") {
		t.Errorf("wire format must end with double newline, got: %q", wire)
	}
}

func TestResponsesSSEEvent_DataIsValidJSON(t *testing.T) {
	// All event builders must produce valid JSON in Data
	builders := []struct {
		name  string
		event responsesSSEEvent
	}{
		{"created", buildResponseCreatedEvent("resp_1", "gpt-4o")},
		{"done", buildResponseDoneEvent("resp_1", "gpt-4o", "completed")},
		{"item_added", buildOutputItemAddedEvent(0)},
		{"text_delta", buildTextDeltaEvent(0, 0, "hello")},
		{"text_done", buildTextDoneEvent(0, 0, "hello world")},
		{"error", buildResponseErrorEvent("bad_request", "invalid input")},
	}

	for _, b := range builders {
		t.Run(b.name, func(t *testing.T) {
			var v interface{}
			if err := json.Unmarshal([]byte(b.event.Data), &v); err != nil {
				t.Errorf("event %q Data is not valid JSON: %v\nData: %s", b.name, err, b.event.Data)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 6. chatStreamChunk type — structural sanity
// ---------------------------------------------------------------------------

func TestChatStreamChunk_Unmarshal(t *testing.T) {
	// Verify chatStreamChunk can parse a real OpenAI streaming chunk
	raw := `{
		"id": "chatcmpl-abc",
		"object": "chat.completion.chunk",
		"model": "gpt-4o",
		"choices": [{
			"index": 0,
			"delta": {"role": "assistant", "content": "Hi"},
			"finish_reason": null
		}]
	}`

	var chunk chatStreamChunk
	if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
		t.Fatalf("failed to unmarshal chatStreamChunk: %v", err)
	}
	if chunk.ID != "chatcmpl-abc" {
		t.Errorf("ID = %q, want %q", chunk.ID, "chatcmpl-abc")
	}
	if len(chunk.Choices) != 1 {
		t.Fatalf("expected 1 choice, got %d", len(chunk.Choices))
	}
	if chunk.Choices[0].Delta.Content != "Hi" {
		t.Errorf("delta content = %q, want %q", chunk.Choices[0].Delta.Content, "Hi")
	}
}

// ---------------------------------------------------------------------------
// 7. Usage propagation — Gemini finding #2 regression guard
// ---------------------------------------------------------------------------

// TestChatStreamChunk_UnmarshalUsage verifies that a usage-only chunk (the final
// chunk sent when stream_options.include_usage=true) is parsed correctly.
func TestChatStreamChunk_UnmarshalUsage(t *testing.T) {
	raw := `{
		"id": "chatcmpl-abc",
		"object": "chat.completion.chunk",
		"model": "gpt-4o",
		"choices": [],
		"usage": {"prompt_tokens": 12, "completion_tokens": 7, "total_tokens": 19}
	}`

	var chunk chatStreamChunk
	if err := json.Unmarshal([]byte(raw), &chunk); err != nil {
		t.Fatalf("failed to unmarshal usage chunk: %v", err)
	}
	if chunk.Usage == nil {
		t.Fatal("expected Usage to be non-nil for usage chunk")
	}
	if chunk.Usage.PromptTokens != 12 {
		t.Errorf("PromptTokens = %d, want 12", chunk.Usage.PromptTokens)
	}
	if chunk.Usage.CompletionTokens != 7 {
		t.Errorf("CompletionTokens = %d, want 7", chunk.Usage.CompletionTokens)
	}
}

// TestBuildResponseCompletedEventFullWithUsage_PopulatesTokens verifies that
// when usage is provided, the completed event carries non-zero token counts.
func TestBuildResponseCompletedEventFullWithUsage_PopulatesTokens(t *testing.T) {
	usage := &chatUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}
	ev := buildResponseCompletedEventFullWithUsage("resp_1", "gpt-4o", "item_1", "hello", usage)

	var payload struct {
		Response struct {
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Response.Usage.InputTokens != 10 {
		t.Errorf("input_tokens = %d, want 10", payload.Response.Usage.InputTokens)
	}
	if payload.Response.Usage.OutputTokens != 5 {
		t.Errorf("output_tokens = %d, want 5", payload.Response.Usage.OutputTokens)
	}
}

// TestBuildResponseCompletedEventFullWithUsage_NilUsage verifies that nil usage
// produces zeroed counts (field is always present, never absent).
func TestBuildResponseCompletedEventFullWithUsage_NilUsage(t *testing.T) {
	ev := buildResponseCompletedEventFullWithUsage("resp_1", "gpt-4o", "item_1", "hello", nil)

	var payload struct {
		Response struct {
			Usage *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Response.Usage == nil {
		t.Error("usage must be present even when nil (zeroed counts)")
	}
}

// TestBuildResponseCompletedEventWithFunctionCallAndUsage_PopulatesTokens verifies
// that tool-call completed events also carry usage.
func TestBuildResponseCompletedEventWithFunctionCallAndUsage_PopulatesTokens(t *testing.T) {
	usage := &chatUsage{PromptTokens: 20, CompletionTokens: 8, TotalTokens: 28}
	ev := buildResponseCompletedEventWithFunctionCallAndUsage(
		"resp_1", "gpt-4o", "item_1", "get_weather", "call_abc", `{"city":"NYC"}`, usage,
	)

	var payload struct {
		Response struct {
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Response.Usage.InputTokens != 20 {
		t.Errorf("input_tokens = %d, want 20", payload.Response.Usage.InputTokens)
	}
	if payload.Response.Usage.OutputTokens != 8 {
		t.Errorf("output_tokens = %d, want 8", payload.Response.Usage.OutputTokens)
	}
}
