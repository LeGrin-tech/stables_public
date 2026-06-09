package handlers

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
)

// ---------------------------------------------------------------------------
// Types
// ---------------------------------------------------------------------------

// chatStreamChunk represents a single OpenAI Chat Completions SSE chunk.
type chatStreamChunk struct {
	ID      string             `json:"id"`
	Model   string             `json:"model"`
	Choices []chatStreamChoice `json:"choices"`
	Usage   *chatUsage         `json:"usage,omitempty"`
}

type chatStreamChoice struct {
	Index        int             `json:"index"`
	Delta        chatStreamDelta `json:"delta"`
	FinishReason string          `json:"finish_reason"`
}

type chatStreamDelta struct {
	Role      string               `json:"role"`
	Content   string               `json:"content"`
	ToolCalls []chatStreamToolCall `json:"tool_calls,omitempty"`
}

// chatStreamToolCall represents a single tool call entry in a streaming delta.
type chatStreamToolCall struct {
	Index    int                    `json:"index"`
	ID       string                 `json:"id,omitempty"`
	Type     string                 `json:"type,omitempty"`
	Function chatStreamToolCallFunc `json:"function,omitempty"`
}

type chatStreamToolCallFunc struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// responsesSSEEvent is a single Responses API SSE event.
type responsesSSEEvent struct {
	Type string
	Data string // JSON payload
}

// Format serialises the event to SSE wire format: "event: <type>\ndata: <json>\n\n"
func (e responsesSSEEvent) Format() string {
	return fmt.Sprintf("event: %s\ndata: %s\n\n", e.Type, e.Data)
}

// ---------------------------------------------------------------------------
// SSE event name constants (S1192: avoid duplicated string literals)
// ---------------------------------------------------------------------------

const (
	sseEventOutputItemAdded = "response.output_item.added"
	sseEventOutputItemDone  = "response.output_item.done"
	sseEventCompleted       = "response.completed"
)

// ---------------------------------------------------------------------------
// Validation
// ---------------------------------------------------------------------------

// validateResponsesStreamRequest returns an error if the streaming request
// contains features that are not supported for streaming.
// EVO-18: tools and tool_choice are now allowed (single tool-call streaming supported).
func validateResponsesStreamRequest(req *responsesRequest) error {
	if req.Reasoning != nil {
		return fmt.Errorf("reasoning is not supported for streaming responses (unsupported_streaming_feature)")
	}
	return nil
}

// ---------------------------------------------------------------------------
// Event builders
// ---------------------------------------------------------------------------

func buildResponseCreatedEvent(id, model string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"id":     id,
		"model":  model,
		"object": "response",
		"status": "in_progress",
	})
	return responsesSSEEvent{Type: "response.created", Data: string(data)}
}

func buildResponseDoneEvent(id, model, status string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"id":     id,
		"model":  model,
		"object": "response",
		"status": status,
	})
	return responsesSSEEvent{Type: "response.done", Data: string(data)}
}

func buildOutputItemAddedEvent(itemIndex int) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"type":   "message",
			"status": "in_progress",
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemAdded, Data: string(data)}
}

func buildContentPartAddedEvent(itemIndex, contentIndex int) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"output_index": itemIndex,
		"part": map[string]interface{}{
			"index":        contentIndex,
			"type":         "content_part",
			"content_type": "text",
		},
	})
	return responsesSSEEvent{Type: "response.content_part.added", Data: string(data)}
}

func buildContentPartAddedEventWithID(responseID string, itemIndex, contentIndex int) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"part": map[string]interface{}{
			"index":        contentIndex,
			"type":         "content_part",
			"content_type": "text",
		},
	})
	return responsesSSEEvent{Type: "response.content_part.added", Data: string(data)}
}

func buildTextDeltaEvent(itemIndex, contentIndex int, delta string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"item_index":    itemIndex,
		"content_index": contentIndex,
		"delta":         delta,
	})
	return responsesSSEEvent{Type: "response.output_text.delta", Data: string(data)}
}

func buildTextDoneEvent(itemIndex, contentIndex int, text string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"item_index":    itemIndex,
		"content_index": contentIndex,
		"text":          text,
	})
	return responsesSSEEvent{Type: "response.output_text.done", Data: string(data)}
}

func buildContentPartDoneEvent(itemIndex, contentIndex int) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"output_index": itemIndex,
		"part": map[string]interface{}{
			"index": contentIndex,
			"type":  "content_part",
		},
	})
	return responsesSSEEvent{Type: "response.content_part.done", Data: string(data)}
}

func buildOutputItemDoneEvent(itemIndex int, itemID string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"id": itemID,
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemDone, Data: string(data)}
}

func buildResponseCompletedEvent(responseID, model, itemID, fullText string, usage *chatUsage) responsesSSEEvent {
	var usageMap interface{}
	if usage != nil {
		usageMap = map[string]interface{}{
			"input_tokens":  usage.PromptTokens,
			"output_tokens": usage.CompletionTokens,
		}
	} else {
		usageMap = map[string]interface{}{
			"input_tokens":  0,
			"output_tokens": 0,
		}
	}
	data, _ := json.Marshal(map[string]interface{}{
		"response": map[string]interface{}{
			"id":     responseID,
			"model":  model,
			"status": "completed",
			"usage":  usageMap,
			"output": []interface{}{
				map[string]interface{}{
					"id":   itemID,
					"type": "message",
					"role": "assistant",
					"content": []interface{}{
						map[string]interface{}{
							"type": "text",
							"text": fullText,
						},
					},
				},
			},
		},
	})
	return responsesSSEEvent{Type: sseEventCompleted, Data: string(data)}
}

func buildResponseErrorEvent(code, message string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"code":    code,
		"message": message,
		"error": map[string]interface{}{
			"code":    code,
			"message": message,
		},
	})
	return responsesSSEEvent{Type: "response.error", Data: string(data)}
}

// ---------------------------------------------------------------------------
// Chunk conversion
// ---------------------------------------------------------------------------

// convertChatChunkToResponsesEvent converts a single Chat SSE chunk to a
// Responses API SSE event. Returns nil event (no error) for empty-choices chunks.
func convertChatChunkToResponsesEvent(chunk *chatStreamChunk) (*responsesSSEEvent, error) {
	if len(chunk.Choices) == 0 {
		return nil, nil
	}
	choice := chunk.Choices[0]
	if choice.FinishReason != "" {
		ev := buildTextDoneEvent(0, 0, "")
		return &ev, nil
	}
	if choice.Delta.Content == "" {
		return nil, nil
	}
	ev := buildTextDeltaEvent(0, 0, choice.Delta.Content)
	return &ev, nil
}

// ---------------------------------------------------------------------------
// Text accumulation
// ---------------------------------------------------------------------------

// accumulateTextDeltas joins all non-empty delta strings.
func accumulateTextDeltas(chunks []string) string {
	var sb strings.Builder
	for _, c := range chunks {
		sb.WriteString(c)
	}
	return sb.String()
}

// ---------------------------------------------------------------------------
// Streaming handler
// ---------------------------------------------------------------------------

// handleStream processes a streaming Responses API request.
// It calls the upstream chat handler with stream:true, converts the Chat SSE
// stream to Responses API SSE events, and writes them to w.
func (h *ResponsesHandler) handleStream(w http.ResponseWriter, r *http.Request, req *responsesRequest) {
	// Build upstream chat request with stream:true and stream_options to capture usage.
	chatBody := convertResponsesAPIToChat(req)
	chatBody["stream"] = true
	chatBody["stream_options"] = map[string]interface{}{"include_usage": true}
	chatJSON, err := json.Marshal(chatBody)
	if err != nil {
		writeUnsupportedStreamingError(w, "failed to marshal chat request")
		return
	}

	chatReq, _ := http.NewRequestWithContext(r.Context(), http.MethodPost, "/v1/chat/completions", bytes.NewReader(chatJSON))
	chatReq.Header = r.Header.Clone()
	chatReq.Header.Set("Content-Type", "application/json")

	// Use a pipe so the upstream chat handler can write incrementally while
	// we read and forward SSE events without buffering the entire response.
	pr, pw := io.Pipe()
	upstreamWriter := &pipeResponseWriter{header: make(http.Header), pw: pw, ready: make(chan struct{})}

	go func() {
		h.chatHandler(upstreamWriter, chatReq)
		// Ensure ready is always signalled (handles handlers that never write).
		upstreamWriter.closeOnce.Do(func() { close(upstreamWriter.ready) })
		pw.CloseWithError(io.EOF)
	}()

	// Wait for the upstream to write its status code (first Write call sets it).
	// pipeResponseWriter signals readiness via a channel.
	upstreamWriter.waitReady()

	if upstreamWriter.code != http.StatusOK {
		// Upstream error before stream started — drain pipe and pass through.
		body, _ := io.ReadAll(pr)
		pr.Close()
		for k, vs := range upstreamWriter.header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(upstreamWriter.code)
		w.Write(body) //nolint:errcheck
		return
	}

	// Generate stable IDs
	responseID := "resp_" + generateID()
	itemID := "item_" + generateID()
	model := req.Model

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	flusher, canFlush := w.(http.Flusher)

	writeEvent := func(ev responsesSSEEvent) {
		fmt.Fprint(w, ev.Format())
		if canFlush {
			flusher.Flush()
		}
	}

	// Emit lifecycle preamble
	writeEvent(buildResponseCreatedEventWithID(responseID, model))

	// Parse upstream SSE stream — detect tool-call vs text path
	type streamMode int
	const (
		modeUnknown streamMode = iota
		modeText
		modeToolCall
	)

	mode := modeUnknown
	var deltas []string
	var streamError *responsesSSEEvent
	var streamUsage *chatUsage

	// Tool-call state
	var tcCallID, tcFuncName string
	var tcArgDeltas []string

	// Use a 1 MiB scanner buffer to handle large SSE lines (avoids 64 KiB limit).
	const maxScannerBuf = 1 << 20 // 1 MiB
	scanner := bufio.NewScanner(pr)
	scanner.Buffer(make([]byte, maxScannerBuf), maxScannerBuf)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}

		// Try to parse as error chunk
		var errChunk struct {
			Error *struct {
				Message string `json:"message"`
				Code    string `json:"code"`
				Type    string `json:"type"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(payload), &errChunk); err == nil && errChunk.Error != nil {
			code := errChunk.Error.Code
			if code == "" {
				code = errChunk.Error.Type
			}
			if code == "" {
				code = "server_error"
			}
			ev := buildResponseErrorEvent(code, errChunk.Error.Message)
			streamError = &ev
			break
		}

		var chunk chatStreamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		// Capture usage from the final usage-only chunk (choices is empty).
		if chunk.Usage != nil {
			streamUsage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]

		// Detect parallel tool calls (index > 0) — fail loud
		if len(choice.Delta.ToolCalls) > 0 {
			for _, tc := range choice.Delta.ToolCalls {
				if tc.Index > 0 {
					ev := buildResponseErrorEventWithID(responseID,
						buildResponseErrorEvent("unsupported_streaming_feature",
							"parallel tool calls are not supported for streaming responses").Data)
					streamError = &ev
					break
				}
			}
			if streamError != nil {
				break
			}
		}

		// Determine mode from first meaningful chunk
		if mode == modeUnknown {
			if len(choice.Delta.ToolCalls) > 0 {
				mode = modeToolCall
				// Emit tool-call preamble
				tc := choice.Delta.ToolCalls[0]
				tcCallID = tc.ID
				tcFuncName = tc.Function.Name
				writeEvent(buildFunctionCallOutputItemAddedEvent(responseID, 0, itemID, tcFuncName, tcCallID))
				// First chunk may already carry argument fragment
				if tc.Function.Arguments != "" {
					tcArgDeltas = append(tcArgDeltas, tc.Function.Arguments)
					writeEvent(buildFunctionCallArgsDeltaEvent(responseID, itemID, 0, tc.Function.Arguments))
				}
			} else if choice.Delta.Content != "" {
				mode = modeText
				// Emit text preamble
				writeEvent(buildOutputItemAddedEventWithID(responseID, 0, itemID))
				writeEvent(buildContentPartAddedEventWithID(responseID, 0, 0))
				deltas = append(deltas, choice.Delta.Content)
				writeEvent(buildTextDeltaEventWithResponseID(responseID, itemID, 0, 0, choice.Delta.Content))
			}
			continue
		}

		// Subsequent chunks — route by mode
		if mode == modeToolCall {
			if len(choice.Delta.ToolCalls) > 0 {
				tc := choice.Delta.ToolCalls[0]
				if tc.Function.Arguments != "" {
					tcArgDeltas = append(tcArgDeltas, tc.Function.Arguments)
					writeEvent(buildFunctionCallArgsDeltaEvent(responseID, itemID, 0, tc.Function.Arguments))
				}
			}
			// finish_reason=tool_calls means done — handled after loop
		} else if mode == modeText {
			if choice.Delta.Content != "" {
				deltas = append(deltas, choice.Delta.Content)
				writeEvent(buildTextDeltaEventWithResponseID(responseID, itemID, 0, 0, choice.Delta.Content))
			}
		}
	}

	if streamError != nil {
		writeEvent(*streamError)
		return
	}

	// Check for scanner-level errors (e.g. oversized line exceeding buffer).
	// Silently completing after a scanner failure would be misleading.
	if err := scanner.Err(); err != nil {
		ev := buildResponseErrorEvent("scanner_error", "upstream SSE stream read error: "+err.Error())
		writeEvent(ev)
		return
	}

	// Emit epilogue based on mode
	if mode == modeToolCall {
		fullArgs := accumulateTextDeltas(tcArgDeltas)
		writeEvent(buildFunctionCallArgsDoneEvent(responseID, itemID, 0, fullArgs))
		writeEvent(buildFunctionCallOutputItemDoneEvent(responseID, 0, itemID, tcFuncName, tcCallID, fullArgs))
		writeEvent(buildResponseCompletedEventWithFunctionCallAndUsage(responseID, model, itemID, tcFuncName, tcCallID, fullArgs, streamUsage))
	} else if mode == modeText {
		// Text path — at least one content chunk was received.
		fullText := accumulateTextDeltas(deltas)
		writeEvent(buildContentPartDoneEventWithResponseID(responseID, 0, 0))
		writeEvent(buildOutputItemDoneEventWithResponseID(responseID, 0, itemID))
		writeEvent(buildResponseCompletedEventFullWithUsage(responseID, model, itemID, fullText, streamUsage))
	} else {
		// modeUnknown: upstream sent only keepalive/control/usage-only chunks —
		// no content was produced. Emitting response.completed with empty text
		// would silently mislead callers; emit an actionable error instead.
		ev := buildResponseErrorEventWithID(responseID,
			buildResponseErrorEvent("no_content", "upstream stream produced no content chunks").Data)
		writeEvent(ev)
	}
}

// ---------------------------------------------------------------------------
// Event builders with response_id (for stable ID tests)
// ---------------------------------------------------------------------------

func buildResponseCreatedEventWithID(responseID, model string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id": responseID,
		"response": map[string]interface{}{
			"id":     responseID,
			"model":  model,
			"object": "response",
			"status": "in_progress",
		},
	})
	return responsesSSEEvent{Type: "response.created", Data: string(data)}
}

func buildOutputItemAddedEventWithID(responseID string, itemIndex int, itemID string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"id":     itemID,
			"type":   "message",
			"status": "in_progress",
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemAdded, Data: string(data)}
}

func buildTextDeltaEventWithResponseID(responseID, itemID string, itemIndex, contentIndex int, delta string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":   responseID,
		"item_id":       itemID,
		"item_index":    itemIndex,
		"content_index": contentIndex,
		"delta":         delta,
	})
	return responsesSSEEvent{Type: "response.output_text.delta", Data: string(data)}
}

func buildTextDoneEventWithResponseID(responseID, itemID string, itemIndex, contentIndex int, text string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":   responseID,
		"item_id":       itemID,
		"item_index":    itemIndex,
		"content_index": contentIndex,
		"text":          text,
	})
	return responsesSSEEvent{Type: "response.output_text.done", Data: string(data)}
}

func buildContentPartDoneEventWithResponseID(responseID string, itemIndex, contentIndex int) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"part": map[string]interface{}{
			"index": contentIndex,
			"type":  "content_part",
		},
	})
	return responsesSSEEvent{Type: "response.content_part.done", Data: string(data)}
}

func buildOutputItemDoneEventWithResponseID(responseID string, itemIndex int, itemID string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"id": itemID,
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemDone, Data: string(data)}
}

func buildResponseCompletedEventFull(responseID, model, itemID, fullText string) responsesSSEEvent {
	return buildResponseCompletedEventFullWithUsage(responseID, model, itemID, fullText, nil)
}

func buildResponseCompletedEventFullWithUsage(responseID, model, itemID, fullText string, usage *chatUsage) responsesSSEEvent {
	usageMap := usageToMap(usage)
	data, _ := json.Marshal(map[string]interface{}{
		"response_id": responseID,
		"response": map[string]interface{}{
			"id":     responseID,
			"model":  model,
			"status": "completed",
			"usage":  usageMap,
			"output": []interface{}{
				map[string]interface{}{
					"id":   itemID,
					"type": "message",
					"role": "assistant",
					"content": []interface{}{
						map[string]interface{}{
							"type": "text",
							"text": fullText,
						},
					},
				},
			},
		},
	})
	return responsesSSEEvent{Type: sseEventCompleted, Data: string(data)}
}

func buildResponseErrorEventWithID(responseID, originalData string) responsesSSEEvent {
	// Parse original error data and add response_id
	var errPayload map[string]interface{}
	if err := json.Unmarshal([]byte(originalData), &errPayload); err != nil {
		errPayload = map[string]interface{}{"error": map[string]interface{}{"code": "server_error", "message": "unknown error"}}
	}
	errPayload["response_id"] = responseID
	data, _ := json.Marshal(errPayload)
	return responsesSSEEvent{Type: "response.error", Data: string(data)}
}

// ---------------------------------------------------------------------------
// Error response helpers
// ---------------------------------------------------------------------------

func writeUnsupportedStreamingError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]interface{}{
			"code":    "unsupported_streaming_feature",
			"message": msg,
		},
	})
}

// ---------------------------------------------------------------------------
// Tool-call event builders (EVO-18)
// ---------------------------------------------------------------------------

// buildFunctionCallOutputItemAddedEvent emits response.output_item.added for a function call.
func buildFunctionCallOutputItemAddedEvent(responseID string, itemIndex int, itemID, funcName, callID string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"id":      itemID,
			"type":    "function_call",
			"status":  "in_progress",
			"name":    funcName,
			"call_id": callID,
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemAdded, Data: string(data)}
}

// buildFunctionCallArgsDeltaEvent emits response.function_call_arguments.delta.
func buildFunctionCallArgsDeltaEvent(responseID, itemID string, itemIndex int, delta string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"item_id":      itemID,
		"output_index": itemIndex,
		"delta":        delta,
	})
	return responsesSSEEvent{Type: "response.function_call_arguments.delta", Data: string(data)}
}

// buildFunctionCallArgsDoneEvent emits response.function_call_arguments.done.
func buildFunctionCallArgsDoneEvent(responseID, itemID string, itemIndex int, arguments string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"item_id":      itemID,
		"output_index": itemIndex,
		"arguments":    arguments,
	})
	return responsesSSEEvent{Type: "response.function_call_arguments.done", Data: string(data)}
}

// buildFunctionCallOutputItemDoneEvent emits response.output_item.done for a function call.
func buildFunctionCallOutputItemDoneEvent(responseID string, itemIndex int, itemID, funcName, callID, arguments string) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id":  responseID,
		"output_index": itemIndex,
		"item": map[string]interface{}{
			"id":        itemID,
			"type":      "function_call",
			"status":    "completed",
			"name":      funcName,
			"call_id":   callID,
			"arguments": arguments,
		},
	})
	return responsesSSEEvent{Type: sseEventOutputItemDone, Data: string(data)}
}

// buildResponseCompletedEventWithFunctionCall emits response.completed for a function call output.
func buildResponseCompletedEventWithFunctionCall(responseID, model, itemID, funcName, callID, arguments string) responsesSSEEvent {
	return buildResponseCompletedEventWithFunctionCallAndUsage(responseID, model, itemID, funcName, callID, arguments, nil)
}

// buildResponseCompletedEventWithFunctionCallAndUsage emits response.completed for a function call output with usage.
func buildResponseCompletedEventWithFunctionCallAndUsage(responseID, model, itemID, funcName, callID, arguments string, usage *chatUsage) responsesSSEEvent {
	data, _ := json.Marshal(map[string]interface{}{
		"response_id": responseID,
		"response": map[string]interface{}{
			"id":     responseID,
			"model":  model,
			"status": "completed",
			"usage":  usageToMap(usage),
			"output": []interface{}{
				map[string]interface{}{
					"id":        itemID,
					"type":      "function_call",
					"name":      funcName,
					"call_id":   callID,
					"arguments": arguments,
				},
			},
		},
	})
	return responsesSSEEvent{Type: sseEventCompleted, Data: string(data)}
}

// usageToMap converts a chatUsage pointer to a Responses API usage map.
// If usage is nil, returns zeroed counts (usage field is always present).
func usageToMap(usage *chatUsage) map[string]interface{} {
	if usage != nil {
		return map[string]interface{}{
			"input_tokens":  usage.PromptTokens,
			"output_tokens": usage.CompletionTokens,
		}
	}
	return map[string]interface{}{
		"input_tokens":  0,
		"output_tokens": 0,
	}
}

// ---------------------------------------------------------------------------
// ID generation
// ---------------------------------------------------------------------------

// generateID returns a monotonically increasing hex ID, safe for concurrent use.
func generateID() string {
	return fmt.Sprintf("%x", atomic.AddUint64(&idCounterVal, 1))
}

var idCounterVal uint64

// ---------------------------------------------------------------------------
// pipeResponseWriter — incremental http.ResponseWriter backed by io.Pipe
// ---------------------------------------------------------------------------

// pipeResponseWriter implements http.ResponseWriter by writing to an io.PipeWriter.
// It signals readiness (status code set) via a channel so the caller can check
// the upstream status before committing SSE headers to the client.
// Always construct with ready: make(chan struct{}).
type pipeResponseWriter struct {
	header    http.Header
	pw        *io.PipeWriter
	code      int
	ready     chan struct{}
	closeOnce sync.Once
}

func (p *pipeResponseWriter) Header() http.Header {
	return p.header
}

func (p *pipeResponseWriter) WriteHeader(code int) {
	p.code = code
	p.closeOnce.Do(func() { close(p.ready) })
}

func (p *pipeResponseWriter) Write(b []byte) (int, error) {
	// If WriteHeader was never called, default to 200 and signal ready.
	if p.code == 0 {
		p.code = http.StatusOK
		p.closeOnce.Do(func() { close(p.ready) })
	}
	return p.pw.Write(b)
}

// waitReady blocks until WriteHeader or the first Write has been called.
func (p *pipeResponseWriter) waitReady() {
	<-p.ready
}

// Flush implements http.Flusher. The pipe is unbuffered so writes are already
// immediately visible to the reader; this is a no-op but satisfies the interface.
func (p *pipeResponseWriter) Flush() {
	// Intentional no-op: io.Pipe is unbuffered, so every Write is immediately
	// visible to the reader without an explicit flush.
}
