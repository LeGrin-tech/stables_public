package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/usage"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// routeViaChain iterates a resolved fallback chain (auto/mini/free mode).
// Each step specifies a provider and model(s) to try. The request body's model
// field is rewritten to the chain step's model before forwarding.
func (h *LLMHandler) routeViaChain(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, chain []routing.ChainStep, mode routing.RouterMode) {
	h.routeViaChainWithStrategy(w, r, body, meta, chain, mode, "")
}

func (h *LLMHandler) routeViaChainWithStrategy(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, chain []routing.ChainStep, mode routing.RouterMode, strategy routing.SmartStrategy) {
	h.routeViaChainWithAdvisory(w, r, newChainRoutingContext(body, meta, chain, mode, strategy, routing.AdvisoryRecommendation{}))
}

type chainRoutingContext struct {
	body          []byte
	meta          chatCompletionMeta
	chain         []routing.ChainStep
	mode          routing.RouterMode
	strategy      routing.SmartStrategy
	advisory      routing.AdvisoryRecommendation
	toolUse       bool
	toolCount     int
	toolChoice    string
	providerNames []string
	toolSkipped   []string
}

func newChainRoutingContext(body []byte, meta chatCompletionMeta, chain []routing.ChainStep, mode routing.RouterMode, strategy routing.SmartStrategy, advisory routing.AdvisoryRecommendation) *chainRoutingContext {
	return &chainRoutingContext{
		body:       body,
		meta:       meta,
		chain:      chain,
		mode:       mode,
		strategy:   strategy,
		advisory:   advisory,
		toolUse:    hasToolCalls(body),
		toolCount:  countToolCalls(body),
		toolChoice: extractToolChoice(body),
	}
}

func (h *LLMHandler) routeViaChainWithAdvisory(w http.ResponseWriter, r *http.Request, ctx *chainRoutingContext) {
	w.Header().Set(headerXRouterMode, string(ctx.mode))

	for i, step := range ctx.chain {
		if h.tryChainStep(w, r, ctx, step, i) {
			return
		}
	}

	// All steps failed or skipped — report tool-incompatibility if that's why
	h.handleExhaustedChain(w, ctx.providerNames, ctx.toolSkipped)
}

func (h *LLMHandler) tryChainStep(w http.ResponseWriter, r *http.Request, ctx *chainRoutingContext, step routing.ChainStep, index int) bool {
	if !ctx.acceptChainStep(step) {
		return false
	}

	stepModel := step.Models[0]
	stepBody := rewriteModelInBody(ctx.body, stepModel)
	// GPT-5 compatibility: rewrite max_tokens → max_completion_tokens for each
	// chain step model. The initial rewrite in routeRequest uses meta.Model (the
	// original model), so fallback steps that land on a GPT-5 family model must
	// re-apply the rewrite with the step-specific model.
	stepBody = rewriteGPT5MaxTokens(stepBody, stepModel)
	ctx.providerNames = append(ctx.providerNames, step.Provider)

	attemptReq := h.prepareChainAttemptRequest(r, ctx, step.Provider, stepModel, index)
	stepMeta := chatCompletionMeta{Model: stepModel, Stream: ctx.meta.Stream}

	if attempted, stopped := h.tryChainSubscriptionProvider(w, attemptReq, ctx, step, stepBody, stepMeta, index); attempted {
		return stopped
	}
	if attempted, stopped := h.tryChainBYOKProvider(w, attemptReq, ctx, step, stepBody, stepMeta, index); attempted {
		return stopped
	}

	// Fall back to Bifrost API provider
	h.commitChainFallbackHeaders(w, ctx.providerNames, ctx.toolSkipped)
	h.routeViaBifrost(w, attemptReq, stepBody, stepMeta)
	return true
}

func (ctx *chainRoutingContext) acceptChainStep(step routing.ChainStep) bool {
	if len(step.Models) == 0 {
		return false
	}
	stepModel := step.Models[0]
	if ctx.toolUse && !routing.SupportsToolCallsForModel(step.Provider, stepModel) {
		ctx.toolSkipped = append(ctx.toolSkipped, step.Provider)
		return false
	}
	if !routing.IsProviderModelCompatible(step.Provider, stepModel) {
		log.Printf("[routing] skipped provider=%s model=%s reason=incompatible_provider_model", step.Provider, stepModel)
		return false
	}
	return true
}

func (h *LLMHandler) prepareChainAttemptRequest(r *http.Request, ctx *chainRoutingContext, provider, model string, index int) *http.Request {
	operation := operationChatCompletions
	if strings.HasSuffix(r.URL.Path, "/messages") {
		operation = operationMessages
	}
	attemptReq := withUsageMetadata(r, provider, integrationSubscriptionPlugin, operation)
	if um, ok := attemptReq.Context().Value(usageMetadataKey).(usageMetadata); ok {
		um.RouterMode = string(ctx.mode)
		um.SmartStrategy = string(ctx.strategy)
		um.HasToolUse = ctx.toolUse
		um.ToolCallCount = ctx.toolCount
		um.ToolChoice = ctx.toolChoice
		um.ModelRouted = model
		um.FallbackChain = ctx.providerNames
		um.AttemptSeq = index + 1
		applyAdvisoryUsageMetadata(&um, ctx.advisory, provider, model)
		if index > 0 && isSemanticSubstitutionFallback(provider, model) {
			um.ProviderObservabilityJSON = `{"fallback_kind":"semantic_substitution"}`
		}
		return attemptReq.WithContext(context.WithValue(attemptReq.Context(), usageMetadataKey, um))
	}
	return attemptReq
}

func (h *LLMHandler) tryChainSubscriptionProvider(w http.ResponseWriter, attemptReq *http.Request, ctx *chainRoutingContext, step routing.ChainStep, stepBody []byte, stepMeta chatCompletionMeta, index int) (bool, bool) {
	if h.registry == nil {
		return false, false
	}
	sub := h.registry.Get(step.Provider)
	if sub == nil {
		return false, false
	}
	attemptStart := time.Now()
	if h.trySubProvider(w, attemptReq, sub, stepBody, stepMeta, index == len(ctx.chain)-1) {
		h.commitChainFallbackHeaders(w, ctx.providerNames, ctx.toolSkipped)
		return true, true
	}
	h.recordFallbackAttempt(requestIDFromContext(attemptReq.Context()), step.Provider, stepMeta.Model, index, attemptStart, ctx.providerNames)
	return true, false
}

func (h *LLMHandler) tryChainBYOKProvider(w http.ResponseWriter, attemptReq *http.Request, ctx *chainRoutingContext, step routing.ChainStep, stepBody []byte, stepMeta chatCompletionMeta, index int) (bool, bool) {
	if h.byokResolver == nil {
		return false, false
	}
	cid := clientIDFromRequest(attemptReq)
	cred, err := h.byokResolver.Resolve(attemptReq.Context(), cid, step.Provider)
	if err != nil || cred == nil {
		return false, false
	}
	proxy, proxyErr := byok.NewProxyProvider(step.Provider, cred.APIKey)
	if proxyErr != nil {
		return true, false
	}
	w.Header().Set("X-BYOK", step.Provider)
	w.Header().Set("X-BYOK-Owner", cred.Owner)
	attemptStart := time.Now()
	if h.trySubProvider(w, attemptReq, proxy, stepBody, stepMeta, index == len(ctx.chain)-1) {
		h.commitChainFallbackHeaders(w, ctx.providerNames, ctx.toolSkipped)
		return true, true
	}
	h.recordFallbackAttempt(requestIDFromContext(attemptReq.Context()), "byok-"+step.Provider, stepMeta.Model, index, attemptStart, ctx.providerNames)
	return true, false
}

func baselineChainFromClient(r *http.Request) []routing.ChainStep {
	var baseline []routing.ChainStep
	if c, ok := auth.ClientFromContext(r.Context()); ok && len(c.FallbackChain) > 0 {
		for _, fs := range c.FallbackChain {
			baseline = append(baseline, routing.ChainStep{Provider: fs.Provider, Models: fs.Models})
		}
	}
	if len(baseline) == 0 {
		baseline = routing.AutoDefaultChain
	}
	return baseline
}

func firstExecutableChainProvider(chain []routing.ChainStep, toolUse bool) string {
	for _, step := range chain {
		if len(step.Models) == 0 {
			continue
		}
		model := step.Models[0]
		if toolUse && !routing.SupportsToolCallsForModel(step.Provider, model) {
			continue
		}
		if !routing.IsProviderModelCompatible(step.Provider, model) {
			continue
		}
		return step.Provider
	}
	return ""
}

func applyAdvisoryUsageMetadata(um *usageMetadata, advisory routing.AdvisoryRecommendation, selectedProvider, selectedModel string) {
	if advisory.Classification.Complexity == "" {
		return
	}
	um.AdvisoryComplexity = string(advisory.Classification.Complexity)
	um.AdvisoryScore = advisory.Classification.Score
	um.AdvisoryRecommendedProvider = advisory.RecommendedProvider
	um.AdvisoryRecommendedModel = advisory.RecommendedModel
	um.AdvisoryIncompatibleSkippedCount = advisory.IncompatibleSkippedCount
	um.ProviderObservabilityJSON = advisoryObservabilityJSON(advisory, selectedProvider, selectedModel)
}

func advisoryObservabilityJSON(advisory routing.AdvisoryRecommendation, selectedProvider, selectedModel string) string {
	recommendationEffective := advisory.RecommendedProvider == selectedProvider && advisory.RecommendedModel == selectedModel
	payload := map[string]interface{}{
		"advisory": map[string]interface{}{
			"version":                      "v1",
			"mode":                         "recommendation_only",
			"reason":                       advisory.Classification.Reason,
			"complexity":                   advisory.Classification.Complexity,
			"score":                        advisory.Classification.Score,
			"has_tools":                    advisory.Classification.HasTools,
			"message_count":                advisory.Classification.MessageCount,
			"token_hint":                   advisory.Classification.TokenHint,
			"candidate_count":              advisory.CandidateCount,
			"recommended_provider":         advisory.RecommendedProvider,
			"recommended_model":            advisory.RecommendedModel,
			"selected_provider":            selectedProvider,
			"selected_model":               selectedModel,
			"recommendation_effective":     recommendationEffective,
			"incompatible_skipped_count":   advisory.IncompatibleSkippedCount,
			"incompatible_skipped":         advisory.IncompatibleSkipped,
			"projected_savings_confidence": "approximate",
		},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// handleExhaustedChain reports failure after all chain steps have been exhausted.
func (h *LLMHandler) handleExhaustedChain(w http.ResponseWriter, providerNames, toolSkipped []string) {
	if len(toolSkipped) > 0 && len(providerNames) == 0 {
		w.Header().Set("X-Tool-Skip", strings.Join(toolSkipped, ","))
		writeJSONError(w, http.StatusServiceUnavailable, "no tool-compatible providers in chain")
		return
	}
	if len(providerNames) > 0 {
		w.Header().Set("X-Providers-Tried", strings.Join(providerNames, ","))
	}
	writeJSONError(w, http.StatusServiceUnavailable, "all chain steps failed")
}

// commitChainFallbackHeaders sets combined fallback headers for chain routing.
func (h *LLMHandler) commitChainFallbackHeaders(w http.ResponseWriter, providerNames, toolSkipped []string) {
	if len(toolSkipped) > 0 {
		w.Header().Set("X-Tool-Skip", strings.Join(toolSkipped, ","))
	}
	h.setFallbackHeaders(w, providerNames)
}

// handleCheapFirst implements the cheap-first smart strategy: assess eligibility,
// build chain with cheap model prepended (if eligible), and route via chain.
func (h *LLMHandler) handleCheapFirst(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta) {
	eligibility := routing.AssessCheapFirstEligibility(body, meta.Stream)

	// Resolve baseline from client fallback chain or auto default
	baseline := baselineChainFromClient(r)

	chain := routing.BuildCheapFirstChain(eligibility.Eligible, baseline)
	w.Header().Set(headerXSmartStrategy, "cheap-first")
	if eligibility.Eligible {
		w.Header().Set(headerXSmartDecision, "cheap-first-eligible")
		w.Header().Set("X-Smart-Reason", "non-streaming, no tools, short text")
		w.Header().Set("X-Smart-Confidence", "high")
		if len(chain) > 0 && !usage.IsPaidProvider(chain[0].Provider) && len(baseline) > 0 && len(baseline[0].Models) > 0 {
			refCost := models.EstimateCostUSD(baseline[0].Provider, baseline[0].Models[0], 500, 500)
			if refCost > 0 {
				w.Header().Set("X-Smart-Projected-Savings-Usd", fmt.Sprintf("%.6f", refCost))
			}
		}
	} else {
		w.Header().Set(headerXSmartDecision, "cheap-first-blocked")
		w.Header().Set("X-Smart-Reason", strings.Join(eligibility.Reasons, ", "))
		w.Header().Set("X-Smart-Confidence", "low")
	}
	if len(baseline) > 0 && len(baseline[0].Models) > 0 {
		w.Header().Set("X-Smart-Baseline", baseline[0].Provider+"/"+baseline[0].Models[0])
	}
	if em := strings.TrimSpace(r.Header.Get("X-Stables-Execution-Mode")); em == executionModeSingleCallStrict && len(chain) > 1 {
		chain = chain[:1]
		w.Header().Set(headerXExecutionMode, executionModeSingleCallStrict)
	}
	h.routeViaChainWithStrategy(w, r, body, meta, chain, routing.ModeSmart, routing.StrategyCheapFirst)
}
