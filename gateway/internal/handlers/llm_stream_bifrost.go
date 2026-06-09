package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
)

// SECTION: Stream error reasons

const (
	streamErrClientDisconnected = "client_disconnected"
	streamErrIdleTimeout        = "stream_idle_timeout"
	streamErrToolConformance    = "tool_conformance_error"
)

// routeViaBifrost sends a request through Bifrost core (API providers).
func (h *LLMHandler) routeViaBifrost(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta) {
	h.routeViaBifrostWithProvider(w, r, body, meta, modelToProvider(meta.Model))
}

// routeViaBifrostWithProvider sends through Bifrost with an explicit provider override.
func (h *LLMHandler) routeViaBifrostWithProvider(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, provider schemas.ModelProvider) {
	reqBody := body
	if provider == schemas.Gemini {
		reqBody = sanitizeGeminiToolSchemas(body)
	}

	bifrostReq := &schemas.BifrostChatRequest{
		Provider:       provider,
		Model:          meta.Model,
		RawRequestBody: reqBody,
	}

	ctx := schemas.NewBifrostContext(r.Context(), time.Now().Add(getAttemptTimeout(string(provider), meta.Model)))
	defer ctx.Cancel()
	ctx.SetValue(schemas.BifrostContextKeyUseRawRequestBody, true)

	cid := clientIDFromRequest(r)
	start := time.Now()

	if meta.Stream {
		h.handleStream(r.Context(), ctx, w, bifrostReq, meta.Model, cid, start)
		return
	}

	h.deliverNonStreamResponse(w, r, ctx, bifrostReq, meta.Model, cid, start)
}

// deliverNonStreamResponse handles the non-streaming Bifrost response path.
// Extracted to avoid duplication between routeViaBifrost and routeViaBifrostWithProvider.
func (h *LLMHandler) deliverNonStreamResponse(w http.ResponseWriter, r *http.Request, ctx *schemas.BifrostContext, bifrostReq *schemas.BifrostChatRequest, model, clientID string, start time.Time) {
	resp, bifrostErr := h.gateway.ChatCompletionRequest(ctx, bifrostReq)
	latencyMs := int(time.Since(start).Milliseconds())

	if bifrostErr != nil {
		h.logBifrostError(r.Context(), clientID, model, bifrostErr, latencyMs)
		writeBifrostError(w, bifrostErr)
		return
	}

	h.logSuccessfulResponse(r.Context(), clientID, model, resp, latencyMs)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", string(resp.ExtraFields.Provider))
	json.NewEncoder(w).Encode(resp)
}

// logBifrostError logs usage for a Bifrost error response.
func (h *LLMHandler) logBifrostError(ctx context.Context, clientID, model string, bifrostErr *schemas.BifrostError, latencyMs int) {
	errMsg := ""
	if bifrostErr.Error != nil {
		errMsg = bifrostErr.Error.Message
	}
	h.logUsage(ctx, clientID, model, "", string(bifrostErr.ExtraFields.Provider), latencyMs, 0, 0, errMsg, false)
}

// logSuccessfulResponse logs usage for a successful Bifrost response.
func (h *LLMHandler) logSuccessfulResponse(ctx context.Context, clientID, model string, resp *schemas.BifrostChatResponse, latencyMs int) {
	obsCtx := setObservabilityJSON(ctx, buildObservabilityJSON(string(resp.ExtraFields.Provider), resp.Model, resp.Usage))
	obsCtx = setCacheTokens(obsCtx, resp.Usage)
	h.logUsage(obsCtx, clientID, model, resp.Model, string(resp.ExtraFields.Provider), latencyMs,
		safeTokenCount(resp.Usage, true), safeTokenCount(resp.Usage, false), "", hadThinkingTokens(resp.Usage))
}

// handleStream streams a Bifrost response to the client via SSE.
func (h *LLMHandler) handleStream(reqCtx context.Context, ctx *schemas.BifrostContext, w http.ResponseWriter, req *schemas.BifrostChatRequest, modelRequested, clientID string, start time.Time) {
	ch, bifrostErr := h.gateway.ChatCompletionStreamRequest(ctx, req)
	if bifrostErr != nil {
		writeBifrostError(w, bifrostErr)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	streamState := &streamAccumulator{
		modelRequested: modelRequested,
		clientID:       clientID,
		start:          start,
	}

	tc := parseToolConformance(req.RawRequestBody)
	idle := time.NewTimer(streamIdleTimeout)
	defer idle.Stop()

	h.streamSelectLoop(reqCtx, ch, idle, flusher, w, tc, streamState)

	h.finalizeStream(reqCtx, w, flusher, tc, streamState)
}

// streamSelectLoop runs the stream select loop, extracted for testability.
// chunkCh provides stream chunks, idle is the timer for idle detection.
func (h *LLMHandler) streamSelectLoop(reqCtx context.Context, chunkCh <-chan *schemas.BifrostStreamChunk, idle *time.Timer, flusher http.Flusher, w http.ResponseWriter, tc *toolConformance, state *streamAccumulator) {
	for {
		select {
		case <-reqCtx.Done():
			state.err = streamErrClientDisconnected
		case <-idle.C:
			state.err = streamErrIdleTimeout
		case chunk, ok := <-chunkCh:
			if !ok {
				return
			}
			idle.Reset(streamIdleTimeout)
			h.processStreamChunk(chunk, flusher, w, tc, state)
		}
		if state.err != "" {
			return
		}
	}
}

// streamAccumulator holds state accumulated during streaming.
type streamAccumulator struct {
	modelRequested string
	clientID       string
	start          time.Time

	lastProvider string
	lastModel    string
	tokensIn     int
	tokensOut    int
	lastUsage    *schemas.BifrostLLMUsage
	err          string
	chunks       int
	bytes        int
}

// processStreamChunk handles a single stream chunk, writing SSE data to the client.
func (h *LLMHandler) processStreamChunk(chunk *schemas.BifrostStreamChunk, flusher http.Flusher, w http.ResponseWriter, tc *toolConformance, state *streamAccumulator) {
	if chunk.BifrostError != nil {
		data, err := json.Marshal(chunk.BifrostError)
		if err != nil {
			data = []byte(fmt.Sprintf(`{"error":{"message":"streaming chunk marshal error"}}`))
		}
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		return
	}

	if chunk.BifrostChatResponse == nil {
		return
	}

	resp := chunk.BifrostChatResponse
	state.lastProvider = string(resp.ExtraFields.Provider)
	if resp.Model != "" {
		state.lastModel = resp.Model
	}
	if resp.Usage != nil {
		state.lastUsage = resp.Usage
		state.tokensIn = resp.Usage.PromptTokens
		state.tokensOut = resp.Usage.CompletionTokens
	}

	if tc != nil {
		for _, choice := range resp.Choices {
			if choice.ChatStreamResponseChoice == nil || choice.Delta == nil {
				continue
			}
			for _, call := range choice.Delta.ToolCalls {
				if call.Function.Name != nil {
					tc.recordToolCall(*call.Function.Name)
				}
			}
		}
	}

	data, err := json.Marshal(resp)
	if err != nil {
		data = []byte(fmt.Sprintf(`{"error":{"message":"streaming response marshal error"}}`))
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
	flusher.Flush()
	state.chunks++
	state.bytes += len(data)
}

// finalizeStream writes final SSE chunks and logs usage after stream completes.
func (h *LLMHandler) finalizeStream(reqCtx context.Context, w http.ResponseWriter, flusher http.Flusher, tc *toolConformance, state *streamAccumulator) {
	if errMsg := tc.validate(); errMsg != "" {
		fmt.Fprintf(w, "data: %s\n\n", toolConformanceErrorChunk(errMsg))
		flusher.Flush()
		if state.err == "" {
			state.err = streamErrToolConformance
		}
	}

	fmt.Fprintf(w, "data: [DONE]\n\n")
	flusher.Flush()

	latencyMs := int(time.Since(state.start).Milliseconds())
	obsCtx := setObservabilityJSON(reqCtx, buildObservabilityJSON(state.lastProvider, state.lastModel, state.lastUsage))
	obsCtx = setCacheTokens(obsCtx, state.lastUsage)
	log.Printf("[stream] provider=%s req_id=%s requested_model=%s client=%s chunks=%d bytes=%d latency_ms=%d err=%s",
		state.lastProvider, requestIDFromContext(reqCtx), state.modelRequested, state.clientID, state.chunks, state.bytes, latencyMs, state.err)
	h.logUsage(obsCtx, state.clientID, state.modelRequested, state.lastModel, state.lastProvider,
		latencyMs, state.tokensIn, state.tokensOut, state.err, hadThinkingTokens(state.lastUsage))
}
