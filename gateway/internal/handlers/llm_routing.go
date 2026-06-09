package handlers

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/notify"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// streamIdleTimeout is the maximum time to wait between stream chunks before aborting.
// Raised from 30s to 90s to better tolerate slow provider streams and reduce false
// mid-stream truncation under bursty Copilot/Codex/agent workloads.
const streamIdleTimeout = 90 * time.Second

// routeRequest dispatches a chat completion through engine, legacy, or bifrost routing.
func (h *LLMHandler) routeRequest(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta) {
	// Provider prefix resolution: "openai/gpt-4o" → provider="openai", model="gpt-4o" (v1 parity)
	if providerName, strippedModel, hasPrefix := resolveProviderPrefix(meta.Model); hasPrefix {
		meta.Model = strippedModel
		body = rewriteModelInBody(body, strippedModel)
		w.Header().Set("X-Provider-Prefix-Resolved", providerName)
		if r.Header.Get(headerPreferredProvider) == "" {
			r.Header.Set(headerPreferredProvider, providerName)
		}
	}

	// GPT-5 compatibility: rewrite max_tokens → max_completion_tokens for OpenAI GPT-5 family.
	// GPT-5.5, GPT-5.4, GPT-5-mini reject max_tokens with HTTP 400 (verified 2026-05-07).
	body = rewriteGPT5MaxTokens(body, meta.Model)

	// Route via engine if available, else fall back to legacy routing
	if h.engine != nil {
		h.routeViaEngine(w, r, body, meta)
		return
	}

	// Legacy routing: X-Preferred-Provider header or prefix-based
	if preferred := r.Header.Get(headerPreferredProvider); preferred != "" {
		if rejectIncompatiblePreferredProvider(w, preferred, meta.Model) {
			return
		}
		if h.registry != nil {
			subProvider := h.registry.Get(preferred)
			if subProvider != nil {
				attemptReq := withUsageMetadata(r, subProvider.Name(), integrationSubscriptionPlugin, operationChatCompletions)
				h.handleSubProvider(w, attemptReq, subProvider, body, meta)
				return
			}
		}
	}

	h.routeViaBifrost(w, withUsageMetadata(r, string(modelToProvider(meta.Model)), integrationBifrostAPI, operationChatCompletions), body, meta)
}

func rejectIncompatiblePreferredProvider(w http.ResponseWriter, provider, model string) bool {
	if routing.IsProviderModelCompatible(provider, model) {
		return false
	}
	writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("provider %q does not support model %q", provider, model))
	return true
}

// trySubProvider attempts a request through a subscription provider.
// Returns true if the response was written to w (success or streaming started).
// Returns false if the provider failed pre-stream and fallback should continue.
func (h *LLMHandler) trySubProvider(w http.ResponseWriter, r *http.Request, sub providers.SubProvider, body []byte, meta chatCompletionMeta, isLast bool) bool {
	start := time.Now()
	cid := clientIDFromRequest(r)

	reqCtx, cancel := context.WithTimeout(r.Context(), getAttemptTimeout(sub.Name(), meta.Model))
	defer cancel()

	if meta.Stream {
		resp, err := sub.ExecuteStream(reqCtx, body)
		if err != nil {
			if h.logAndClassifyError(r.Context(), w, r, cid, meta, sub, start, err, isLast) {
				return true
			}
			return false
		}
		h.writeSubProviderStream(reqCtx, w, resp, meta.Model, sub.Name(), cid, start)
		return true
	}

	// Non-streaming
	resp, err := sub.Execute(reqCtx, body)
	if err != nil {
		if h.logAndClassifyError(r.Context(), w, r, cid, meta, sub, start, err, isLast) {
			return true
		}
		return false
	}

	latencyMs := int(time.Since(start).Milliseconds())

	// HTTP-level failures (5xx, 401, 403) must feed the circuit breaker immediately.
	// Without this, shared-provider failures (e.g. Meridian "organization does not have
	// access to Claude" HTTP 500) are invisible to the breaker and subsequent users
	// continue to be routed to a broken provider until the health monitor catches up.
	ec := providers.ClassifyHTTPStatus(resp.StatusCode)
	if ec.FallbackEligible {
		errMsg := sanitizeUpstreamErrorFromBody(resp.Body)
		h.logUsage(r.Context(), cid, meta.Model, resp.Model, resp.Provider, latencyMs, 0, 0, errMsg, false)
		// Hard HTTP failures (401/403) and org-access blocks immediately open the circuit.
		// Regular 5xx failures are handled by the threshold-based RecordFailure in recordAllMetrics.
		if h.breaker != nil && (ec.IsHardFailure() || providers.IsOrgAccessBlock(errMsg)) {
			reason := notify.ReasonFromHTTPStatus(resp.StatusCode)
			if providers.IsOrgAccessBlock(errMsg) {
				reason = "org_access_block"
			}
			h.breaker.RecordHardFailure(resp.Provider, reason)
		}
		if isLast || !ec.Retryable {
			// Terminal: write the upstream error to the client.
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Provider-Used", resp.Provider)
			w.WriteHeader(resp.StatusCode)
			w.Write(resp.Body)
			return true
		}
		// Non-terminal: signal caller to try next candidate.
		return false
	}

	tokensIn, tokensOut := extractTokensFromResponse(resp.Body)
	h.logUsage(r.Context(), cid, meta.Model, resp.Model, resp.Provider, latencyMs, tokensIn, tokensOut, "", false)

	forwardAnthropicRateLimitHeaders(w, resp.Headers)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", resp.Provider)
	w.WriteHeader(resp.StatusCode)
	w.Write(resp.Body)
	return true
}
