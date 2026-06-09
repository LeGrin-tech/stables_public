package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestTranslateCodexSSE_HappyPath(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_text.delta
data: {"delta":"Hello"}

event: response.output_text.delta
data: {"delta":" World"}

event: response.completed
data: {"response":{"id":"resp-1","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	if len(chunks) == 0 {
		t.Fatal("expected at least one chunk")
	}
	// First chunk should have role in choices[0].delta
	first := chunks[0]
	choices, ok := first["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatalf("expected choices, got: %v", first)
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatalf("expected choice map, got: %v", choices[0])
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected delta in choice, got: %v", choice)
	}
	if delta["role"] != "assistant" {
		t.Errorf("first chunk should have role=assistant, got delta: %v", delta)
	}
}

func TestTranslateCodexSSE_ToolCalls(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"function_call","call_id":"call-1","name":"get_weather","status":"in_progress"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":"{\"city\":"}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":"\"NYC\"}"}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	if len(chunks) < 3 {
		t.Fatalf("expected at least 3 chunks, got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_EmptyDelta(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_text.delta
data: {"delta":""}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Empty delta should not produce a chunk
	if len(chunks) < 2 { // role chunk + done
		t.Errorf("expected at least 2 chunks (role + done), got %d: %v", len(chunks), chunks)
	}
}

func TestTranslateCodexSSE_MalformedJSON(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_text.delta
data: not-valid-json

event: response.output_text.delta
data: {"delta":"Hello"}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	found := false
	for _, c := range chunks {
		if choices, ok := c["choices"].([]interface{}); ok && len(choices) > 0 {
			if choice, ok := choices[0].(map[string]interface{}); ok {
				if delta, ok := choice["delta"].(map[string]interface{}); ok {
					if content, ok := delta["content"].(string); ok && content == "Hello" {
						found = true
					}
				}
			}
		}
	}
	if !found {
		t.Error("expected valid delta after malformed JSON was skipped")
	}
}

func TestTranslateCodexSSE_OutputItemAdded_InvalidType(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"text","status":"in_progress"}}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Should only get role chunk + done (no tool call chunk)
	if len(chunks) != 2 {
		t.Errorf("expected 2 chunks for non-function_call type, got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_OutputItemAdded_MissingCallID(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"function_call","name":"get_weather"}}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Should produce role + tool call chunk (falls back to id)
	if len(chunks) < 3 {
		t.Errorf("expected at least 3 chunks, got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_FunctionCallArgsDelta_EmptyDelta(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"function_call","call_id":"call-1","name":"get_weather"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":""}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Empty delta should not produce extra chunk
	if len(chunks) != 3 { // role + tool call added + done
		t.Errorf("expected 3 chunks (empty delta skipped), got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_FunctionCallArgsDelta_UnknownItemID(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"function_call","call_id":"call-1","name":"get_weather"}}

event: response.function_call_arguments.delta
data: {"item_id":"unknown-item","delta":"arg"}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Unknown item_id falls back to nextIdx-1
	if len(chunks) < 4 {
		t.Errorf("expected at least 4 chunks, got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_ResponseCompleted_NoUsage(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Should have role chunk + completion chunk + done
	if len(chunks) < 2 {
		t.Errorf("expected at least 2 chunks, got %d: %v", len(chunks), chunks)
	}
}

func TestTranslateCodexSSE_ResponseCompleted_WithUsage(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.completed
data: {"response":{"id":"resp-1","usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	found := false
	for _, c := range chunks {
		if usage, ok := c["usage"].(map[string]interface{}); ok {
			found = true
			if usage["prompt_tokens"] != float64(10) {
				t.Errorf("expected prompt_tokens=10, got %v", usage["prompt_tokens"])
			}
			if usage["completion_tokens"] != float64(5) {
				t.Errorf("expected completion_tokens=5, got %v", usage["completion_tokens"])
			}
		}
	}
	if !found {
		t.Error("expected a completion chunk with usage")
	}
}

func TestTranslateCodexSSE_ResponseCompleted_WithToolCalls(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: response.output_item.added
data: {"item":{"id":"item-1","type":"function_call","call_id":"call-1","name":"get_weather"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-1","delta":"{}"}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	// Find the completion chunk and check finish_reason
	found := false
	for _, c := range chunks {
		if choices, ok := c["choices"].([]interface{}); ok && len(choices) > 0 {
			if choice, ok := choices[0].(map[string]interface{}); ok {
				if fr, ok := choice["finish_reason"].(string); ok && fr == "tool_calls" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Error("expected finish_reason=tool_calls when tool calls present")
	}
}

func TestBuildDeltaChunk_NilDelta(t *testing.T) {
	chunk := buildDeltaChunk("gpt-4", "chatcmpl-test", nil, nil)
	// delta is nested inside choices[0]
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatal("expected choices")
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatal("expected choice map")
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		t.Fatal("expected delta to be map[string]interface{}")
	}
	if delta == nil {
		t.Error("expected non-nil delta map")
	}
}

func TestBuildDeltaChunk_WithToolCalls(t *testing.T) {
	tc := []interface{}{
		map[string]interface{}{
			"index": 0,
			"function": map[string]interface{}{
				"name":      "test",
				"arguments": "",
			},
		},
	}
	chunk := buildDeltaChunk("gpt-4", "chatcmpl-test", nil, tc)
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatal("expected choices")
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatal("expected choice map")
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		t.Fatal("expected delta to be map[string]interface{}")
	}
	tcResult, ok := delta["tool_calls"]
	if !ok {
		t.Fatal("expected tool_calls in delta")
	}
	tcSlice, ok := tcResult.([]interface{})
	if !ok {
		t.Fatal("expected tool_calls to be []interface{}")
	}
	if len(tcSlice) != 1 {
		t.Errorf("expected 1 tool call, got %d", len(tcSlice))
	}
}

func TestTranslateCodexSSE_UnknownEvent(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-1"}}

event: unknown.event
data: {"some":"data"}

event: response.completed
data: {"response":{"id":"resp-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	chunks := parseSSEChunks(out.String())
	if len(chunks) != 2 { // role + done
		t.Errorf("expected 2 chunks (unknown event skipped), got %d", len(chunks))
	}
}

func TestTranslateCodexSSE_ScannerError(t *testing.T) {
	// Test that scanner errors are propagated
	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte("line\n"))
		pw.CloseWithError(io.ErrUnexpectedEOF)
	}()

	var out strings.Builder
	err := translateCodexSSE(pr, &out, "gpt-4")
	if err != io.ErrUnexpectedEOF {
		t.Errorf("expected io.ErrUnexpectedEOF, got: %v", err)
	}
}

// parseSSEChunks parses SSE output for testing verification.
func parseSSEChunks(sseOutput string) []map[string]interface{} {
	var chunks []map[string]interface{}
	scanner := bufio.NewScanner(strings.NewReader(sseOutput))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") && !strings.HasPrefix(line, "data: [DONE]") {
			data := strings.TrimSpace(line[6:])
			var chunk map[string]interface{}
			if json.Unmarshal([]byte(data), &chunk) == nil {
				chunks = append(chunks, chunk)
			}
		}
	}
	return chunks
}

// ============================================================================
// E2E TESTS (Step 14) — No mocks, io.Pipe for streaming
// These tests verify the full contract of tool-call streaming.
// ============================================================================

// TestCodexStream_ToolCall_SingleToolCall_FullContract verifies that a single
// tool-call produces the exact OpenAI SSE chunk sequence:
//  1. role chunk (assistant)
//  2. tool_call chunk with index=0, id, type="function", name
//  3. arguments delta chunk(s) — must NOT have id/type (OpenAI spec)
//  4. completion chunk with finish_reason="tool_calls"
//
// RED contract: ALL chunks in a stream MUST share the same `id` field
// (OpenAI spec §streaming). The current implementation generates a new
// time.Now().UnixNano() id per chunk and uses the Codex response id for the
// completion chunk — this violates the contract.
func TestCodexStream_ToolCall_SingleToolCall_FullContract(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-e2e-1"}}

event: response.output_item.added
data: {"item":{"id":"item-e2e-1","type":"function_call","call_id":"call-e2e-1","name":"search","status":"in_progress"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-e2e-1","delta":"{\"q\":"}

event: response.function_call_arguments.delta
data: {"item_id":"item-e2e-1","delta":"\"golang\"}"}

event: response.completed
data: {"response":{"id":"resp-e2e-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	// ── 1. First chunk MUST be the role sentinel ──────────────────────────────
	if len(chunks) < 1 {
		t.Fatal("expected at least 1 chunk")
	}
	roleChunk := chunks[0]
	roleDelta := mustGetDelta(t, roleChunk, "chunks[0]")
	if roleDelta["role"] != "assistant" {
		t.Errorf("[E2E-1] chunks[0].delta.role: want 'assistant', got %v", roleDelta["role"])
	}
	if _, hasContent := roleDelta["content"]; hasContent {
		t.Errorf("[E2E-1] chunks[0].delta must not have 'content' in role chunk")
	}

	// ── 2. Second chunk MUST be the tool_call header ──────────────────────────
	if len(chunks) < 2 {
		t.Fatal("expected at least 2 chunks")
	}
	tcHeaderChunk := chunks[1]
	tcHeaderDelta := mustGetDelta(t, tcHeaderChunk, "chunks[1]")
	tcList, ok := tcHeaderDelta["tool_calls"].([]interface{})
	if !ok || len(tcList) == 0 {
		t.Fatalf("[E2E-1] chunks[1].delta.tool_calls missing or empty, delta=%v", tcHeaderDelta)
	}
	tc0 := tcList[0].(map[string]interface{})
	if tc0["index"] != float64(0) {
		t.Errorf("[E2E-1] tool_calls[0].index: want 0, got %v", tc0["index"])
	}
	if tc0["id"] != "call-e2e-1" {
		t.Errorf("[E2E-1] tool_calls[0].id: want 'call-e2e-1', got %v", tc0["id"])
	}
	if tc0["type"] != "function" {
		t.Errorf("[E2E-1] tool_calls[0].type: want 'function', got %v", tc0["type"])
	}
	fn0, ok := tc0["function"].(map[string]interface{})
	if !ok {
		t.Fatalf("[E2E-1] tool_calls[0].function missing, tc0=%v", tc0)
	}
	if fn0["name"] != "search" {
		t.Errorf("[E2E-1] tool_calls[0].function.name: want 'search', got %v", fn0["name"])
	}

	// ── 3. Argument delta chunks MUST carry only index + function.arguments ───
	// Per OpenAI spec: arg delta chunks must NOT repeat id/type fields.
	if len(chunks) < 4 {
		t.Fatalf("[E2E-1] expected at least 4 chunks (role+header+2 arg deltas), got %d", len(chunks))
	}
	for i, argChunkIdx := range []int{2, 3} {
		argDelta := mustGetDelta(t, chunks[argChunkIdx], fmt.Sprintf("chunks[%d]", argChunkIdx))
		argTCList, ok := argDelta["tool_calls"].([]interface{})
		if !ok || len(argTCList) == 0 {
			t.Fatalf("[E2E-1] chunks[%d].delta.tool_calls missing", argChunkIdx)
		}
		argTC := argTCList[0].(map[string]interface{})
		if argTC["index"] != float64(0) {
			t.Errorf("[E2E-1] arg delta %d: tool_calls[0].index want 0, got %v", i, argTC["index"])
		}
		// Arg delta chunks must NOT have id or type (OpenAI streaming spec)
		if _, hasID := argTC["id"]; hasID {
			t.Errorf("[E2E-1] arg delta %d: tool_calls[0] must not have 'id' field (only header chunk carries it)", i)
		}
		if _, hasType := argTC["type"]; hasType {
			t.Errorf("[E2E-1] arg delta %d: tool_calls[0] must not have 'type' field (only header chunk carries it)", i)
		}
		argFn, ok := argTC["function"].(map[string]interface{})
		if !ok {
			t.Fatalf("[E2E-1] arg delta %d: function missing", i)
		}
		if _, hasArgs := argFn["arguments"]; !hasArgs {
			t.Errorf("[E2E-1] arg delta %d: function.arguments missing", i)
		}
		// Arg delta function must NOT repeat name (only header chunk carries it)
		if _, hasName := argFn["name"]; hasName {
			t.Errorf("[E2E-1] arg delta %d: function must not have 'name' field (only header chunk carries it)", i)
		}
	}

	// ── 4. Last data chunk MUST have finish_reason="tool_calls" ──────────────
	lastChunk := chunks[len(chunks)-1]
	lastChoice := mustGetChoice(t, lastChunk, "last chunk")
	if lastChoice["finish_reason"] != "tool_calls" {
		t.Errorf("[E2E-1] last chunk finish_reason: want 'tool_calls', got %v", lastChoice["finish_reason"])
	}

	// ── 5. ALL chunks MUST share the same `id` (OpenAI streaming spec) ────────
	// The current implementation generates a new id per chunk — this FAILS.
	firstID, _ := chunks[0]["id"].(string)
	if firstID == "" {
		t.Fatal("[E2E-1] chunks[0].id is empty")
	}
	for i, c := range chunks {
		chunkID, _ := c["id"].(string)
		if chunkID != firstID {
			t.Errorf("[E2E-1] chunk[%d].id: want %q (same as chunk[0]), got %q — all chunks in a stream must share the same id", i, firstID, chunkID)
		}
	}
}

// TestCodexStream_ToolCall_ParallelToolCalls_IndexIsolation verifies that two
// parallel tool calls receive index=0 and index=1 respectively, and that
// argument deltas route to the correct index.
//
// RED contract: ALL chunks in a stream MUST share the same `id`. Also verifies
// that arg delta chunks for item-B carry index=1, not the nextIdx-1 fallback.
func TestCodexStream_ToolCall_ParallelToolCalls_IndexIsolation(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-e2e-2"}}

event: response.output_item.added
data: {"item":{"id":"item-A","type":"function_call","call_id":"call-A","name":"tool_alpha","status":"in_progress"}}

event: response.output_item.added
data: {"item":{"id":"item-B","type":"function_call","call_id":"call-B","name":"tool_beta","status":"in_progress"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-A","delta":"{\"x\":1}"}

event: response.function_call_arguments.delta
data: {"item_id":"item-B","delta":"{\"y\":2}"}

event: response.completed
data: {"response":{"id":"resp-e2e-2"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	// Find the two tool_call header chunks and verify index assignment
	var headerIndexes []float64
	for _, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		tcList, ok := d["tool_calls"].([]interface{})
		if !ok || len(tcList) == 0 {
			continue
		}
		tc := tcList[0].(map[string]interface{})
		// Header chunks have "id" and "type" fields
		if _, hasID := tc["id"]; hasID {
			idx, _ := tc["index"].(float64)
			headerIndexes = append(headerIndexes, idx)
		}
	}

	if len(headerIndexes) != 2 {
		t.Fatalf("[E2E-2] expected 2 tool_call header chunks, got %d", len(headerIndexes))
	}
	if headerIndexes[0] != 0 {
		t.Errorf("[E2E-2] first tool_call header index: want 0, got %v", headerIndexes[0])
	}
	if headerIndexes[1] != 1 {
		t.Errorf("[E2E-2] second tool_call header index: want 1, got %v", headerIndexes[1])
	}

	// Find argument delta chunks and verify they route to correct indexes
	var argIndexes []float64
	for _, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		tcList, ok := d["tool_calls"].([]interface{})
		if !ok || len(tcList) == 0 {
			continue
		}
		tc := tcList[0].(map[string]interface{})
		// Arg delta chunks have function.arguments but no "id"/"type"
		if _, hasID := tc["id"]; hasID {
			continue
		}
		fn, ok := tc["function"].(map[string]interface{})
		if !ok {
			continue
		}
		if _, hasArgs := fn["arguments"]; hasArgs {
			idx, _ := tc["index"].(float64)
			argIndexes = append(argIndexes, idx)
		}
	}

	if len(argIndexes) != 2 {
		t.Fatalf("[E2E-2] expected 2 argument delta chunks, got %d", len(argIndexes))
	}
	// item-A → index 0, item-B → index 1
	if argIndexes[0] != 0 {
		t.Errorf("[E2E-2] item-A arg delta index: want 0, got %v", argIndexes[0])
	}
	if argIndexes[1] != 1 {
		t.Errorf("[E2E-2] item-B arg delta index: want 1, got %v", argIndexes[1])
	}

	// ── ALL chunks MUST share the same `id` (OpenAI streaming spec) ───────────
	firstID, _ := chunks[0]["id"].(string)
	if firstID == "" {
		t.Fatal("[E2E-2] chunks[0].id is empty")
	}
	for i, c := range chunks {
		chunkID, _ := c["id"].(string)
		if chunkID != firstID {
			t.Errorf("[E2E-2] chunk[%d].id: want %q (same as chunk[0]), got %q — all chunks in a stream must share the same id", i, firstID, chunkID)
		}
	}
}

// ============================================================================
// INTEGRATION TESTS (Step 15) — Service interaction, no mocks
// ============================================================================

// TestCallIDFallback_WhenMissing verifies that when a function_call item has
// no call_id field, the item's own id is used as the tool_call id.
//
// RED contract: The fallback id must be "item-fallback". Additionally, the
// chunk stream must share a consistent id across all chunks (OpenAI spec).
func TestCallIDFallback_WhenMissing(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-fb-1"}}

event: response.output_item.added
data: {"item":{"id":"item-fallback","type":"function_call","name":"do_thing"}}

event: response.completed
data: {"response":{"id":"resp-fb-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	var foundID string
	for _, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		tcList, ok := d["tool_calls"].([]interface{})
		if !ok || len(tcList) == 0 {
			continue
		}
		tc := tcList[0].(map[string]interface{})
		if id, ok := tc["id"].(string); ok && id != "" {
			foundID = id
			break
		}
	}

	if foundID != "item-fallback" {
		t.Errorf("[INT-1] call_id fallback: want 'item-fallback', got %q", foundID)
	}

	// RED: All chunks must share the same stream id
	firstID, _ := chunks[0]["id"].(string)
	for i, c := range chunks {
		chunkID, _ := c["id"].(string)
		if chunkID != firstID {
			t.Errorf("[INT-1] chunk[%d].id: want %q, got %q — all chunks must share the same id", i, firstID, chunkID)
		}
	}
}

// TestUnknownItemID_NoCorruption verifies that an argument delta referencing
// an unknown item_id does not corrupt the chunk stream — it should fall back
// to nextIdx-1 and still produce a valid chunk.
//
// RED: Asserts the fallback chunk has index=0 (the only registered tool call).
func TestUnknownItemID_NoCorruption(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-unk-1"}}

event: response.output_item.added
data: {"item":{"id":"item-known","type":"function_call","call_id":"call-known","name":"known_tool"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-UNKNOWN-XYZ","delta":"{\"a\":1}"}

event: response.completed
data: {"response":{"id":"resp-unk-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	// The unknown-item delta should still produce a chunk (fallback to idx 0)
	// and must NOT panic or produce malformed output
	var argDeltaChunks []map[string]interface{}
	for _, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		tcList, ok := d["tool_calls"].([]interface{})
		if !ok || len(tcList) == 0 {
			continue
		}
		tc := tcList[0].(map[string]interface{})
		fn, ok := tc["function"].(map[string]interface{})
		if !ok {
			continue
		}
		if args, ok := fn["arguments"].(string); ok && args != "" {
			argDeltaChunks = append(argDeltaChunks, c)
		}
	}

	if len(argDeltaChunks) != 1 {
		t.Fatalf("[INT-2] expected exactly 1 arg delta chunk (fallback), got %d", len(argDeltaChunks))
	}

	// Verify the fallback index is 0 (nextIdx-1 = 1-1 = 0)
	d := mustGetDelta(t, argDeltaChunks[0], "fallback arg delta")
	tcList := d["tool_calls"].([]interface{})
	tc := tcList[0].(map[string]interface{})
	if tc["index"] != float64(0) {
		t.Errorf("[INT-2] fallback arg delta index: want 0, got %v", tc["index"])
	}
}

// TestEmptyDelta_Skipped verifies that empty string argument deltas do not
// produce extra SSE chunks. Only the role + tool_call header + completion
// should be emitted.
//
// RED: Asserts exact chunk count = 3 (role + header + done).
func TestEmptyDelta_Skipped(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-empty-1"}}

event: response.output_item.added
data: {"item":{"id":"item-e1","type":"function_call","call_id":"call-e1","name":"noop"}}

event: response.function_call_arguments.delta
data: {"item_id":"item-e1","delta":""}

event: response.function_call_arguments.delta
data: {"item_id":"item-e1","delta":""}

event: response.completed
data: {"response":{"id":"resp-empty-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	// Expect exactly: role chunk + tool_call header chunk + completion chunk
	// The two empty deltas must be skipped entirely.
	const wantChunks = 3
	if len(chunks) != wantChunks {
		t.Errorf("[INT-3] empty deltas skipped: want %d chunks, got %d (chunks=%v)", wantChunks, len(chunks), chunks)
	}
}

// ============================================================================
// UNIT TESTS (Step 16) — Individual component contracts
// ============================================================================

// TestBuildDeltaChunk_ToolCall_Shape verifies the exact nesting of tool_calls
// inside choices[0].delta.tool_calls, and that each tool_call has the required
// fields: index (int), id (string), type ("function"), function{name,arguments}.
//
// RED contract: The chunk `id` field must start with "chatcmpl-" (OpenAI spec).
// Also verifies that buildDeltaChunk does NOT mutate the passed-in delta map.
func TestBuildDeltaChunk_ToolCall_Shape(t *testing.T) {
	tc := map[string]interface{}{
		"index": 0,
		"id":    "call-shape-1",
		"type":  "function",
		"function": map[string]interface{}{
			"name":      "my_func",
			"arguments": "",
		},
	}

	chunk := buildDeltaChunk("codex-mini", "chatcmpl-test", nil, []interface{}{tc})

	// ── Top-level fields ──────────────────────────────────────────────────────
	if chunk["object"] != "chat.completion.chunk" {
		t.Errorf("[UNIT-1] object: want 'chat.completion.chunk', got %v", chunk["object"])
	}
	if chunk["model"] != "codex-mini" {
		t.Errorf("[UNIT-1] model: want 'codex-mini', got %v", chunk["model"])
	}

	// ── choices[0].delta.tool_calls ───────────────────────────────────────────
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatal("[UNIT-1] choices missing or empty")
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatal("[UNIT-1] choices[0] not a map")
	}
	if choice["index"] != 0 {
		t.Errorf("[UNIT-1] choices[0].index: want 0, got %v", choice["index"])
	}
	if choice["finish_reason"] != nil {
		t.Errorf("[UNIT-1] choices[0].finish_reason: want nil, got %v", choice["finish_reason"])
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		t.Fatal("[UNIT-1] choices[0].delta not a map")
	}
	tcList, ok := delta["tool_calls"].([]interface{})
	if !ok || len(tcList) == 0 {
		t.Fatal("[UNIT-1] delta.tool_calls missing or empty")
	}
	tcMap, ok := tcList[0].(map[string]interface{})
	if !ok {
		t.Fatal("[UNIT-1] tool_calls[0] not a map")
	}

	// Required fields on the tool_call object
	if tcMap["index"] != 0 {
		t.Errorf("[UNIT-1] tool_calls[0].index: want 0, got %v", tcMap["index"])
	}
	if tcMap["id"] != "call-shape-1" {
		t.Errorf("[UNIT-1] tool_calls[0].id: want 'call-shape-1', got %v", tcMap["id"])
	}
	if tcMap["type"] != "function" {
		t.Errorf("[UNIT-1] tool_calls[0].type: want 'function', got %v", tcMap["type"])
	}
	fn, ok := tcMap["function"].(map[string]interface{})
	if !ok {
		t.Fatal("[UNIT-1] tool_calls[0].function not a map")
	}
	if fn["name"] != "my_func" {
		t.Errorf("[UNIT-1] function.name: want 'my_func', got %v", fn["name"])
	}
	if _, hasArgs := fn["arguments"]; !hasArgs {
		t.Error("[UNIT-1] function.arguments field missing")
	}

	// ── Verify JSON round-trip preserves shape ────────────────────────────────
	raw, err := json.Marshal(chunk)
	if err != nil {
		t.Fatalf("[UNIT-1] json.Marshal failed: %v", err)
	}
	var roundTrip map[string]interface{}
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("[UNIT-1] json.Unmarshal failed: %v", err)
	}
	// Re-navigate to tool_calls[0].type after round-trip
	rtChoices := roundTrip["choices"].([]interface{})
	rtDelta := rtChoices[0].(map[string]interface{})["delta"].(map[string]interface{})
	rtTCList := rtDelta["tool_calls"].([]interface{})
	rtTC := rtTCList[0].(map[string]interface{})
	if rtTC["type"] != "function" {
		t.Errorf("[UNIT-1] round-trip tool_calls[0].type: want 'function', got %v", rtTC["type"])
	}

	// ── id field MUST start with "chatcmpl-" (OpenAI spec) ───────────────────
	// RED: buildDeltaChunk uses fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	// which satisfies this, but the completion chunk in emitOpenAIChunks uses
	// the Codex response id directly — this unit test verifies buildDeltaChunk
	// itself is correct.
	chunkID, _ := chunk["id"].(string)
	if !strings.HasPrefix(chunkID, "chatcmpl-") {
		t.Errorf("[UNIT-1] chunk.id must start with 'chatcmpl-', got %q", chunkID)
	}

	// ── buildDeltaChunk must NOT mutate the caller's delta map ────────────────
	// RED: if buildDeltaChunk modifies the passed delta in-place, subsequent
	// calls with the same map would accumulate tool_calls.
	callerDelta := map[string]interface{}{"role": "assistant"}
	_ = buildDeltaChunk("codex-mini", "chatcmpl-test", callerDelta, nil)
	_ = buildDeltaChunk("codex-mini", "chatcmpl-test", callerDelta, []interface{}{tc})
	if _, hasTCInCaller := callerDelta["tool_calls"]; hasTCInCaller {
		t.Error("[UNIT-1] buildDeltaChunk must not mutate the caller's delta map — tool_calls leaked into caller delta")
	}
}

// TestEmitOpenAIChunks_RoleSentinelOnce verifies that the role="assistant"
// chunk is emitted exactly once, regardless of how many events are processed.
// Subsequent events (output_text.delta, output_item.added) must NOT re-emit
// the role chunk.
//
// RED: Counts role chunks — if sentRole pointer logic is broken, multiple
// role chunks would appear.
func TestEmitOpenAIChunks_RoleSentinelOnce(t *testing.T) {
	input := `event: response.created
data: {"response":{"id":"resp-role-1"}}

event: response.output_text.delta
data: {"delta":"Hello"}

event: response.output_item.added
data: {"item":{"id":"item-r1","type":"function_call","call_id":"call-r1","name":"fn"}}

event: response.output_text.delta
data: {"delta":" World"}

event: response.completed
data: {"response":{"id":"resp-role-1"}}

`

	pr, pw := io.Pipe()
	go func() {
		pw.Write([]byte(input))
		pw.Close()
	}()

	var out strings.Builder
	if err := translateCodexSSE(pr, &out, "codex-mini"); err != nil {
		t.Fatalf("translateCodexSSE error: %v", err)
	}

	chunks := parseSSEChunks(out.String())

	// Count chunks that have delta.role = "assistant"
	roleChunkCount := 0
	for i, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		if d["role"] == "assistant" {
			roleChunkCount++
			if roleChunkCount > 1 {
				t.Errorf("[UNIT-2] role sentinel emitted more than once (found at chunk index %d)", i)
			}
		}
	}

	if roleChunkCount == 0 {
		t.Error("[UNIT-2] role sentinel never emitted — expected exactly 1 role chunk")
	}
	if roleChunkCount != 1 {
		t.Errorf("[UNIT-2] role sentinel count: want 1, got %d", roleChunkCount)
	}

	// Verify that content chunks do NOT carry role
	for i, c := range chunks {
		d := mustGetDeltaNoFail(c)
		if d == nil {
			continue
		}
		if _, hasContent := d["content"]; hasContent {
			if d["role"] != nil {
				t.Errorf("[UNIT-2] content chunk at index %d must not have role, got delta=%v", i, d)
			}
		}
	}
}

// ============================================================================
// Test helpers (new)
// ============================================================================

// mustGetDelta extracts choices[0].delta from a chunk, failing the test if absent.
func mustGetDelta(t *testing.T, chunk map[string]interface{}, label string) map[string]interface{} {
	t.Helper()
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatalf("%s: choices missing or empty", label)
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatalf("%s: choices[0] not a map", label)
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		t.Fatalf("%s: delta not a map", label)
	}
	return delta
}

// mustGetChoice extracts choices[0] from a chunk, failing the test if absent.
func mustGetChoice(t *testing.T, chunk map[string]interface{}, label string) map[string]interface{} {
	t.Helper()
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		t.Fatalf("%s: choices missing or empty", label)
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		t.Fatalf("%s: choices[0] not a map", label)
	}
	return choice
}

// mustGetDeltaNoFail extracts choices[0].delta without failing the test.
// Returns nil if the chunk doesn't have the expected structure.
func mustGetDeltaNoFail(chunk map[string]interface{}) map[string]interface{} {
	choices, ok := chunk["choices"].([]interface{})
	if !ok || len(choices) == 0 {
		return nil
	}
	choice, ok := choices[0].(map[string]interface{})
	if !ok {
		return nil
	}
	delta, ok := choice["delta"].(map[string]interface{})
	if !ok {
		return nil
	}
	return delta
}
