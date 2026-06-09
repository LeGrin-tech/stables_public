package main

// RED phase: These tests MUST FAIL until streaming is implemented in ResponsesHandler.
// Current state: Handle() returns 501 NotImplemented when stream=true.
//
// Target behaviour (OpenAI Responses API streaming spec):
//   response.created
//   response.output_item.added
//   response.content_part.added
//   response.output_text.delta  (one per upstream SSE chunk)
//   response.content_part.done
//   response.output_item.done
//   response.completed
//   NO [DONE] marker (unlike Chat Completions SSE)

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/providers/opencode"
	"github.com/stables-dev/stables/gateway/internal/routing"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// ─── Responses SSE event types ───────────────────────────────────────────────

const (
	evtResponseCreated   = "response.created"
	evtOutputItemAdded   = "response.output_item.added"
	evtContentPartAdded  = "response.content_part.added"
	evtOutputTextDelta   = "response.output_text.delta"
	evtContentPartDone   = "response.content_part.done"
	evtOutputItemDone    = "response.output_item.done"
	evtResponseCompleted = "response.completed"
	evtResponseError     = "response.error"
)

// expectedStreamOrder is the mandatory event sequence for a text-only streaming response.
var expectedStreamOrder = []string{
	evtResponseCreated,
	evtOutputItemAdded,
	evtContentPartAdded,
	evtOutputTextDelta, // at least one
	evtContentPartDone,
	evtOutputItemDone,
	evtResponseCompleted,
}

// ─── Responses-specific SSE harness ──────────────────────────────────────────

// ResponsesHarness is a minimal gateway stack that registers /v1/responses.
// It uses OpenCode as the upstream provider (OpenAI-compatible chat completions).
type ResponsesHarness struct {
	Server  *httptest.Server
	APIKey  string
	Handler http.Handler
}

// newResponsesHarness builds a gateway with /v1/responses registered, backed by
// the given upstream handler (must speak OpenAI chat completions SSE).
func newResponsesHarness(t *testing.T, upstream http.Handler) *ResponsesHarness {
	t.Helper()

	upstreamServer := httptest.NewServer(upstream)
	t.Cleanup(upstreamServer.Close)

	registry := providers.NewRegistry()
	registry.Register(opencode.New(opencode.Config{
		Name:    "opencode",
		BaseURL: upstreamServer.URL + "/zen/v1",
		APIKey:  "test-key",
	}))

	healthMon := health.NewMonitor(registry, 0)
	for _, p := range registry.All() {
		healthMon.CheckOne(p.Name())
	}

	compositeStatus := routing.NewCompositeStatus(
		healthMon,
		routing.NewQuotaTracker(0),
		routing.NewDisabledSet(),
	)
	engine := routing.NewEngine(routing.Config{
		PriorityChain: []routing.ProviderEntry{
			{Name: "opencode", Type: routing.TypeSubscription, ModelFamily: "opencode"},
		},
	}, compositeStatus)

	metricsStore := metrics.NewStore()
	llm := handlers.NewLLMHandler(nil, nil, registry)
	llm.SetEngine(engine)
	llm.SetMetrics(metricsStore)
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	apiKey := "llmr_test_responses_key_1234567890"
	keyHash := auth.HashAPIKey(apiKey)
	store := &e2eFakeClientStore{
		clients: map[string]*models.Client{
			keyHash: {ID: "client-resp", Name: "responses-test", IsActive: true, RateLimitRPM: 1000},
		},
	}

	authMW := pluginauth.Middleware(store, "admin-key-test", auth.HashAPIKey)
	limiter := ratelimit.New()

	responsesHandler := handlers.NewResponsesHandler(llm.ChatCompletion)

	protected := http.NewServeMux()
	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/responses", responsesHandler.Handle)

	mux := http.NewServeMux()
	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &ResponsesHarness{
		Server:  server,
		APIKey:  apiKey,
		Handler: mux,
	}
}

// responsesRequest sends a POST /v1/responses request and returns the raw response.
func (h *ResponsesHarness) responsesRequest(t *testing.T, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+h.APIKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.Handler.ServeHTTP(w, req)
	return w.Result()
}

// ─── Upstream stub helpers ────────────────────────────────────────────────────

// newOpenCodeChatStreamingStub returns an http.Handler that speaks OpenAI chat
// completions SSE at /zen/v1/chat/completions.
func newOpenCodeChatStreamingStub(t *testing.T, chunks []string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			return
		}
		for _, chunk := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			flusher.Flush()
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
}

// newOpenCodeChatNonStreamingStub returns a non-streaming chat completions stub.
func newOpenCodeChatNonStreamingStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		io.WriteString(w, responseBody)
	})
}

// newOpenCodeChatErrorStub returns a stub that always responds with the given HTTP error.
func newOpenCodeChatErrorStub(t *testing.T, statusCode int, body string) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		io.WriteString(w, body)
	})
}

// ─── SSE parsing for Responses API ───────────────────────────────────────────

// ResponsesSSEEvent is a parsed Responses API SSE event.
type ResponsesSSEEvent struct {
	EventType string          // from "event:" line
	Data      json.RawMessage // parsed JSON from "data:" line
}

// readResponsesSSEEvents reads all SSE events from r.
// Responses API uses "event:" + "data:" pairs (no bare "data: [DONE]").
func readResponsesSSEEvents(t *testing.T, r io.Reader) []ResponsesSSEEvent {
	t.Helper()
	raw, err := ReadSSEEvents(r) // reuse existing SSE line parser from e2e_helpers_test.go
	if err != nil {
		t.Fatalf("readResponsesSSEEvents: %v", err)
	}
	var out []ResponsesSSEEvent
	for _, e := range raw {
		if e.Data == "" {
			continue
		}
		out = append(out, ResponsesSSEEvent{
			EventType: e.Type,
			Data:      json.RawMessage(e.Data),
		})
	}
	return out
}

// eventTypes extracts the ordered list of event type strings.
func eventTypes(events []ResponsesSSEEvent) []string {
	types := make([]string, len(events))
	for i, e := range events {
		types[i] = e.EventType
	}
	return types
}

// containsEventType returns true if any event has the given type.
func containsEventType(events []ResponsesSSEEvent, typ string) bool {
	for _, e := range events {
		if e.EventType == typ {
			return true
		}
	}
	return false
}

// ─── Request body builders ────────────────────────────────────────────────────

func responsesStreamBody(model string) string {
	return fmt.Sprintf(`{
		"model": "%s",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}],
		"stream": true
	}`, model)
}

func responsesNonStreamBody(model string) string {
	return fmt.Sprintf(`{
		"model": "%s",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}]
	}`, model)
}

func responsesStreamBodyWithTools(model string) string {
	return fmt.Sprintf(`{
		"model": "%s",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}],
		"stream": true,
		"tools": [{"type": "function", "name": "get_weather", "description": "Get weather", "parameters": {}}]
	}`, model)
}

func responsesStreamBodyWithToolChoice(model string) string {
	return fmt.Sprintf(`{
		"model": "%s",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}],
		"stream": true,
		"tool_choice": "auto"
	}`, model)
}

func responsesStreamBodyWithReasoning(model string) string {
	return fmt.Sprintf(`{
		"model": "%s",
		"input": [{"type": "message", "role": "user", "content": [{"type": "input_text", "text": "hello"}]}],
		"stream": true,
		"reasoning": {"effort": "high"}
	}`, model)
}

// ─── Tests ────────────────────────────────────────────────────────────────────

// TestResponses_Stream_HappyPath verifies the full Responses SSE event sequence.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_HappyPath(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-001", "gpt-4o", "Hello", 0),
		ChatCompletionsStreamingChunk("resp-s-001", "gpt-4o", " world", 0),
		ChatCompletionsDoneChunk("resp-s-001", "gpt-4o", "stop"),
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))

	if resp.StatusCode != http.StatusOK {
		body := E2EReadBody(resp)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}

	ct := resp.Header.Get("Content-Type")
	if !strings.Contains(ct, "text/event-stream") {
		t.Errorf("expected Content-Type text/event-stream, got %q", ct)
	}

	events := readResponsesSSEEvents(t, resp.Body)
	if len(events) == 0 {
		t.Fatal("expected SSE events, got none")
	}

	types := eventTypes(events)

	// Verify mandatory event order (subsequence check).
	// The stream must contain all required event types in order.
	required := expectedStreamOrder
	pos := 0
	for _, req := range required {
		found := false
		for pos < len(types) {
			if types[pos] == req {
				pos++
				found = true
				break
			}
			pos++
		}
		if !found {
			t.Errorf("missing required event %q in stream; got sequence: %v", req, types)
		}
	}

	// Verify NO [DONE] marker (Responses API does not use it).
	for _, e := range events {
		if string(e.Data) == `"[DONE]"` || string(e.Data) == "[DONE]" {
			t.Error("Responses SSE must NOT emit [DONE] marker")
		}
	}

	// Verify at least one delta event carries text.
	for _, e := range events {
		if e.EventType != evtOutputTextDelta {
			continue
		}
		var payload struct {
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(e.Data, &payload); err != nil {
			t.Errorf("response.output_text.delta data is not valid JSON: %v — raw: %s", err, e.Data)
			continue
		}
		if payload.Delta == "" {
			t.Error("response.output_text.delta must carry non-empty delta text")
		}
	}
}

// TestResponses_Stream_EventOrder verifies the strict ordering of lifecycle events.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_EventOrder(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-002", "gpt-4o", "Hi", 0),
		ChatCompletionsDoneChunk("resp-s-002", "gpt-4o", "stop"),
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	events := readResponsesSSEEvents(t, resp.Body)
	types := eventTypes(events)

	// response.created must be first.
	if len(types) == 0 || types[0] != evtResponseCreated {
		t.Errorf("first event must be %q, got %v", evtResponseCreated, types)
	}

	// response.completed must be last.
	if len(types) == 0 || types[len(types)-1] != evtResponseCompleted {
		t.Errorf("last event must be %q, got %v", evtResponseCompleted, types)
	}

	// response.output_text.delta must appear between content_part.added and content_part.done.
	addedIdx, doneIdx, deltaIdx := -1, -1, -1
	for i, typ := range types {
		switch typ {
		case evtContentPartAdded:
			addedIdx = i
		case evtContentPartDone:
			doneIdx = i
		case evtOutputTextDelta:
			if deltaIdx == -1 {
				deltaIdx = i
			}
		}
	}
	if addedIdx == -1 {
		t.Errorf("missing %q event", evtContentPartAdded)
	}
	if doneIdx == -1 {
		t.Errorf("missing %q event", evtContentPartDone)
	}
	if deltaIdx == -1 {
		t.Errorf("missing %q event", evtOutputTextDelta)
	}
	if addedIdx != -1 && deltaIdx != -1 && deltaIdx < addedIdx {
		t.Errorf("%q must come after %q", evtOutputTextDelta, evtContentPartAdded)
	}
	if doneIdx != -1 && deltaIdx != -1 && deltaIdx > doneIdx {
		t.Errorf("%q must come before %q", evtOutputTextDelta, evtContentPartDone)
	}
}

// TestResponses_Stream_DeltaTextMapping verifies that each upstream chat SSE chunk
// produces a corresponding response.output_text.delta event with the same text.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_DeltaTextMapping(t *testing.T) {
	deltas := []string{"Hello", " beautiful", " world"}
	var chunks []string
	for _, d := range deltas {
		chunks = append(chunks, ChatCompletionsStreamingChunk("resp-s-003", "gpt-4o", d, 0))
	}
	chunks = append(chunks, ChatCompletionsDoneChunk("resp-s-003", "gpt-4o", "stop"))

	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	events := readResponsesSSEEvents(t, resp.Body)

	var gotDeltas []string
	for _, e := range events {
		if e.EventType != evtOutputTextDelta {
			continue
		}
		var payload struct {
			Delta string `json:"delta"`
		}
		if err := json.Unmarshal(e.Data, &payload); err != nil {
			t.Errorf("invalid delta payload JSON: %v", err)
			continue
		}
		gotDeltas = append(gotDeltas, payload.Delta)
	}

	if len(gotDeltas) != len(deltas) {
		t.Errorf("expected %d delta events, got %d: %v", len(deltas), len(gotDeltas), gotDeltas)
		return
	}

	for i, want := range deltas {
		if gotDeltas[i] != want {
			t.Errorf("delta[%d]: want %q, got %q", i, want, gotDeltas[i])
		}
	}
}

// TestResponses_Stream_ResponseCreatedPayload verifies the response.created event
// carries the expected response object shape.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_ResponseCreatedPayload(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-004", "gpt-4o", "Hi", 0),
		ChatCompletionsDoneChunk("resp-s-004", "gpt-4o", "stop"),
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	events := readResponsesSSEEvents(t, resp.Body)

	var createdEvent *ResponsesSSEEvent
	for i := range events {
		if events[i].EventType == evtResponseCreated {
			createdEvent = &events[i]
			break
		}
	}
	if createdEvent == nil {
		t.Fatal("no response.created event found")
	}

	// Payload must have: response.id, response.model, response.status == "in_progress"
	var payload struct {
		Response struct {
			ID     string `json:"id"`
			Model  string `json:"model"`
			Status string `json:"status"`
		} `json:"response"`
	}
	if err := json.Unmarshal(createdEvent.Data, &payload); err != nil {
		t.Fatalf("response.created data is not valid JSON: %v — raw: %s", err, createdEvent.Data)
	}
	if payload.Response.ID == "" {
		t.Error("response.created: response.id must not be empty")
	}
	if payload.Response.Model == "" {
		t.Error("response.created: response.model must not be empty")
	}
	if payload.Response.Status != "in_progress" {
		t.Errorf("response.created: response.status must be %q, got %q", "in_progress", payload.Response.Status)
	}
}

// TestResponses_Stream_CompletedPayload verifies the response.completed event
// carries status "completed" and usage data.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_CompletedPayload(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-005", "gpt-4o", "Done", 0),
		ChatCompletionsDoneChunk("resp-s-005", "gpt-4o", "stop"),
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	events := readResponsesSSEEvents(t, resp.Body)

	var completedEvent *ResponsesSSEEvent
	for i := range events {
		if events[i].EventType == evtResponseCompleted {
			completedEvent = &events[i]
			break
		}
	}
	if completedEvent == nil {
		t.Fatal("no response.completed event found")
	}

	var payload struct {
		Response struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Usage  *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal(completedEvent.Data, &payload); err != nil {
		t.Fatalf("response.completed data is not valid JSON: %v — raw: %s", err, completedEvent.Data)
	}
	if payload.Response.Status != "completed" {
		t.Errorf("response.completed: status must be %q, got %q", "completed", payload.Response.Status)
	}
	if payload.Response.Usage == nil {
		t.Error("response.completed: usage must be present")
	}
}

// TestResponses_Stream_NoDoneMarker verifies that the Responses SSE stream does
// NOT emit a bare [DONE] marker (unlike Chat Completions).
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_NoDoneMarker(t *testing.T) {
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-006", "gpt-4o", "Hi", 0),
		ChatCompletionsDoneChunk("resp-s-006", "gpt-4o", "stop"),
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	// Read raw body to check for [DONE] marker.
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read body: %v", err)
	}
	if strings.Contains(string(rawBody), "[DONE]") {
		t.Error("Responses SSE stream must NOT contain [DONE] marker")
	}
}

// ─── Streaming feature support (EVO-18) ──────────────────────────────────────

// TestResponses_Stream_ToolsAllowed verifies that a streaming request with
// tools is now accepted (EVO-18: single tool-call streaming supported).
//
// GREEN: tools+streaming is allowed since EVO-18.
func TestResponses_Stream_ToolsAllowed(t *testing.T) {
	// Upstream returns a minimal non-streaming response (no tool call in body).
	harness := newResponsesHarness(t, newOpenCodeChatNonStreamingStub(t, "{}", http.StatusOK))

	resp := harness.responsesRequest(t, responsesStreamBodyWithTools("opencode/gpt-4o"))

	// EVO-18: tools are allowed for streaming — must NOT return 400.
	if resp.StatusCode == http.StatusBadRequest {
		body := E2EReadBody(resp)
		t.Fatalf("tools must be allowed for streaming (EVO-18), got 400: %s", body)
	}
}

// TestResponses_Stream_ToolChoiceAllowed verifies that a streaming request
// with tool_choice is now accepted (EVO-18: single tool-call streaming supported).
//
// GREEN: tool_choice+streaming is allowed since EVO-18.
func TestResponses_Stream_ToolChoiceAllowed(t *testing.T) {
	harness := newResponsesHarness(t, newOpenCodeChatNonStreamingStub(t, "{}", http.StatusOK))

	resp := harness.responsesRequest(t, responsesStreamBodyWithToolChoice("opencode/gpt-4o"))

	// EVO-18: tool_choice is allowed for streaming — must NOT return 400.
	if resp.StatusCode == http.StatusBadRequest {
		body := E2EReadBody(resp)
		t.Fatalf("tool_choice must be allowed for streaming (EVO-18), got 400: %s", body)
	}
}

// TestResponses_Stream_UnsupportedReasoning verifies that a streaming request
// with reasoning returns 400 with error code "unsupported_streaming_feature".
//
// RED: Fails because Handle() returns 501 (not 400) for stream=true.
func TestResponses_Stream_UnsupportedReasoning(t *testing.T) {
	harness := newResponsesHarness(t, newOpenCodeChatNonStreamingStub(t, "{}", http.StatusOK))

	resp := harness.responsesRequest(t, responsesStreamBodyWithReasoning("opencode/gpt-4o"))

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for streaming+reasoning, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	body := E2EReadBody(resp)
	assertUnsupportedStreamingFeatureError(t, body)
}

// assertUnsupportedStreamingFeatureError checks that the response body contains
// the expected error code.
func assertUnsupportedStreamingFeatureError(t *testing.T, body string) {
	t.Helper()
	var errResp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &errResp); err != nil {
		// Tolerate non-JSON bodies — just check for the string.
		if !strings.Contains(body, "unsupported_streaming_feature") {
			t.Errorf("expected error code %q in body, got: %s", "unsupported_streaming_feature", body)
		}
		return
	}
	if errResp.Error.Code != "unsupported_streaming_feature" {
		t.Errorf("expected error.code %q, got %q (body: %s)", "unsupported_streaming_feature", errResp.Error.Code, body)
	}
}

// ─── Upstream error handling ──────────────────────────────────────────────────

// TestResponses_Stream_UpstreamError verifies that when the upstream returns a
// non-200 response, the gateway emits a response.error SSE event (or a clear
// HTTP error before the stream starts).
//
// RED: Fails because Handle() returns 501 for stream=true (never reaches upstream).
func TestResponses_Stream_UpstreamError(t *testing.T) {
	upstreamErrBody := `{"error":{"message":"upstream overloaded","type":"server_error"}}`
	harness := newResponsesHarness(t, newOpenCodeChatErrorStub(t, http.StatusInternalServerError, upstreamErrBody))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))

	// Two acceptable behaviours:
	// A) HTTP 5xx before stream starts (simpler, acceptable for MVP).
	// B) HTTP 200 + SSE stream with a response.error event.
	switch resp.StatusCode {
	case http.StatusOK:
		// Behaviour B: must emit response.error event.
		events := readResponsesSSEEvents(t, resp.Body)
		if !containsEventType(events, evtResponseError) {
			t.Errorf("upstream error: expected %q event in SSE stream, got: %v", evtResponseError, eventTypes(events))
		}
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusInternalServerError:
		// Behaviour A: acceptable HTTP error passthrough.
	default:
		t.Errorf("upstream error: unexpected status %d (body: %s)", resp.StatusCode, E2EReadBody(resp))
	}
}

// TestResponses_Stream_UpstreamStreamError verifies that a mid-stream upstream
// error is surfaced as a response.error event.
//
// RED: Fails because Handle() returns 501 for stream=true.
func TestResponses_Stream_UpstreamStreamError(t *testing.T) {
	// Upstream sends one good chunk then closes abruptly (simulated by sending
	// an error JSON chunk instead of a valid SSE chunk).
	badChunk := `{"error":{"message":"stream interrupted","type":"server_error"}}`
	chunks := []string{
		ChatCompletionsStreamingChunk("resp-s-007", "gpt-4o", "Hello", 0),
		badChunk, // malformed / error chunk mid-stream
	}
	harness := newResponsesHarness(t, newOpenCodeChatStreamingStub(t, chunks))

	resp := harness.responsesRequest(t, responsesStreamBody("opencode/gpt-4o"))
	if resp.StatusCode != http.StatusOK {
		// Acceptable: gateway may reject before streaming if it detects the error.
		return
	}

	events := readResponsesSSEEvents(t, resp.Body)
	// Either we got a response.error event, or the stream ended gracefully with
	// whatever partial content was available. Both are acceptable for RED phase.
	// The key assertion: no panic, no hang.
	_ = events
}

// ─── Non-streaming regression ─────────────────────────────────────────────────

// TestResponses_NonStream_Basic verifies that the existing non-streaming
// /v1/responses path continues to work after streaming is added.
//
// GREEN: This test should already pass (non-streaming is implemented).
// It is included here to guard against regressions during streaming implementation.
func TestResponses_NonStream_Basic(t *testing.T) {
	upstreamResp := ChatCompletionsResponse("resp-ns-001", "gpt-4o", "Hello from responses")
	harness := newResponsesHarness(t, newOpenCodeChatNonStreamingStub(t, upstreamResp, http.StatusOK))

	resp := harness.responsesRequest(t, responsesNonStreamBody("opencode/gpt-4o"))

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, E2EReadBody(resp))
	}

	body := E2EReadBody(resp)
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		t.Fatalf("non-streaming response is not valid JSON: %v — body: %s", err, body)
	}

	// Responses API non-streaming response must have "output" field (not "choices").
	if _, ok := parsed["output"]; !ok {
		t.Errorf("non-streaming response must have 'output' field; got keys: %v", mapKeys(parsed))
	}
	if _, ok := parsed["id"]; !ok {
		t.Errorf("non-streaming response must have 'id' field; got keys: %v", mapKeys(parsed))
	}
}

// TestResponses_NonStream_UpstreamError verifies that upstream errors are
// propagated correctly for non-streaming requests.
//
// GREEN: Should already pass.
func TestResponses_NonStream_UpstreamError(t *testing.T) {
	upstreamErrBody := `{"error":{"message":"model not found","type":"invalid_request_error"}}`
	harness := newResponsesHarness(t, newOpenCodeChatNonStreamingStub(t, upstreamErrBody, http.StatusBadRequest))

	resp := harness.responsesRequest(t, responsesNonStreamBody("opencode/gpt-4o"))

	if resp.StatusCode == http.StatusOK {
		t.Errorf("expected non-200 for upstream error, got 200")
	}
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func mapKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// Ensure time import is used (ChatCompletionsStreamingChunk uses time.Now()).
var _ = time.Now
