package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/cache"
	"github.com/stables-dev/stables/gateway/internal/dedup"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// ChatCompletion handles POST /v1/chat/completions via Bifrost.
func (h *LLMHandler) ChatCompletion(w http.ResponseWriter, r *http.Request) {
	r = withRequestID(r)
	w.Header().Set(headerXRequestID, requestIDFromContext(r.Context()))

	if !h.budget.Check(w, r) {
		return
	}

	body := readLimitedBody(w, r)
	if body == nil {
		return
	}
	defer r.Body.Close()

	var meta chatCompletionMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		writeJSONError(w, http.StatusBadRequest, errMsgInvalidJSON)
		return
	}
	if meta.Model == "" {
		if c, ok := auth.ClientFromContext(r.Context()); ok && c.DefaultModel != "" {
			meta.Model = c.DefaultModel
			body = rewriteModelInBody(body, meta.Model)
			w.Header().Set(headerXDefaultModelApplied, meta.Model)
		} else {
			writeJSONError(w, http.StatusBadRequest, errMsgModelRequired)
			return
		}
	}

	// Public model contract: bare models are not allowed
	if !isValidPublicModel(meta.Model) {
		writeJSONError(w, http.StatusBadRequest, errMsgBareModelRejected)
		return
	}

	if c, ok := auth.ClientFromContext(r.Context()); ok && len(c.AllowedModels) > 0 {
		// AllowedModels check: compare against both the full model (e.g., "openai/gpt-4o")
		// and the stripped model (e.g., "gpt-4o") since prefix stripping happens in routeRequest
		if !isModelAllowed(meta.Model, c.AllowedModels) {
			// Try stripped model
			if _, stripped, _ := resolveProviderPrefix(meta.Model); !isModelAllowed(stripped, c.AllowedModels) {
				writeJSONError(w, http.StatusForbidden, fmt.Sprintf("model %q is not allowed for this client", meta.Model))
				return
			}
		}
	}

	observerEnabled := true
	if c, ok := auth.ClientFromContext(r.Context()); ok {
		observerEnabled = c.ObserverEnabled
	}
	if h.loopDetector != nil && observerEnabled {
		clientID := clientIDFromRequest(r)
		if h.loopDetector.RecordAndCheck(clientID, body) {
			w.Header().Set(headerXCMLLoopDetected, "true")
			writeJSON(w, http.StatusTooManyRequests, map[string]interface{}{
				"error": map[string]interface{}{
					"message": errMsgLoopDetected,
					"type":    errTypeLoopDetected,
				},
			})
			return
		}
	}

	if h.retryDetector != nil {
		clientID := clientIDFromRequest(r)
		if h.retryDetector.RecordAndCheck(clientID, body) {
			w.Header().Set(headerXStablesRetry, "true")
		}
	}

	h.traceEmitter.EmitIngress(r, requestIDFromContext(r.Context()), body, meta.Model, meta.Stream)

	copilotInitiator := models.DetectCopilotInitiator(providerCopilot, body)
	if c, ok := auth.ClientFromContext(r.Context()); ok && c.CopilotInitiator != "" {
		copilotInitiator = c.CopilotInitiator
	}
	if um, ok := r.Context().Value(usageMetadataKey).(usageMetadata); ok {
		um.CopilotInitiator = copilotInitiator
		r = r.WithContext(context.WithValue(r.Context(), usageMetadataKey, um))
	} else {
		r = r.WithContext(context.WithValue(r.Context(), usageMetadataKey, usageMetadata{CopilotInitiator: copilotInitiator}))
	}

	if h.responseCache != nil && !meta.Stream {
		if cached := h.responseCache.Get(r.Context(), body); cached != nil {
			w.Header().Set(headerXCache, "HIT")
			if cached.Provider != "" {
				w.Header().Set(headerXProviderUsed, cached.Provider)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(cached.StatusCode)
			w.Write(cached.Body)
			return
		}
	}

	if h.dedupMap != nil && !meta.Stream {
		if dedupKey := dedup.HashRequest(body); dedupKey != "" {
			res, shared := h.dedupMap.Do(dedupKey, func() dedup.Result {
				rec := &responseRecorder{header: make(http.Header), code: http.StatusOK}
				h.routeRequest(rec, r, body, meta)
				return dedup.Result{
					Body:       rec.body,
					StatusCode: rec.code,
					Provider:   rec.header.Get(headerXProviderUsed),
				}
			})
			if shared {
				w.Header().Set(headerXDedup, "shared")
			}
			if res.Provider != "" {
				w.Header().Set(headerXProviderUsed, res.Provider)
			}
			if h.responseCache != nil && res.StatusCode >= 200 && res.StatusCode < 300 {
				h.responseCache.Set(r.Context(), body, &cache.Entry{
					Body:       res.Body,
					StatusCode: res.StatusCode,
					Provider:   res.Provider,
				})
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(res.StatusCode)
			w.Write(res.Body)
			return
		}
	}

	h.routeRequest(w, r, body, meta)
}

// Messages handles POST /v1/messages (Anthropic Messages API format).
func (h *LLMHandler) Messages(w http.ResponseWriter, r *http.Request) {
	r = withRequestID(r)
	w.Header().Set(headerXRequestID, requestIDFromContext(r.Context()))

	if !h.budget.Check(w, r) {
		return
	}

	body := readLimitedBody(w, r)
	if body == nil {
		return
	}
	defer r.Body.Close()

	var meta chatCompletionMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		writeJSONError(w, http.StatusBadRequest, errMsgInvalidJSON)
		return
	}
	if meta.Model == "" {
		if c, ok := auth.ClientFromContext(r.Context()); ok && c.DefaultModel != "" {
			meta.Model = c.DefaultModel
			body = rewriteModelInBody(body, meta.Model)
			w.Header().Set(headerXDefaultModelApplied, meta.Model)
		} else {
			writeJSONError(w, http.StatusBadRequest, errMsgModelRequired)
			return
		}
	}

	// Public model contract: bare models are not allowed
	if !isValidPublicModel(meta.Model) {
		writeJSONError(w, http.StatusBadRequest, errMsgBareModelRejected)
		return
	}

	if providerName, strippedModel, hasPrefix := resolveProviderPrefix(meta.Model); hasPrefix {
		meta.Model = strippedModel
		body = rewriteModelInBody(body, strippedModel)
		w.Header().Set(headerXProviderPrefixResolved, providerName)
		if r.Header.Get(headerXPreferredProvider) == "" {
			r.Header.Set(headerXPreferredProvider, providerName)
		}
	}

	body = injectAnthropicCacheControl(body, meta.Model)

	if h.engine != nil {
		h.routeViaEngine(w, r, body, meta)
		return
	}

	if preferred := r.Header.Get(headerXPreferredProvider); preferred != "" {
		if rejectIncompatiblePreferredProvider(w, preferred, meta.Model) {
			return
		}
		if h.registry != nil {
			if subProvider := h.registry.Get(preferred); subProvider != nil {
				attemptReq := withUsageMetadata(r, subProvider.Name(), integrationSubscriptionPlugin, operationMessages)
				h.handleSubProvider(w, attemptReq, subProvider, body, meta)
				return
			}
		}
	}

	h.routeViaBifrostWithProvider(w, withUsageMetadata(r, string(schemas.Anthropic), integrationBifrostAPI, operationMessages), body, meta, schemas.Anthropic)
}
