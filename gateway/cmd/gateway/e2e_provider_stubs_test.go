package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// SECTION: Provider stub builders

// An anthropic messages API stub handler that returns deterministic responses.
func NewAnthropicStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
}

// NewAnthropicStreamingStub creates a streaming stub for Anthropic.
func NewAnthropicStreamingStub(t *testing.T, events []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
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

		for _, event := range events {
			fmt.Fprintf(w, "data: %s\n\n", event)
			flusher.Flush()
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
}

// NewCodexStub creates a Codex backend stub.
func NewCodexStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
}

// NewCodexStreamingStub creates a streaming stub for Codex.
func NewCodexStreamingStub(t *testing.T, events []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/codex/responses" {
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

		for _, event := range events {
			fmt.Fprintf(w, "data: %s\n\n", event)
			flusher.Flush()
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
}

// NewOpenCodeStub creates an OpenCode stub.
func NewOpenCodeStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zen/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
}

// NewOpenCodeStreamingStub creates a streaming stub for OpenCode.
func NewOpenCodeStreamingStub(t *testing.T, chunks []string) http.Handler {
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

// NewMiniMaxStub creates a MiniMax stub.
func NewMiniMaxStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/anthropic/v1/messages" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
}

// NewMiniMaxStreamingStub creates a streaming stub for MiniMax.
func NewMiniMaxStreamingStub(t *testing.T, events []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/anthropic/v1/messages" {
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

		for _, event := range events {
			fmt.Fprintf(w, "data: %s\n\n", event)
			flusher.Flush()
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
}

// NewCopilotStub creates a Copilot stub.
func NewCopilotStub(t *testing.T, responseBody string, statusCode int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
}

// NewCopilotStreamingStub creates a streaming stub for Copilot.
func NewCopilotStreamingStub(t *testing.T, chunks []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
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

// NewOpenAIStub creates an OpenAI-compatible chat completions stub.
// It captures the raw request body for assertion and returns a deterministic response.
func NewOpenAIStub(t *testing.T, responseBody string, statusCode int) (http.Handler, *[]byte) {
	t.Helper()
	captured := new([]byte)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*captured = raw
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(responseBody))
	})
	return handler, captured
}

// NewOpenAIStreamingStub creates a streaming stub for OpenAI-compatible endpoints.
// It captures the raw request body and emits SSE chunks followed by [DONE].
func NewOpenAIStreamingStub(t *testing.T, chunks []string) (http.Handler, *[]byte) {
	t.Helper()
	captured := new([]byte)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		*captured = raw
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
	return handler, captured
}

// ChatCompletionsToolCallResponse builds an OpenAI response with a tool_calls choice.
func ChatCompletionsToolCallResponse(id, model, toolName, toolArgs string) string {
	return fmt.Sprintf(`{
		"id": "%s",
		"object": "chat.completion",
		"created": %d,
		"model": "%s",
		"choices": [{
			"index": 0,
			"message": {
				"role": "assistant",
				"content": null,
				"tool_calls": [{
					"id": "call_abc123",
					"type": "function",
					"function": {"name": "%s", "arguments": "%s"}
				}]
			},
			"finish_reason": "tool_calls"
		}],
		"usage": {"prompt_tokens": 20, "completion_tokens": 10, "total_tokens": 30}
	}`, id, time.Now().Unix(), model, toolName, toolArgs)
}

// SECTION: Error stubs

// NewFailingStub always returns an error.
func NewFailingStub(t *testing.T, statusCode int, errorBody string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		w.Write([]byte(errorBody))
	})
}

// NewSlowStub delays before responding.
func NewSlowStub(t *testing.T, responseBody string, delay time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(delay)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(responseBody))
	})
}

// SECTION: Response builders

// AnthropicMessagesResponse builds a minimal Anthropic messages API response.
func AnthropicMessagesResponse(id, model, content string) string {
	return fmt.Sprintf(`{
		"id": "%s",
		"type": "message",
		"role": "assistant",
		"model": "%s",
		"content": [{"type": "text", "text": "%s"}],
		"stop_reason": "end_turn",
		"usage": {"input_tokens": 10, "output_tokens": 5}
	}`, id, model, content)
}

// AnthropicStreamingEvents builds streaming SSE events for Anthropic.
func AnthropicStreamingEvents(id string, model string, texts []string) []string {
	var events []string
	// message_start
	events = append(events, fmt.Sprintf(`{"type": "message_start", "message": {"id": "%s", "type": "message", "role": "assistant", "model": "%s", "content": [], "stop_reason": null, "usage": {"input_tokens": 10, "output_tokens": 0}}}`, id, model))
	// content_block_start
	events = append(events, fmt.Sprintf(`{"type": "content_block_start", "index": 0, "content_block": {"type": "text", "text": ""}}`))
	// content_block_delta for each text
	for _, text := range texts {
		events = append(events, fmt.Sprintf(`{"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "%s"}}`, text))
	}
	// content_block_stop
	events = append(events, `{"type": "content_block_stop", "index": 0}`)
	// message_delta with usage
	events = append(events, fmt.Sprintf(`{"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": %d}}`, len(texts)))
	// message_stop
	events = append(events, `{"type": "message_stop"}`)
	return events
}

// ChatCompletionsResponse builds a standard OpenAI chat completions response.
func ChatCompletionsResponse(id, model, content string) string {
	return fmt.Sprintf(`{
		"id": "%s",
		"object": "chat.completion",
		"created": %d,
		"model": "%s",
		"choices": [{
			"index": 0,
			"message": {"role": "assistant", "content": "%s"},
			"finish_reason": "stop"
		}],
		"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
	}`, id, time.Now().Unix(), model, content)
}

// ChatCompletionsStreamingChunk builds a streaming chunk.
func ChatCompletionsStreamingChunk(id, model, delta string, index int) string {
	// Returns compact single-line JSON for SSE event data field
	return fmt.Sprintf(`{"id":"%s","object":"chat.completion.chunk","created":%d,"model":"%s","choices":[{"index":%d,"delta":{"content":"%s"},"finish_reason":null}]}`, id, time.Now().Unix(), model, index, delta)
}

// ChatCompletionsDoneChunk builds the final streaming chunk with finish_reason.
func ChatCompletionsDoneChunk(id, model, finishReason string) string {
	return fmt.Sprintf(`{
		"id": "%s",
		"object": "chat.completion.chunk",
		"created": %d,
		"model": "%s",
		"choices": [{"index": 0, "delta": {}, "finish_reason": "%s"}]
	}`, id, time.Now().Unix(), model, finishReason)
}

// CodexStreamingEvents builds streaming SSE events for Codex backend.
func CodexStreamingEvents(id, model, text string) []string {
	splitAt := 5
	if len(text) < 5 {
		splitAt = len(text)
	}
	return []string{
		fmt.Sprintf(`{"event": "response.created", "data": {"response": {"id": "%s", "model": "%s", "status": "in_progress"}}}`, id, model),
		fmt.Sprintf(`{"event": "response.output_text.delta", "data": {"delta": "%s"}}`, text[:splitAt]),
		fmt.Sprintf(`{"event": "response.output_text.delta", "data": {"delta": "%s"}}`, text[splitAt:]),
		fmt.Sprintf(`{"event": "response.completed", "data": {"response": {"id": "%s", "model": "%s", "status": "completed", "usage": {"input_tokens": 10, "output_tokens": 5}}}}`, id, model),
	}
}

// SECTION: Request validation helpers

// ValidateAnthropicRequest validates that a request body is valid JSON and has required fields.
func ValidateAnthropicRequest(body io.Reader) (bool, string) {
	data, err := io.ReadAll(body)
	if err != nil {
		return false, "failed to read body"
	}
	var req map[string]interface{}
	if err := json.Unmarshal(data, &req); err != nil {
		return false, "invalid JSON"
	}
	if _, ok := req["model"]; !ok {
		return false, "missing model field"
	}
	if _, ok := req["messages"]; !ok {
		return false, "missing messages field"
	}
	return true, ""
}

// ExtractRequestModel extracts the model from a request body.
func ExtractRequestModel(body []byte) string {
	var req struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	return strings.TrimPrefix(req.Model, "anthropic/")
}
