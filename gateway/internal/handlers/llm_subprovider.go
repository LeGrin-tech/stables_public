package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// streamDoneSource classifies how the stream terminal [DONE] was produced.
type streamDoneSource string

const (
	doneSourceUpstream  streamDoneSource = "upstream_done"
	doneSourceSynthetic streamDoneSource = "synthetic_done"
	doneSourceError     streamDoneSource = "error_no_content"
)

// streamTerminalError classifies the terminal error class for diagnostics.
type streamTerminalError string

const (
	terminalNone              streamTerminalError = "none"
	terminalEOF               streamTerminalError = "eof"
	terminalUnexpectedEOF     streamTerminalError = "unexpected_eof"
	terminalIncompleteChunked streamTerminalError = "incomplete_chunked"
	terminalScannerError      streamTerminalError = "scanner_error"
	terminalWriteError        streamTerminalError = "write_error"
	terminalOther             streamTerminalError = "other"
)

// classifyTerminalError maps a stream read error to a streamTerminalError class.
func classifyTerminalError(err error) streamTerminalError {
	if err == nil {
		return terminalNone
	}
	if err == io.EOF {
		return terminalEOF
	}
	if err == io.ErrUnexpectedEOF {
		return terminalUnexpectedEOF
	}
	if strings.Contains(strings.ToLower(err.Error()), "incomplete chunked") {
		return terminalIncompleteChunked
	}
	return terminalOther
}

// writeSubProviderStream streams SSE from a subscription provider to the client.
//
// Terminal classification rules (Codex incident fix):
//   - If the upstream stream ends with incomplete chunked / unexpected EOF
//     BEFORE any content bytes are forwarded, emit an explicit error SSE event
//     instead of a synthetic [DONE]. Silent empty success is the incident root cause.
//   - If content was already forwarded, tolerate late truncation and emit [DONE]
//     (preserves existing behavior for partial-but-useful streams).
//   - Plain EOF with no content is also treated as an error (anomalous: a healthy
//     Codex stream always sends [DONE] via the translator before EOF).
func (h *LLMHandler) writeSubProviderStream(reqCtx context.Context, w http.ResponseWriter, resp *providers.ProxyStreamResponse, modelRequested, providerName, clientID string, start time.Time) {
	defer resp.Body.Close()

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming not supported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Provider-Used", resp.Provider)
	w.WriteHeader(http.StatusOK)

	idle := time.NewTimer(streamIdleTimeout)
	defer idle.Stop()
	bytesForwarded := 0
	chunksForwarded := 0
	usageParser := newStreamUsageParser()
	streamErr := ""
	var termErr streamTerminalError = terminalNone
	readCh := make(chan streamReadResult, 1)
	go streamReader(resp.Body, readCh)

	// eofLike tracks whether the terminal error is an EOF-class error
	// (io.EOF, io.ErrUnexpectedEOF, incomplete chunked). Used to decide
	// whether to emit [DONE] or an error event based on content forwarded.
	eofLike := false

loop:
	for {
		select {
		case <-reqCtx.Done():
			streamErr = streamErrClientDisconnected
			break loop
		case <-idle.C:
			streamErr = streamErrIdleTimeout
			break loop
		case rr := <-readCh:
			if rr.err != nil {
				streamErr = classifyLegacyStreamError(rr.err)
				termErr = classifyTerminalError(rr.err)
				eofLike = (termErr == terminalEOF || termErr == terminalUnexpectedEOF || termErr == terminalIncompleteChunked)
				break loop
			}
			if len(rr.data) > 0 {
				usageParser.Feed(rr.data)
				if _, werr := w.Write(rr.data); werr != nil {
					// Client disconnected mid-stream; stop relaying immediately.
					streamErr = streamErrClientDisconnected
					termErr = terminalWriteError
					break loop
				}
				flusher.Flush()
				bytesForwarded += len(rr.data)
				chunksForwarded++
			}
			idle.Reset(streamIdleTimeout)
		}
	}

	// Determine done_source and emit appropriate terminal event.
	//
	// Incident fix: only emit synthetic [DONE] when content was already forwarded.
	// If the stream ended with an EOF-class error before any content, emit an
	// explicit error SSE event so clients receive an explicit failure
	// instead of an empty success that triggers a silent retry.
	var doneSource streamDoneSource
	switch {
	case streamErr == streamErrClientDisconnected:
		// Client disconnected — no terminal event needed.
		doneSource = doneSourceError

	case eofLike && chunksForwarded > 0:
		// Content was forwarded before truncation — tolerate and close gracefully.
		doneSource = doneSourceSynthetic
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()

	case eofLike && chunksForwarded == 0:
		// INCIDENT CASE: stream ended with EOF/incomplete-chunked before any content.
		// Emit explicit error SSE so clients receive a failure signal.
		doneSource = doneSourceError
		writeStreamErrorSSE(w, flusher, providerName, modelRequested, streamErr)

	case streamErr == "":
		// Normal termination (upstream sent [DONE] and closed cleanly).
		doneSource = doneSourceUpstream

	default:
		// Other errors (idle timeout, scanner error, etc.) — no [DONE].
		doneSource = doneSourceError
	}

	latencyMs := int(time.Since(start).Milliseconds())
	// Normalize streamErr for logUsage (metrics/billing):
	//   - "EOF" with content forwarded is normal termination — not a provider error.
	//   - "client_disconnected" is a client-side abort — not a provider fault.
	// EXCEPTION: eofLike with zero content forwarded is the incident case — keep the
	// error visible in logUsage so operator dashboards and usage records reflect the
	// failure rather than silently recording a success.
	logErr := streamErr
	if (logErr == "EOF" || logErr == streamErrClientDisconnected) && !(eofLike && chunksForwarded == 0) {
		logErr = ""
	}
	log.Printf("[stream] provider=%s req_id=%s requested_model=%s client=%s chunks=%d bytes=%d latency_ms=%d err=%s done_source=%s terminal_error=%s",
		providerName, requestIDFromContext(reqCtx), modelRequested, clientID,
		chunksForwarded, bytesForwarded, latencyMs, streamErr,
		string(doneSource), string(termErr))
	tokensIn, tokensOut, streamHadUsage := usageParser.Tokens()
	obsCtx := setObservabilityJSON(reqCtx, buildSubProviderStreamObservability(providerName, string(doneSource), termErr, tokensIn, tokensOut, streamHadUsage))
	h.logUsage(obsCtx, clientID, modelRequested, "", providerName, latencyMs, tokensIn, tokensOut, logErr, false)
}

// writeStreamErrorSSE emits an OpenAI-compatible error SSE event for stream
// terminal failures. Matches the error-SSE pattern used elsewhere in the gateway.
func writeStreamErrorSSE(w http.ResponseWriter, flusher http.Flusher, provider, model, errClass string) {
	errPayload := map[string]interface{}{
		"error": map[string]interface{}{
			"message": fmt.Sprintf("upstream stream terminated unexpectedly: %s", errClass),
			"type":    "stream_error",
			"code":    "upstream_stream_error",
			"param":   nil,
			"metadata": map[string]interface{}{
				"provider":       provider,
				"model":          model,
				"terminal_error": errClass,
			},
		},
	}
	data, err := json.Marshal(errPayload)
	if err != nil {
		// Fallback: emit minimal error line
		fmt.Fprintf(w, "data: {\"error\":{\"message\":\"upstream stream error\",\"type\":\"stream_error\"}}\n\n")
		flusher.Flush()
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
	flusher.Flush()
}
