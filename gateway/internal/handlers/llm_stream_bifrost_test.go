package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
)

// ---------------------------------------------------------------------------
// logBifrostError tests
// ---------------------------------------------------------------------------

func TestLogBifrostError_NilErrorMessage(t *testing.T) {
	h := &LLMHandler{}
	// Should not panic with nil Error
	bifrostErr := &schemas.BifrostError{
		Error: &schemas.ErrorField{Message: ""},
	}
	h.logBifrostError(context.Background(), "client1", "gpt-4o", bifrostErr, 100)
}

func TestLogBifrostError_WithErrorMessage(t *testing.T) {
	h := &LLMHandler{}
	bifrostErr := &schemas.BifrostError{
		Error: &schemas.ErrorField{Message: "upstream timeout"},
	}
	// Should not panic
	h.logBifrostError(context.Background(), "client1", "gpt-4o", bifrostErr, 100)
}

func TestLogBifrostError_NilErrorField(t *testing.T) {
	h := &LLMHandler{}
	// Should not panic with nil Error field
	bifrostErr := &schemas.BifrostError{Error: nil}
	h.logBifrostError(context.Background(), "client1", "gpt-4o", bifrostErr, 100)
}

func TestLogBifrostError_WithStatusCode(t *testing.T) {
	h := &LLMHandler{}
	statusCode := 502
	bifrostErr := &schemas.BifrostError{
		StatusCode: &statusCode,
		Error:      &schemas.ErrorField{Message: "bad gateway"},
	}
	// Should not panic
	h.logBifrostError(context.Background(), "client1", "gpt-4o", bifrostErr, 100)
}

// ---------------------------------------------------------------------------
// logSuccessfulResponse tests
// ---------------------------------------------------------------------------

func TestLogSuccessfulResponse_NilUsage(t *testing.T) {
	h := &LLMHandler{}
	// ExtraFields.Provider is accessed via reflection or direct field access
	// We just verify it doesn't panic with nil usage
	resp := &schemas.BifrostChatResponse{}
	h.logSuccessfulResponse(context.Background(), "client1", "gpt-4o", resp, 100)
}

func TestLogSuccessfulResponse_WithUsage(t *testing.T) {
	h := &LLMHandler{}
	resp := &schemas.BifrostChatResponse{
		Usage: &schemas.BifrostLLMUsage{
			PromptTokens:     10,
			CompletionTokens: 20,
			TotalTokens:      30,
		},
	}
	// Should not panic
	h.logSuccessfulResponse(context.Background(), "client1", "gpt-4o", resp, 150)
}

// ---------------------------------------------------------------------------
// writeBifrostError tests
// ---------------------------------------------------------------------------

func TestWriteBifrostError_WithStatusCode(t *testing.T) {
	w := httptest.NewRecorder()
	statusCode := 502
	bifrostErr := &schemas.BifrostError{
		StatusCode: &statusCode,
		Error:      &schemas.ErrorField{Message: "bad gateway"},
	}

	writeBifrostError(w, bifrostErr)

	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
	if !strings.Contains(w.Body.String(), "upstream provider error") {
		t.Errorf("expected sanitized error message in body, got %s", w.Body.String())
	}
}

func TestWriteBifrostError_NilStatusCode(t *testing.T) {
	w := httptest.NewRecorder()
	bifrostErr := &schemas.BifrostError{
		StatusCode: nil,
		Error:      &schemas.ErrorField{Message: "some error"},
	}

	writeBifrostError(w, bifrostErr)

	// Should default to 502
	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
}

func TestWriteBifrostError_ZeroStatusCode(t *testing.T) {
	w := httptest.NewRecorder()
	statusCode := 0
	bifrostErr := &schemas.BifrostError{
		StatusCode: &statusCode,
		Error:      &schemas.ErrorField{Message: "error"},
	}

	writeBifrostError(w, bifrostErr)

	// Should default to 502 when status code is 0
	if w.Code != 502 {
		t.Errorf("status = %d, want 502", w.Code)
	}
}

func TestWriteBifrostError_NilError(t *testing.T) {
	w := httptest.NewRecorder()
	bifrostErr := &schemas.BifrostError{
		StatusCode: intPtr(500),
		Error:      nil, // nil error field
	}

	writeBifrostError(w, bifrostErr)

	// Should use default message
	if !strings.Contains(w.Body.String(), "upstream provider error") {
		t.Errorf("expected default error message, got %s", w.Body.String())
	}
}

func TestWriteBifrostError_EmptyMessage(t *testing.T) {
	w := httptest.NewRecorder()
	bifrostErr := &schemas.BifrostError{
		StatusCode: intPtr(500),
		Error:      &schemas.ErrorField{Message: ""},
	}

	writeBifrostError(w, bifrostErr)

	// Should use default message for empty string
	if !strings.Contains(w.Body.String(), "upstream provider error") {
		t.Errorf("expected default error message, got %s", w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// streamAccumulator tests
// ---------------------------------------------------------------------------

func TestStreamAccumulator_ErrorFields(t *testing.T) {
	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
		err:            streamErrClientDisconnected,
	}

	if state.err != streamErrClientDisconnected {
		t.Errorf("err = %q, want %q", state.err, streamErrClientDisconnected)
	}
}

func TestStreamAccumulator_LastUsage(t *testing.T) {
	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
		lastUsage: &schemas.BifrostLLMUsage{
			PromptTokens:     100,
			CompletionTokens: 50,
		},
	}

	if state.lastUsage.PromptTokens != 100 {
		t.Errorf("lastUsage.PromptTokens = %d, want 100", state.lastUsage.PromptTokens)
	}
}

// ---------------------------------------------------------------------------
// toolConformance.validate() via finalizeStream
// ---------------------------------------------------------------------------

func TestFinalizeStream_ToolConformanceError(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}

	tc := &toolConformance{Required: true} // no tool calls recorded = error

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
		err:            "", // no stream error
	}

	h.finalizeStream(context.Background(), w, flusher, tc, state)

	// Should write tool conformance error chunk
	body := w.Body.String()
	if !strings.Contains(body, "tool_conformance_error") {
		t.Errorf("expected tool_conformance_error in output, got %s", body)
	}
	if !strings.Contains(body, "requires tool calls") {
		t.Errorf("expected 'requires tool calls' message, got %s", body)
	}

	// Should write [DONE]
	if !strings.Contains(body, "[DONE]") {
		t.Errorf("expected [DONE] in output, got %s", body)
	}
}

func TestFinalizeStream_ToolConformanceError_AlreadyHadStreamError(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}

	tc := &toolConformance{Required: true} // no tool calls = error

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
		err:            streamErrClientDisconnected, // already had error
	}

	h.finalizeStream(context.Background(), w, flusher, tc, state)

	// Should still write conformance error but not overwrite existing err
	body := w.Body.String()
	if !strings.Contains(body, "tool_conformance_error") {
		t.Errorf("expected tool_conformance_error in output, got %s", body)
	}
}

func TestFinalizeStream_ToolConformanceForcedFunctionMismatch(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}

	tc := &toolConformance{
		Required:           true,
		ForcedFunctionName: "get_weather",
		ToolNames:          []string{"set_alarm"}, // wrong function
	}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	h.finalizeStream(context.Background(), w, flusher, tc, state)

	body := w.Body.String()
	if !strings.Contains(body, "tool_choice requires function") {
		t.Errorf("expected function mismatch error, got %s", body)
	}
}

func TestFinalizeStream_NilToolConformance(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}

	tc := (*toolConformance)(nil) // no tools in request

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	// Should not panic with nil tc
	h.finalizeStream(context.Background(), w, flusher, tc, state)

	// Should still write [DONE]
	if !strings.Contains(w.Body.String(), "[DONE]") {
		t.Errorf("expected [DONE] in output, got %s", w.Body.String())
	}
}

func TestFinalizeStream_ValidConformanceNoError(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}

	tc := &toolConformance{
		Required:  true,
		ToolNames: []string{"get_weather"},
	}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
		lastProvider:   "openai",
		lastModel:      "gpt-4o",
		tokensIn:       10,
		tokensOut:      20,
		lastUsage: &schemas.BifrostLLMUsage{
			PromptTokens:     10,
			CompletionTokens: 20,
		},
	}

	// Should not panic
	h.finalizeStream(context.Background(), w, flusher, tc, state)

	body := w.Body.String()
	if !strings.Contains(body, "[DONE]") {
		t.Errorf("expected [DONE] in output, got %s", body)
	}
	// Should NOT have error chunk
	if strings.Contains(body, "tool_conformance_error") {
		t.Errorf("should not have conformance error when valid, got %s", body)
	}
}

// ---------------------------------------------------------------------------
// stream error reasons constants
// ---------------------------------------------------------------------------

func TestStreamErrorReasons(t *testing.T) {
	if streamErrClientDisconnected != "client_disconnected" {
		t.Errorf("streamErrClientDisconnected = %q, want client_disconnected", streamErrClientDisconnected)
	}
	if streamErrIdleTimeout != "stream_idle_timeout" {
		t.Errorf("streamErrIdleTimeout = %q, want stream_idle_timeout", streamErrIdleTimeout)
	}
	if streamErrToolConformance != "tool_conformance_error" {
		t.Errorf("streamErrToolConformance = %q, want tool_conformance_error", streamErrToolConformance)
	}
}

// ---------------------------------------------------------------------------
// processStreamChunk tests
// ---------------------------------------------------------------------------

func TestProcessStreamChunk_BifrostError(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := &toolConformance{}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	chunk := &schemas.BifrostStreamChunk{
		BifrostError: &schemas.BifrostError{
			Error: &schemas.ErrorField{Message: "chunk error"},
		},
	}

	h.processStreamChunk(chunk, flusher, w, tc, state)

	body := w.Body.String()
	if !strings.Contains(body, "data: ") {
		t.Errorf("expected SSE data prefix, got %s", body)
	}
	if !strings.Contains(body, "chunk error") {
		t.Errorf("expected error message, got %s", body)
	}
}

func TestProcessStreamChunk_NilBifrostChatResponse(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := &toolConformance{}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	chunk := &schemas.BifrostStreamChunk{
		BifrostChatResponse: nil,
	}

	// Should not panic and not write anything
	h.processStreamChunk(chunk, flusher, w, tc, state)

	if w.Body.Len() != 0 {
		t.Errorf("expected empty body for nil response, got %s", w.Body.String())
	}
}

func TestProcessStreamChunk_WithUsage(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	content := "Hello"
	chunk := &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Model: "gpt-4o",
			ExtraFields: schemas.BifrostResponseExtraFields{
				Provider: schemas.OpenAI,
			},
			Usage: &schemas.BifrostLLMUsage{
				PromptTokens:     10,
				CompletionTokens: 20,
				TotalTokens:      30,
			},
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
						Delta: &schemas.ChatStreamResponseChoiceDelta{
							Content: &content,
						},
					},
				},
			},
		},
	}

	h.processStreamChunk(chunk, flusher, w, tc, state)

	if state.lastProvider != "openai" {
		t.Errorf("lastProvider = %q, want openai", state.lastProvider)
	}
	if state.lastModel != "gpt-4o" {
		t.Errorf("lastModel = %q, want gpt-4o", state.lastModel)
	}
	if state.tokensIn != 10 {
		t.Errorf("tokensIn = %d, want 10", state.tokensIn)
	}
	if state.tokensOut != 20 {
		t.Errorf("tokensOut = %d, want 20", state.tokensOut)
	}
}

func TestProcessStreamChunk_ToolCalls(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := &toolConformance{
		Required:  true,
		ToolNames: []string{}, // empty, will be populated by recordToolCall
	}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	toolName := "get_weather"
	chunk := &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
						Delta: &schemas.ChatStreamResponseChoiceDelta{
							ToolCalls: []schemas.ChatAssistantMessageToolCall{
								{
									Function: schemas.ChatAssistantMessageToolCallFunction{
										Name: &toolName,
									},
								},
							},
						},
					},
				},
			},
		},
	}

	h.processStreamChunk(chunk, flusher, w, tc, state)

	if len(tc.ToolNames) != 1 {
		t.Errorf("tc.ToolNames len = %d, want 1", len(tc.ToolNames))
	}
	if tc.ToolNames[0] != "get_weather" {
		t.Errorf("tc.ToolNames[0] = %q, want get_weather", tc.ToolNames[0])
	}
}

func TestProcessStreamChunk_NilDelta(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := &toolConformance{}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	chunk := &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
						Delta: nil,
					},
				},
			},
		},
	}

	// Should not panic
	h.processStreamChunk(chunk, flusher, w, tc, state)
}

func TestProcessStreamChunk_NilChoice(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := &toolConformance{}

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	chunk := &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: nil, // nil embedded choice
				},
			},
		},
	}

	// Should not panic
	h.processStreamChunk(chunk, flusher, w, tc, state)
}

// ---------------------------------------------------------------------------
// streamSelectLoop tests
// ---------------------------------------------------------------------------

func TestStreamSelectLoop_ClientDisconnect(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	// Create context that cancels immediately
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	chunkCh := make(chan *schemas.BifrostStreamChunk)
	idle := time.NewTimer(time.Hour) // Won't fire

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	if state.err != streamErrClientDisconnected {
		t.Errorf("err = %q, want %q", state.err, streamErrClientDisconnected)
	}
}

func TestStreamSelectLoop_IdleTimeout(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	ctx := context.Background()
	chunkCh := make(chan *schemas.BifrostStreamChunk)
	idle := time.NewTimer(10 * time.Millisecond) // Fire quickly

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	if state.err != streamErrIdleTimeout {
		t.Errorf("err = %q, want %q", state.err, streamErrIdleTimeout)
	}
}

func TestStreamSelectLoop_ChunkArrival(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	ctx := context.Background()
	chunkCh := make(chan *schemas.BifrostStreamChunk)
	idle := time.NewTimer(time.Hour)

	content := "Hello"
	// Send a chunk
	go func() {
		chunkCh <- &schemas.BifrostStreamChunk{
			BifrostChatResponse: &schemas.BifrostChatResponse{
				Model: "gpt-4o",
				Choices: []schemas.BifrostResponseChoice{
					{
						ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
							Delta: &schemas.ChatStreamResponseChoiceDelta{
								Content: &content,
							},
						},
					},
				},
			},
		}
		close(chunkCh)
	}()

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	if state.err != "" {
		t.Errorf("err = %q, want empty", state.err)
	}
	if state.lastModel != "gpt-4o" {
		t.Errorf("lastModel = %q, want gpt-4o", state.lastModel)
	}
}

func TestStreamSelectLoop_ChannelClosed(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	ctx := context.Background()
	chunkCh := make(chan *schemas.BifrostStreamChunk)
	idle := time.NewTimer(time.Hour)

	// Close channel immediately
	close(chunkCh)

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	// Should exit cleanly without setting error
	if state.err != "" {
		t.Errorf("err = %q, want empty", state.err)
	}
}

func TestStreamSelectLoop_MultipleChunks(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	ctx := context.Background()
	chunkCh := make(chan *schemas.BifrostStreamChunk, 3)
	idle := time.NewTimer(time.Hour)

	content1 := "Hello"
	content2 := " world"
	// Send multiple chunks
	chunkCh <- &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
						Delta: &schemas.ChatStreamResponseChoiceDelta{Content: &content1},
					},
				},
			},
		},
	}
	chunkCh <- &schemas.BifrostStreamChunk{
		BifrostChatResponse: &schemas.BifrostChatResponse{
			Choices: []schemas.BifrostResponseChoice{
				{
					ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{
						Delta: &schemas.ChatStreamResponseChoiceDelta{Content: &content2},
					},
				},
			},
		},
	}
	close(chunkCh)

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	if state.err != "" {
		t.Errorf("err = %q, want empty", state.err)
	}
}

func TestStreamSelectLoop_GapUnderTimeoutDoesNotAbort(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	flusher := &mockFlusher{}
	tc := (*toolConformance)(nil)

	state := &streamAccumulator{
		modelRequested: "gpt-4o",
		clientID:       "client1",
		start:          time.Now(),
	}

	ctx := context.Background()
	chunkCh := make(chan *schemas.BifrostStreamChunk)
	idle := time.NewTimer(20 * time.Millisecond)

	go func() {
		content1 := "Hello"
		chunkCh <- &schemas.BifrostStreamChunk{BifrostChatResponse: &schemas.BifrostChatResponse{Choices: []schemas.BifrostResponseChoice{{ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{Delta: &schemas.ChatStreamResponseChoiceDelta{Content: &content1}}}}}}
		time.Sleep(5 * time.Millisecond)
		content2 := " world"
		chunkCh <- &schemas.BifrostStreamChunk{BifrostChatResponse: &schemas.BifrostChatResponse{Choices: []schemas.BifrostResponseChoice{{ChatStreamResponseChoice: &schemas.ChatStreamResponseChoice{Delta: &schemas.ChatStreamResponseChoiceDelta{Content: &content2}}}}}}
		close(chunkCh)
	}()

	h.streamSelectLoop(ctx, chunkCh, idle, flusher, w, tc, state)

	if state.err != "" {
		t.Fatalf("err = %q, want empty", state.err)
	}
	if state.chunks != 2 {
		t.Fatalf("chunks = %d, want 2", state.chunks)
	}
}

// ---------------------------------------------------------------------------
// logSuccessfulResponse tests (additional coverage)
// ---------------------------------------------------------------------------

func TestLogSuccessfulResponse_WithProvider(t *testing.T) {
	h := &LLMHandler{}
	resp := &schemas.BifrostChatResponse{
		Model: "gpt-4o",
		ExtraFields: schemas.BifrostResponseExtraFields{
			Provider: schemas.OpenAI,
		},
		Usage: &schemas.BifrostLLMUsage{
			PromptTokens:     10,
			CompletionTokens: 20,
			TotalTokens:      30,
		},
	}
	// Should not panic
	h.logSuccessfulResponse(context.Background(), "client1", "gpt-4o", resp, 100)
}

func TestLogSuccessfulResponse_WithThinkingTokens(t *testing.T) {
	h := &LLMHandler{}
	resp := &schemas.BifrostChatResponse{
		Model: "gpt-4o",
		ExtraFields: schemas.BifrostResponseExtraFields{
			Provider: schemas.OpenAI,
		},
		Usage: &schemas.BifrostLLMUsage{
			PromptTokens:     10,
			CompletionTokens: 20,
			TotalTokens:      30,
			CompletionTokensDetails: &schemas.ChatCompletionTokensDetails{
				ReasoningTokens: 15,
			},
		},
	}
	// Should not panic
	h.logSuccessfulResponse(context.Background(), "client1", "gpt-4o", resp, 100)
}

// ---------------------------------------------------------------------------
// Helper types and functions
// ---------------------------------------------------------------------------

// mockFlusher wraps httptest.ResponseRecorder to track Flush calls.
type mockFlusher struct {
	flushed bool
}

func (m *mockFlusher) Flush() {
	m.flushed = true
}

// ensure mockFlusher implements http.Flusher
var _ http.Flusher = (*mockFlusher)(nil)
