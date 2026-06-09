package handlers

// Integration tests for Responses SSE conversion pipeline.
//
// RED phase: these tests MUST FAIL until streaming is implemented.
// Current state: stream:true returns 501 Not Implemented.
//
// Expected event sequence (Responses API spec):
//   response.created
//   response.output_item.added
//   response.content_part.added
//   response.output_text.delta  (one per upstream chunk)
//   response.content_part.done
//   response.output_item.done
//   response.completed
//
// Key invariants:
//   - Content-Type: text/event-stream
//   - No [DONE] marker (that's Chat Completions, not Responses API)
//   - response.id stable across all events
//   - item id stable across all events
//   - Accumulated delta text == final output_text in response.completed

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// SSE helpers
// ---------------------------------------------------------------------------

type sseEvent struct {
	Event string
	Data  string
}

// parseSSEEvents reads all SSE events from a response body.
// Each event block is separated by a blank line.
// Lines starting with "event:" set the event type.
// Lines starting with "data:" set the data payload.
func parseSSEEvents(body string) []sseEvent {
	var events []sseEvent
	var cur sseEvent
	scanner := bufio.NewScanner(strings.NewReader(body))
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event:"):
			cur.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			cur.Data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		case line == "":
			if cur.Event != "" || cur.Data != "" {
				events = append(events, cur)
				cur = sseEvent{}
			}
		}
	}
	// flush last event if body doesn't end with blank line
	if cur.Event != "" || cur.Data != "" {
		events = append(events, cur)
	}
	return events
}

// chatSSEBody builds a minimal Chat Completions SSE stream body from delta chunks.
// Each chunk is a separate data: line. The stream ends with data: [DONE].
func chatSSEBody(id, model string, deltas []string, finishReason string) string {
	var sb strings.Builder
	for i, delta := range deltas {
		chunk := map[string]interface{}{
			"id":    id,
			"model": model,
			"choices": []map[string]interface{}{{
				"index": 0,
				"delta": map[string]interface{}{
					"role":    "assistant",
					"content": delta,
				},
				"finish_reason": nil,
			}},
		}
		if i == len(deltas)-1 {
			chunk["choices"].([]map[string]interface{})[0]["finish_reason"] = finishReason
		}
		b, _ := json.Marshal(chunk)
		fmt.Fprintf(&sb, "data: %s\n\n", b)
	}
	sb.WriteString("data: [DONE]\n\n")
	return sb.String()
}

// mockStreamingChatHandler returns an http.HandlerFunc that writes a Chat SSE stream.
func mockStreamingChatHandler(id, model string, deltas []string, finishReason string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, chatSSEBody(id, model, deltas, finishReason))
	}
}

// mockErrorChatHandler returns an http.HandlerFunc that writes a Chat SSE stream
// that contains an error chunk mid-stream.
func mockErrorChatHandler(id, model string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		// Emit one delta then an error object
		chunk := map[string]interface{}{
			"id":    id,
			"model": model,
			"choices": []map[string]interface{}{{
				"index":         0,
				"delta":         map[string]interface{}{"content": "partial"},
				"finish_reason": nil,
			}},
		}
		b, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", b)

		errChunk := map[string]interface{}{
			"error": map[string]interface{}{
				"message": "upstream overloaded",
				"type":    "server_error",
				"code":    "overloaded",
			},
		}
		eb, _ := json.Marshal(errChunk)
		fmt.Fprintf(w, "data: %s\n\n", eb)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

// responsesStreamRequest builds a JSON body for a streaming Responses API request.
func responsesStreamRequest(model string) string {
	return fmt.Sprintf(`{"model":%q,"input":[{"type":"message","role":"user","content":"Hello"}],"stream":true}`, model)
}

// ---------------------------------------------------------------------------
// Test 1: Event sequence and structure
// ---------------------------------------------------------------------------

// TestResponsesSSE_EventSequence verifies that the handler emits Responses API
// SSE events in the correct order when the upstream chat handler streams chunks.
//
// Expected sequence:
//
//	response.created
//	response.output_item.added
//	response.content_part.added
//	response.output_text.delta  (one per chunk)
//	response.content_part.done
//	response.output_item.done
//	response.completed
func TestResponsesSSE_EventSequence(t *testing.T) {
	chatHandler := mockStreamingChatHandler(
		"chatcmpl-seq1", "gpt-4o",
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
		"response.output_item.added",
		"response.content_part.added",
		"response.output_text.delta", // first chunk
		"response.output_text.delta", // second chunk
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

// ---------------------------------------------------------------------------
// Test 2: Text accumulation
// ---------------------------------------------------------------------------

// TestResponsesSSE_TextAccumulation verifies that:
//   - Each response.output_text.delta carries the incremental chunk text
//   - The final response.completed event contains the full accumulated text
func TestResponsesSSE_TextAccumulation(t *testing.T) {
	deltas := []string{"The ", "quick ", "brown fox"}
	chatHandler := mockStreamingChatHandler("chatcmpl-acc1", "gpt-4o", deltas, "stop")
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequest("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}

	events := parseSSEEvents(w.Body.String())

	// Collect delta texts
	var accumulated string
	for _, ev := range events {
		if ev.Event != "response.output_text.delta" {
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

	wantText := "The quick brown fox"
	if accumulated != wantText {
		t.Errorf("accumulated delta text = %q, want %q", accumulated, wantText)
	}

	// The response.completed event should contain the full text in output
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

	var completedPayload map[string]interface{}
	if err := json.Unmarshal([]byte(completedEvent.Data), &completedPayload); err != nil {
		t.Fatalf("response.completed has invalid JSON: %v", err)
	}

	resp, ok := completedPayload["response"].(map[string]interface{})
	if !ok {
		t.Fatalf("response.completed missing 'response' object; payload: %v", completedPayload)
	}

	output, ok := resp["output"].([]interface{})
	if !ok || len(output) == 0 {
		t.Fatalf("response.completed 'output' missing or empty; resp: %v", resp)
	}

	firstOutput, ok := output[0].(map[string]interface{})
	if !ok {
		t.Fatalf("output[0] is not an object")
	}

	content, ok := firstOutput["content"].([]interface{})
	if !ok || len(content) == 0 {
		t.Fatalf("output[0].content missing or empty; output[0]: %v", firstOutput)
	}

	firstContent, ok := content[0].(map[string]interface{})
	if !ok {
		t.Fatalf("content[0] is not an object")
	}

	text, _ := firstContent["text"].(string)
	if text != wantText {
		t.Errorf("completed output text = %q, want %q", text, wantText)
	}
}

// ---------------------------------------------------------------------------
// Test 3: Stable IDs
// ---------------------------------------------------------------------------

// TestResponsesSSE_StableIDs verifies that response.id and item id remain
// identical across all emitted events.
func TestResponsesSSE_StableIDs(t *testing.T) {
	chatHandler := mockStreamingChatHandler(
		"chatcmpl-stable1", "gpt-4o",
		[]string{"chunk1", "chunk2", "chunk3"},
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
	if len(events) == 0 {
		t.Fatal("no SSE events received")
	}

	var seenResponseID string
	var seenItemID string

	for _, ev := range events {
		var payload map[string]interface{}
		if err := json.Unmarshal([]byte(ev.Data), &payload); err != nil {
			t.Errorf("event %q has invalid JSON: %v", ev.Event, err)
			continue
		}

		// Every event must carry response_id
		responseID, _ := payload["response_id"].(string)
		if responseID == "" {
			t.Errorf("event %q missing response_id", ev.Event)
			continue
		}
		if seenResponseID == "" {
			seenResponseID = responseID
		} else if responseID != seenResponseID {
			t.Errorf("event %q has response_id=%q, want stable %q", ev.Event, responseID, seenResponseID)
		}

		// Events that carry an item should have a stable item id
		if itemID, ok := payload["item_id"].(string); ok && itemID != "" {
			if seenItemID == "" {
				seenItemID = itemID
			} else if itemID != seenItemID {
				t.Errorf("event %q has item_id=%q, want stable %q", ev.Event, itemID, seenItemID)
			}
		}
	}

	if seenResponseID == "" {
		t.Error("no response_id found in any event")
	}
}

// ---------------------------------------------------------------------------
// Test 4: Error event format
// ---------------------------------------------------------------------------

// TestResponsesSSE_ErrorEvent verifies that when the upstream chat stream
// contains an error chunk, the handler emits a response.error event with
// the correct structure and does NOT emit response.completed.
func TestResponsesSSE_ErrorEvent(t *testing.T) {
	chatHandler := mockErrorChatHandler("chatcmpl-err1", "gpt-4o")
	h := NewResponsesHandler(chatHandler)

	req := httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(responsesStreamRequest("gpt-4o")))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (SSE errors are in-band); body: %s", w.Code, w.Body.String())
	}

	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/event-stream") {
		t.Errorf("Content-Type = %q, want text/event-stream", ct)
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
		t.Fatalf("no response.error event found; events: %v", eventTypes(events))
	}

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(errorEvent.Data), &payload); err != nil {
		t.Fatalf("response.error has invalid JSON: %v", err)
	}

	// Must have a 'error' or 'code'/'message' field
	errObj, hasError := payload["error"].(map[string]interface{})
	if !hasError {
		t.Fatalf("response.error event missing 'error' object; payload: %v", payload)
	}
	if errObj["message"] == "" || errObj["message"] == nil {
		t.Errorf("response.error.error.message is empty; errObj: %v", errObj)
	}

	// response.completed must NOT appear after an error
	for _, ev := range events {
		if ev.Event == "response.completed" {
			t.Error("response.completed must not be emitted after response.error")
		}
	}
}

// ---------------------------------------------------------------------------
// Test 5: No [DONE] marker
// ---------------------------------------------------------------------------

// TestResponsesSSE_NoDoneMarker verifies that the Responses SSE stream does
// NOT contain a "data: [DONE]" line. That marker is Chat Completions-specific.
func TestResponsesSSE_NoDoneMarker(t *testing.T) {
	chatHandler := mockStreamingChatHandler(
		"chatcmpl-done1", "gpt-4o",
		[]string{"Hello"},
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

	body := w.Body.String()
	if strings.Contains(body, "data: [DONE]") {
		t.Error("Responses SSE must NOT contain 'data: [DONE]' (that is Chat Completions format)")
	}
}

// ---------------------------------------------------------------------------
// Test 6: Unsupported streaming features rejected before upstream
// ---------------------------------------------------------------------------

// TestResponsesSSE_ToolsAllowedStreaming verifies that a streaming request
// with tools is now allowed (EVO-18) and the upstream chat handler IS called.
func TestResponsesSSE_ToolsAllowedStreaming(t *testing.T) {
	var upstreamCalled bool
	chatHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalled = true
		// Return a minimal tool-call SSE stream
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		chunk := map[string]interface{}{
			"id":    "chatcmpl-tc-allowed",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"index": 0,
				"delta": map[string]interface{}{
					"role": "assistant",
					"tool_calls": []map[string]interface{}{{
						"index": 0,
						"id":    "call_allowed",
						"type":  "function",
						"function": map[string]interface{}{
							"name":      "get_weather",
							"arguments": `{"location":"NYC"}`,
						},
					}},
				},
				"finish_reason": nil,
			}},
		}
		b, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", b)
		finishChunk := map[string]interface{}{
			"id":    "chatcmpl-tc-allowed",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"index":         0,
				"delta":         map[string]interface{}{},
				"finish_reason": "tool_calls",
			}},
		}
		b, _ = json.Marshal(finishChunk)
		fmt.Fprintf(w, "data: %s\n\n", b)
		fmt.Fprint(w, "data: [DONE]\n\n")
	})

	h := NewResponsesHandler(chatHandler)
	body := `{
		"model": "gpt-4o",
		"input": [{"type":"message","role":"user","content":"hi"}],
		"stream": true,
		"tools": [{"type":"function","name":"get_weather","parameters":{}}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.Handle(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 for tools+stream (EVO-18 allows this)", w.Code)
	}
	if !upstreamCalled {
		t.Error("upstream chat handler MUST be called when streaming with tools (EVO-18)")
	}
}

// ---------------------------------------------------------------------------
// Test 7: response.created carries model and status=in_progress
// ---------------------------------------------------------------------------

// TestResponsesSSE_CreatedEvent verifies the first event is response.created
// with the correct model and status fields.
func TestResponsesSSE_CreatedEvent(t *testing.T) {
	chatHandler := mockStreamingChatHandler(
		"chatcmpl-created1", "gpt-4o",
		[]string{"Hi"},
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
	if len(events) == 0 {
		t.Fatal("no SSE events received")
	}

	first := events[0]
	if first.Event != "response.created" {
		t.Fatalf("first event = %q, want response.created", first.Event)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(first.Data), &payload); err != nil {
		t.Fatalf("response.created has invalid JSON: %v", err)
	}

	resp, ok := payload["response"].(map[string]interface{})
	if !ok {
		t.Fatalf("response.created missing 'response' object; payload: %v", payload)
	}

	if resp["status"] != "in_progress" {
		t.Errorf("response.created status = %v, want in_progress", resp["status"])
	}
	if resp["model"] == nil || resp["model"] == "" {
		t.Errorf("response.created missing model; resp: %v", resp)
	}
	if resp["id"] == nil || resp["id"] == "" {
		t.Errorf("response.created missing id; resp: %v", resp)
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func eventTypes(events []sseEvent) []string {
	types := make([]string, len(events))
	for i, ev := range events {
		types[i] = ev.Event
	}
	return types
}

// ---------------------------------------------------------------------------
// Test 8: True streaming — first delta observable before upstream completion
// (Review finding 1: proves incremental streaming, not buffered)
// ---------------------------------------------------------------------------

// TestResponsesSSE_TrueStreaming verifies that the handler writes the first
// response.output_text.delta to the client BEFORE the upstream SSE stream
// has finished. This proves the implementation is truly incremental, not buffered.
//
// Strategy: run the handler against a real httptest.Server so that the upstream
// uses a real TCP connection with a blocking gate. The outer response is read
// via an http.Client. We confirm the first delta arrives while the upstream is
// still blocked on the gate channel.
func TestResponsesSSE_TrueStreaming(t *testing.T) {
	// Gate: upstream blocks after first chunk until test signals.
	gate := make(chan struct{})

	// Upstream server: writes one chunk, waits for gate, then finishes.
	upstreamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)

		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("upstream must support Flusher")
			return
		}

		chunk1 := map[string]interface{}{
			"id":    "chatcmpl-ts1",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"index":         0,
				"delta":         map[string]interface{}{"content": "hello"},
				"finish_reason": nil,
			}},
		}
		b, _ := json.Marshal(chunk1)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()

		// Block until test releases the gate
		<-gate

		chunk2 := map[string]interface{}{
			"id":    "chatcmpl-ts1",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"index":         0,
				"delta":         map[string]interface{}{"content": " world"},
				"finish_reason": "stop",
			}},
		}
		b, _ = json.Marshal(chunk2)
		fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer upstreamSrv.Close()

	// Build a chat handler that proxies to the upstream server.
	upstreamURL := upstreamSrv.URL
	chatHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp, err := http.Post(upstreamURL, "application/json", r.Body) //nolint:noctx
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		flusher, canFlush := w.(http.Flusher)
		buf := make([]byte, 256)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				w.Write(buf[:n]) //nolint:errcheck
				if canFlush {
					flusher.Flush()
				}
			}
			if readErr != nil {
				break
			}
		}
	})

	h := NewResponsesHandler(chatHandler)

	// Serve the Responses handler via a real httptest.Server so the client
	// can read SSE events incrementally over a real connection.
	responsesSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.Handle(w, r)
	}))
	defer responsesSrv.Close()

	// Make a streaming request
	reqBody := strings.NewReader(responsesStreamRequest("gpt-4o"))
	resp, err := http.Post(responsesSrv.URL+"/v1/responses", "application/json", reqBody) //nolint:noctx
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	// Read SSE events line by line; look for the first delta event.
	scanner := bufio.NewScanner(resp.Body)
	firstDeltaSeen := false
	gateOpen := false

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event:") && strings.TrimSpace(strings.TrimPrefix(line, "event:")) == "response.output_text.delta" {
			firstDeltaSeen = true
			// Gate is still closed — upstream is blocked. This proves true streaming.
			if !gateOpen {
				// Release the gate so the test can finish
				gateOpen = true
				close(gate)
			}
			break
		}
	}

	// If gate was never opened, open it now to avoid goroutine leak
	if !gateOpen {
		close(gate)
	}

	// Drain remaining response
	io.Copy(io.Discard, resp.Body) //nolint:errcheck

	if !firstDeltaSeen {
		t.Fatal("no response.output_text.delta event seen — handler may be buffering the entire upstream stream")
	}
	// If we reach here with gateOpen==true, the delta arrived while upstream was blocked → true streaming confirmed.
	if !gateOpen {
		t.Error("first delta was NOT observable before upstream gate — implementation is buffered, not streaming")
	}
}

// ---------------------------------------------------------------------------
// Test: scanner.Err() — oversized SSE line must emit response.error, not complete
// ---------------------------------------------------------------------------

// TestResponsesSSE_ScannerError verifies that when the upstream SSE body contains
// a line exceeding the scanner buffer (simulating a malformed/oversized chunk),
// the handler emits a response.error event and does NOT emit response.completed.
func TestResponsesSSE_ScannerError(t *testing.T) {
	// Build a chat handler that writes one valid chunk then an oversized line
	// (> 1 MiB) that will cause bufio.Scanner to return an error.
	oversizedChatHandler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		// Write one valid delta first.
		chunk := map[string]interface{}{
			"id":    "chatcmpl-scan1",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"index":         0,
				"delta":         map[string]interface{}{"content": "hello"},
				"finish_reason": nil,
			}},
		}
		b, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", b)

		// Write a line that exceeds the 1 MiB scanner buffer.
		// The scanner will return bufio.ErrTooLong after this.
		oversized := "data: " + strings.Repeat("x", 2<<20) + "\n\n"
		fmt.Fprint(w, oversized)
	}

	h := NewResponsesHandler(http.HandlerFunc(oversizedChatHandler))
	body := responsesStreamRequest("gpt-4o")
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handle(w, req)

	events := parseSSEEvents(w.Body.String())

	// Must contain a response.error event.
	var hasError bool
	for _, ev := range events {
		if ev.Event == "response.error" {
			hasError = true
		}
		if ev.Event == "response.completed" {
			t.Errorf("got response.completed after scanner error — should not silently complete")
		}
	}
	if !hasError {
		t.Errorf("expected response.error event after scanner buffer overflow, got events: %v", events)
	}
}

// ---------------------------------------------------------------------------
// Test: modeUnknown — empty/usage-only/control-only upstream must emit error
// ---------------------------------------------------------------------------

// TestResponsesSSE_EmptyStream_EmitsError verifies that when the upstream SSE
// stream contains ONLY usage-only or control chunks (no content deltas), the
// handler emits response.error with code "no_content" and does NOT emit
// response.completed with empty text.
func TestResponsesSSE_EmptyStream_EmitsError(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "usage-only chunk then DONE",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				// Usage-only chunk: choices is empty, usage is present.
				usageChunk := map[string]interface{}{
					"id":    "chatcmpl-usage1",
					"model": "gpt-4o",
					"usage": map[string]interface{}{
						"prompt_tokens":     10,
						"completion_tokens": 0,
					},
				}
				b, _ := json.Marshal(usageChunk)
				fmt.Fprintf(w, "data: %s\n\n", b)
				fmt.Fprint(w, "data: [DONE]\n\n")
			},
		},
		{
			name: "no chunks at all — only DONE",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				fmt.Fprint(w, "data: [DONE]\n\n")
			},
		},
		{
			name: "control-only chunks (empty choices, no content)",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusOK)
				// Chunk with empty choices — treated as keepalive/control.
				controlChunk := map[string]interface{}{
					"id":      "chatcmpl-ctrl1",
					"model":   "gpt-4o",
					"choices": []interface{}{},
				}
				b, _ := json.Marshal(controlChunk)
				fmt.Fprintf(w, "data: %s\n\n", b)
				fmt.Fprint(w, "data: [DONE]\n\n")
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewResponsesHandler(http.HandlerFunc(tc.handler))
			body := responsesStreamRequest("gpt-4o")
			req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			h.Handle(w, req)

			events := parseSSEEvents(w.Body.String())

			var hasError, hasCompleted bool
			var errorCode string
			for _, ev := range events {
				switch ev.Event {
				case "response.error":
					hasError = true
					var payload map[string]interface{}
					if err := json.Unmarshal([]byte(ev.Data), &payload); err == nil {
						if code, ok := payload["code"].(string); ok {
							errorCode = code
						}
					}
				case "response.completed":
					hasCompleted = true
				}
			}

			if hasCompleted {
				t.Errorf("[%s] got response.completed for empty stream — must not silently complete with empty text", tc.name)
			}
			if !hasError {
				t.Errorf("[%s] expected response.error for empty stream, got events: %v", tc.name, events)
			}
			if errorCode != "no_content" {
				t.Errorf("[%s] expected error code 'no_content', got %q", tc.name, errorCode)
			}
		})
	}
}
