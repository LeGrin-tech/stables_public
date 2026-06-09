package handlers

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/notify"
	"github.com/stables-dev/stables/gateway/internal/providers"
)

// streamInitBodyLimit is the maximum bytes read from a non-200 stream-init body
// when checking for org-access block messages. Large enough to capture any error
// JSON payload; small enough to avoid unbounded memory use.
const streamInitBodyLimit = 4096

// handleSubProvider routes a non-streaming request through a subscription provider.
//
// This is the legacy direct path (engine == nil). It now mirrors the engine path by:
//   - checking the circuit breaker before attempting (guard against open circuits)
//   - recording hard failures (401/403, org-access blocks) via RecordHardFailure
//   - emitting structured log lines for hard failures and circuit-open rejections
func (h *LLMHandler) handleSubProvider(w http.ResponseWriter, r *http.Request, sub providers.SubProvider, body []byte, meta chatCompletionMeta) {
	start := time.Now()
	cid := clientIDFromRequest(r)

	// Guard: skip provider if circuit is open.
	// Without this check the legacy path bypasses the breaker entirely, allowing
	// hard-failed providers to keep receiving traffic indefinitely.
	if h.breaker != nil && !h.breaker.IsAvailable(sub.Name()) {
		log.Printf("[breaker] circuit OPEN for provider=%s — rejecting legacy direct request model=%s client=%s",
			sub.Name(), meta.Model, cid)
		writeJSONError(w, http.StatusServiceUnavailable, "provider circuit open")
		return
	}

	// Guard: skip provider if concurrency limit is reached.
	// This prevents a slow/degraded provider from accumulating unbounded in-flight
	// goroutines. Fast fallback: caller skips to the next provider immediately.
	if h.sema != nil {
		if !h.sema.TryAcquire(sub.Name()) {
			log.Printf("[sema] concurrency limit reached for provider=%s — rejecting legacy direct request model=%s client=%s",
				sub.Name(), meta.Model, cid)
			writeJSONError(w, http.StatusServiceUnavailable, "provider concurrency limit reached")
			return
		}
		defer h.sema.Release(sub.Name())
	}

	resp, err := sub.Execute(r.Context(), body)
	latencyMs := int(time.Since(start).Milliseconds())

	if err != nil {
		h.logUsage(r.Context(), cid, meta.Model, "", sub.Name(), latencyMs, 0, 0, err.Error(), false)
		ec := providers.ClassifyError(err)
		if h.breaker != nil {
			if ec.IsHardFailure() || providers.IsOrgAccessBlock(err.Error()) {
				reason := "error_classified_hard"
				if providers.IsOrgAccessBlock(err.Error()) {
					reason = "org_access_block"
				}
				log.Printf("[breaker] hard failure (error) provider=%s model=%s — opening circuit: %v",
					sub.Name(), meta.Model, err)
				h.breaker.RecordHardFailure(sub.Name(), reason)
			} else {
				h.breaker.RecordFailure(sub.Name())
			}
		}
		writeJSONError(w, http.StatusBadGateway, sanitizeUpstreamError(err))
		return
	}

	// HTTP-level hard failures (401/403) and org-access blocks immediately open the circuit.
	ec := providers.ClassifyHTTPStatus(resp.StatusCode)
	if h.breaker != nil {
		if ec.IsHardFailure() || providers.IsOrgAccessBlock(string(resp.Body)) {
			reason := notify.ReasonFromHTTPStatus(resp.StatusCode)
			if providers.IsOrgAccessBlock(string(resp.Body)) {
				reason = "org_access_block"
			}
			log.Printf("[breaker] hard failure (HTTP %d) provider=%s model=%s — opening circuit",
				resp.StatusCode, sub.Name(), meta.Model)
			h.breaker.RecordHardFailure(sub.Name(), reason)
		} else if ec.FallbackEligible {
			h.breaker.RecordFailure(sub.Name())
		} else {
			h.breaker.RecordSuccess(sub.Name())
		}
	}

	h.logUsage(r.Context(), cid, meta.Model, resp.Model, resp.Provider, latencyMs, 0, 0, "", false)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", resp.Provider)
	w.WriteHeader(resp.StatusCode)
	w.Write(resp.Body)
}

// SECTION: Subscription provider streaming handlers

// streamBufSize is the buffer size for reading streaming responses.
// Kept small to deliver chunks promptly without excessive memory overhead.
const streamBufSize = 4096

// streamReadResult carries a chunk or error from a streaming body read.
type streamReadResult struct {
	data []byte
	err  error
}

// handleSubProviderStream streams SSE from a subscription provider to the client.
//
// This is the legacy direct streaming path (engine == nil). It mirrors handleSubProvider by:
//   - checking the circuit breaker before attempting (guard against open circuits)
//   - recording hard failures (401/403, org-access blocks) via RecordHardFailure
//   - recording transient failures via RecordFailure
//   - emitting structured log lines for hard failures and circuit-open rejections
func (h *LLMHandler) handleSubProviderStream(w http.ResponseWriter, r *http.Request, sub providers.SubProvider, body []byte, modelRequested, clientID string, start time.Time) {
	// Guard: skip provider if circuit is open.
	// Without this check the legacy streaming path bypasses the breaker entirely,
	// allowing hard-failed providers to keep receiving streaming traffic indefinitely.
	if h.breaker != nil && !h.breaker.IsAvailable(sub.Name()) {
		log.Printf("[breaker] circuit OPEN for provider=%s — rejecting legacy stream request model=%s client=%s",
			sub.Name(), modelRequested, clientID)
		writeJSONError(w, http.StatusServiceUnavailable, "provider circuit open")
		return
	}

	// Guard: skip provider if concurrency limit is reached.
	if h.sema != nil {
		if !h.sema.TryAcquire(sub.Name()) {
			log.Printf("[sema] concurrency limit reached for provider=%s — rejecting legacy stream request model=%s client=%s",
				sub.Name(), modelRequested, clientID)
			writeJSONError(w, http.StatusServiceUnavailable, "provider concurrency limit reached")
			return
		}
		defer h.sema.Release(sub.Name())
	}

	resp, err := sub.ExecuteStream(r.Context(), body)
	if err != nil {
		latencyMs := int(time.Since(start).Milliseconds())
		h.logUsage(r.Context(), clientID, modelRequested, "", sub.Name(), latencyMs, 0, 0, err.Error(), false)
		// logUsage → recordAllMetrics already records RecordFailure for transient errors.
		// For hard failures (auth errors), escalate to RecordHardFailure which bypasses
		// the threshold and immediately opens the circuit.
		if h.breaker != nil {
			ec := providers.ClassifyError(err)
			if ec.IsHardFailure() || providers.IsOrgAccessBlock(err.Error()) {
				reason := "error_classified_hard"
				if providers.IsOrgAccessBlock(err.Error()) {
					reason = "org_access_block"
				}
				log.Printf("[breaker] hard failure (error) provider=%s model=%s — opening circuit: %v",
					sub.Name(), modelRequested, err)
				h.breaker.RecordHardFailure(sub.Name(), reason)
			}
		}
		writeJSONError(w, http.StatusBadGateway, sanitizeUpstreamError(err))
		return
	}
	defer resp.Body.Close()

	// HTTP-level hard failures (401/403) immediately open the circuit.
	// For non-200 responses the body has not yet been consumed (no streaming started),
	// so we can read it to detect org-access block messages and escalate to a hard
	// failure even when the HTTP status alone would only record a transient failure.
	ec := providers.ClassifyHTTPStatus(resp.StatusCode)
	if h.breaker != nil {
		if ec.IsHardFailure() {
			log.Printf("[breaker] hard failure (HTTP %d) provider=%s model=%s — opening circuit",
				resp.StatusCode, sub.Name(), modelRequested)
			h.breaker.RecordHardFailure(sub.Name(), notify.ReasonFromHTTPStatus(resp.StatusCode))
		} else if ec.FallbackEligible {
			h.breaker.RecordFailure(sub.Name())
		}
		// Note: success is recorded after the stream completes (below).
	}

	if resp.StatusCode != http.StatusOK {
		// Read the init body (bounded) to detect org-access blocks that arrive as
		// non-200 responses (e.g. HTTP 500 with sentinel message). Without this check
		// the breaker would only record a transient failure, allowing the provider to
		// keep receiving traffic until the threshold is reached.
		initBody, _ := io.ReadAll(io.LimitReader(resp.Body, streamInitBodyLimit))
		if h.breaker != nil && providers.IsOrgAccessBlock(string(initBody)) {
			log.Printf("[breaker] org-access block in stream-init body provider=%s model=%s — opening circuit",
				sub.Name(), modelRequested)
			h.breaker.RecordHardFailure(sub.Name(), "org_access_block")
		}
		latencyMs := int(time.Since(start).Milliseconds())
		h.logUsage(r.Context(), clientID, modelRequested, "", sub.Name(), latencyMs, 0, 0, "upstream_non_200", false)
		writeJSONError(w, http.StatusBadGateway, "upstream stream error")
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
	w.Header().Set("X-Provider-Used", resp.Provider)
	w.WriteHeader(http.StatusOK)

	readCh := make(chan streamReadResult, 1)
	go streamReader(resp.Body, readCh)

	var streamErr string
	bytesForwarded := 0
	chunksForwarded := 0
	usageParser := newStreamUsageParser()
	gracefulComplete := false
	idle := time.NewTimer(streamIdleTimeout)
	defer idle.Stop()

loop:
	for {
		select {
		case <-r.Context().Done():
			streamErr = "client_disconnected"
			break loop
		case <-idle.C:
			streamErr = "stream_idle_timeout"
			break loop
		case rr := <-readCh:
			if rr.err != nil {
				streamErr = classifyLegacyStreamError(rr.err)
				if rr.err == io.EOF || rr.err == io.ErrUnexpectedEOF || strings.Contains(strings.ToLower(rr.err.Error()), "incomplete chunked") {
					gracefulComplete = true
				}
				break loop
			}
			usageParser.Feed(rr.data)
			w.Write(rr.data)
			flusher.Flush()
			bytesForwarded += len(rr.data)
			chunksForwarded++
			idle.Reset(streamIdleTimeout)
		}
	}

	if gracefulComplete && streamErr != streamErrClientDisconnected {
		fmt.Fprintf(w, "data: [DONE]\n\n")
		flusher.Flush()
	}

	latencyMs := int(time.Since(start).Milliseconds())
	// Normalize streamErr before passing to logUsage:
	//   - "EOF" is normal stream termination, not a provider error.
	//   - "client_disconnected" is a client-side abort, not a provider fault.
	// Both should be logged as success so recordAllMetrics records RecordSuccess.
	logErr := streamErr
	if logErr == "EOF" || logErr == "client_disconnected" {
		logErr = ""
	}
	log.Printf("[stream] provider=%s req_id=%s requested_model=%s client=%s chunks=%d bytes=%d latency_ms=%d err=%s",
		resp.Provider, requestIDFromContext(r.Context()), modelRequested, clientID, chunksForwarded, bytesForwarded, latencyMs, streamErr)
	doneSource := string(doneSourceUpstream)
	if gracefulComplete {
		doneSource = string(doneSourceSynthetic)
	}
	tokensIn, tokensOut, streamHadUsage := usageParser.Tokens()
	obsCtx := setObservabilityJSON(r.Context(), buildSubProviderStreamObservability(resp.Provider, doneSource, terminalNone, tokensIn, tokensOut, streamHadUsage))
	h.logUsage(obsCtx, clientID, modelRequested, "", resp.Provider, latencyMs, tokensIn, tokensOut, logErr, false)
}

func classifyLegacyStreamError(err error) string {
	if err == nil {
		return ""
	}
	if err == io.EOF {
		return "EOF"
	}
	if err == io.ErrUnexpectedEOF || strings.Contains(strings.ToLower(err.Error()), "incomplete chunked") {
		return "incomplete_chunked_read"
	}
	return err.Error()
}

// streamReader reads from body in a goroutine and sends chunks via readCh.
// It exits when body is closed or read error occurs; the caller must drain readCh
// and close the body after the loop terminates to fully unblock this goroutine.
func streamReader(body io.Reader, readCh chan<- streamReadResult) {
	buf := make([]byte, streamBufSize)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			cp := make([]byte, n)
			copy(cp, buf[:n])
			readCh <- streamReadResult{data: cp}
		}
		if err != nil {
			readCh <- streamReadResult{err: err}
			return
		}
	}
}
