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
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// routeViaEngine uses the routing engine to select candidates and tries them with fallback.
// Non-streaming: retries on failure until a provider succeeds or all candidates exhausted.
// Streaming: retry only before first byte (per STREAMING-CONTRACT.md).
func (h *LLMHandler) routeViaEngine(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta) {
	mode, strategy := routing.ResolveRouterMode(meta.Model)

	// CML execution context headers (v1 parity: cml-headers.js)
	cml := parseCMLHeaders(r)
	if cml.ForceModel != "" {
		meta.Model = cml.ForceModel
		mode = routing.ModeDirect
		strategy = ""
		w.Header().Set("X-CML-Force-Model-Applied", cml.ForceModel)
	}
	if cml.Strategy != "" && mode == routing.ModeSmart {
		if resolved, ok := resolveCMLStrategy(cml.Strategy); ok {
			strategy = resolved
			w.Header().Set("X-CML-Strategy-Applied", cml.Strategy)
		}
	}
	r = withCMLContext(r, cml)

	// Chain-based modes (auto/mini/free): resolve a fallback chain and iterate it
	if mode == routing.ModeAuto || mode == routing.ModeMini || mode == routing.ModeFree {
		var clientChain []routing.ChainStep
		if mode == routing.ModeAuto {
			if c, ok := auth.ClientFromContext(r.Context()); ok {
				for _, fs := range c.FallbackChain {
					clientChain = append(clientChain, routing.ChainStep{
						Provider: fs.Provider,
						Models:   fs.Models,
					})
				}
			}
		}
		chain := routing.ResolveChain(mode, clientChain)
		if len(chain) == 0 {
			writeJSONError(w, http.StatusServiceUnavailable, errMsgNoChainForRouterMode)
			return
		}
		if isSingleCallStrict(cml) && len(chain) > 1 {
			chain = chain[:1]
			w.Header().Set(headerXExecutionMode, executionModeSingleCallStrict)
		}
		h.routeViaChain(w, r, body, meta, chain, mode)
		return
	}

	// Smart cheap-first: assess eligibility and build chain
	if mode == routing.ModeSmart && strategy == routing.StrategyCheapFirst {
		strategyDisabled := false
		if h.smartConfig != nil {
			cfg := h.smartConfig.GetConfig()
			if !cfg.IsStrategyEnabled("cheap-first") {
				strategyDisabled = true
			}
		}
		if strategyDisabled {
			w.Header().Set(headerXSmartDecision, "cheap-first-disabled")
			w.Header().Set("X-Smart-Reason", "strategy disabled in config")
			writeJSONError(w, http.StatusServiceUnavailable, "smart cheap-first strategy disabled")
			return
		} else {
			h.handleCheapFirst(w, r, body, meta)
			return
		}
	}

	// Smart advisory also checks config
	if mode == routing.ModeSmart && strategy == routing.StrategyAdvisory {
		if h.smartConfig != nil {
			cfg := h.smartConfig.GetConfig()
			if !cfg.IsStrategyEnabled("advisory") {
				h.handleDisabledAdvisoryBaseline(w, r, body, meta, cml)
				return
			}
		}
	}

	toolUse := hasToolCalls(body)

	if mode == routing.ModeSmart && strategy == routing.StrategyAdvisory {
		h.handleAdvisoryRecommendationOnly(w, r, body, meta, toolUse, cml)
		return
	}

	routingReq := routing.RoutingRequest{
		Model:             meta.Model,
		PreferredProvider: r.Header.Get("X-Preferred-Provider"),
		Mode:              mode,
		Strategy:          strategy,
		BodySize:          len(body), // used for minimax token-limit demotion
		HasTools:          toolUse,   // tool payloads have higher token density
	}

	// Direct mode: user explicitly named a model/provider — allow TypeAPI providers.
	// This is intentional routing, not implicit paid fallback.
	if mode == routing.ModeDirect {
		routingReq.PaidFallback = true
		if meta.Model == "gpt-5.5" && w.Header().Get(headerXProviderPrefixResolved) != "" && routingReq.PreferredProvider != "" {
			routingReq.AllowedProviders = []string{routingReq.PreferredProvider}
		}
	}

	if mode == routing.ModeSmart && strategy == routing.StrategyAdvisory {
		routingReq.PaidFallback = false
	}

	candidates := h.engine.SelectAll(routingReq)
	if len(candidates) == 0 {
		writeJSONError(w, http.StatusServiceUnavailable, "no available providers")
		return
	}

	// Tiny-model intent assessment strategy
	if strategy == routing.StrategyTinyModel {
		w.Header().Set("X-Smart-Strategy-Action", "tiny-model-assessment")

		// Heuristic fallback if LLM client not yet injected into handler
		classification := routing.ClassifyRequest(body, toolUse)

		// If TinyModel logic was fully wired, we would do:
		// res, err := h.tinyModel.Classify(ctx, extractUserMessage(body))
		// if err == nil { classification.Complexity = res.Complexity }

		candidates = routing.AdvisorySelectAll(candidates, classification)
	}

	// Advisory strategy: reorder candidates based on request complexity
	if strategy == routing.StrategyAdvisory {
		classification := routing.ClassifyRequest(body, toolUse)
		if cml.MinTier >= 0 {
			classification = applyMinTierFloor(classification, cml.MinTier)
		}
		candidates = routing.AdvisorySelectAll(candidates, classification)
		w.Header().Set("X-Advisory-Complexity", string(classification.Complexity))
		w.Header().Set("X-Advisory-Score", fmt.Sprintf("%.3f", classification.Score))
		w.Header().Set("X-Smart-Confidence", "approximate")
	}

	w.Header().Set(headerXRouterMode, string(mode))
	if strategy != "" {
		w.Header().Set(headerXSmartStrategy, string(strategy))
	}
	if len(candidates) > 0 {
		w.Header().Set(headerXSmartPrimaryTarget, candidates[0].Name)
	}

	h.tryCandidates(w, r, body, meta, candidates, mode, strategy, toolUse)
}

func (h *LLMHandler) handleAdvisoryRecommendationOnly(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, toolUse bool, cml cmlContext) {
	baseline := baselineChainFromClient(r)
	if len(baseline) == 0 {
		writeJSONError(w, http.StatusServiceUnavailable, errMsgNoChainForRouterMode)
		return
	}
	if isSingleCallStrict(cml) && len(baseline) > 1 {
		baseline = baseline[:1]
		w.Header().Set(headerXExecutionMode, executionModeSingleCallStrict)
	}

	classification := routing.ClassifyRequest(body, toolUse)
	if cml.MinTier >= 0 {
		classification = applyMinTierFloor(classification, cml.MinTier)
	}
	recommendation := routing.RecommendFromChain(baseline, classification)

	w.Header().Set(headerXRouterMode, string(routing.ModeSmart))
	w.Header().Set(headerXSmartStrategy, string(routing.StrategyAdvisory))
	if w.Header().Get(headerXSmartDecision) == "" {
		w.Header().Set(headerXSmartDecision, "recommendation-only")
	}
	w.Header().Set("X-Smart-Confidence", "approximate")
	w.Header().Set("X-Advisory-Complexity", string(classification.Complexity))
	w.Header().Set("X-Advisory-Score", fmt.Sprintf("%.3f", classification.Score))
	w.Header().Set("X-Advisory-Recommended-Provider", recommendation.RecommendedProvider)
	w.Header().Set("X-Advisory-Recommended-Model", recommendation.RecommendedModel)
	if primary := firstExecutableChainProvider(baseline, toolUse); primary != "" {
		w.Header().Set(headerXSmartPrimaryTarget, primary)
	}

	h.routeViaChainWithAdvisory(w, r, newChainRoutingContext(body, meta, baseline, routing.ModeSmart, routing.StrategyAdvisory, recommendation))
}

func (h *LLMHandler) handleDisabledAdvisoryBaseline(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, cml cmlContext) {
	baseline := baselineChainFromClient(r)
	if len(baseline) == 0 {
		writeJSONError(w, http.StatusServiceUnavailable, errMsgNoChainForRouterMode)
		return
	}
	if isSingleCallStrict(cml) && len(baseline) > 1 {
		baseline = baseline[:1]
		w.Header().Set(headerXExecutionMode, executionModeSingleCallStrict)
	}

	w.Header().Set(headerXRouterMode, string(routing.ModeSmart))
	w.Header().Set(headerXSmartStrategy, string(routing.StrategyAdvisory))
	w.Header().Set(headerXSmartDecision, "disabled-baseline")
	w.Header().Set("X-Smart-Reason", "strategy disabled in config")
	if primary := firstExecutableChainProvider(baseline, hasToolCalls(body)); primary != "" {
		w.Header().Set(headerXSmartPrimaryTarget, primary)
	}

	h.routeViaChain(w, r, body, meta, baseline, routing.ModeSmart)
}

// attemptContext bundles parameters for candidate attempts to reduce function param count.
type attemptContext struct {
	meta          chatCompletionMeta
	body          []byte
	mode          routing.RouterMode
	strategy      routing.SmartStrategy
	toolUse       bool
	toolCount     int
	toolChoice    string
	fallbackChain []string
	engineSkipped []string
	candidates    []routing.ProviderEntry
	stopped       bool
}

func (h *LLMHandler) tryCandidates(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, candidates []routing.ProviderEntry, mode routing.RouterMode, strategy routing.SmartStrategy, toolUse bool) {
	// Parallel Judge strategy: special handling
	if strategy == routing.StrategyParallelJudge && len(candidates) >= 2 {
		h.handleParallelJudge(w, r, body, meta, candidates[:2])
		return
	}

	ctx := attemptContext{
		meta:          meta,
		body:          body,
		mode:          mode,
		strategy:      strategy,
		toolUse:       toolUse,
		toolCount:     countToolCalls(body),
		toolChoice:    extractToolChoice(body),
		fallbackChain: []string{},
		engineSkipped: []string{},
		candidates:    candidates,
	}

	for i, candidate := range candidates {
		h.attemptCandidate(w, r, &ctx, candidate, i)
		if ctx.stopped {
			return
		}
	}

	h.handleExhaustedCandidates(w, ctx.fallbackChain, ctx.engineSkipped)
}

// attemptCandidate tries a single routing candidate.
func (h *LLMHandler) attemptCandidate(w http.ResponseWriter, r *http.Request, ctx *attemptContext, candidate routing.ProviderEntry, index int) {
	if !routing.IsProviderModelCompatible(candidate.Name, ctx.meta.Model) {
		ctx.engineSkipped = append(ctx.engineSkipped, candidate.Name)
		log.Printf("[routing] skipped provider=%s model=%s reason=incompatible_provider_model", candidate.Name, ctx.meta.Model)
		return
	}
	if ctx.toolUse && !routing.SupportsToolCallsForModel(candidate.Name, ctx.meta.Model) {
		ctx.engineSkipped = append(ctx.engineSkipped, candidate.Name)
		return
	}

	ctx.fallbackChain = append(ctx.fallbackChain, candidate.Name)
	attemptReq := h.prepareCandidateRequest(r, candidate, ctx, index)

	if h.trySubscriptionProvider(w, attemptReq, candidate, ctx, index) {
		return
	}
	// For registry-backed candidates (subscription or paid API plugins like minimax)
	// that failed, return early so the loop tries the next candidate instead of
	// falling through to Bifrost (which would 502 for providers not in Bifrost).
	if candidate.Type == routing.TypeSubscription || (h.registry != nil && h.registry.Get(candidate.Name) != nil) {
		return
	}
	if h.tryBYOKProvider(w, attemptReq, candidate, ctx, index) {
		return
	}

	// Default: route through Bifrost.
	h.commitFallbackHeaders(w, ctx.fallbackChain, ctx.engineSkipped)
	h.routeViaBifrost(w, attemptReq, ctx.body, ctx.meta)
	// Bifrost always writes a terminal response; mark stopped so the outer
	// loop does not call handleExhaustedCandidates and double-write.
	ctx.stopped = true
}

// prepareCandidateRequest builds the enriched request for a candidate attempt.
func (h *LLMHandler) prepareCandidateRequest(r *http.Request, candidate routing.ProviderEntry, ctx *attemptContext, index int) *http.Request {
	operation := "chat.completions"
	if strings.HasSuffix(r.URL.Path, "/messages") {
		operation = "messages"
	}
	integrationPath := "bifrost_api"
	if candidate.Type == routing.TypeSubscription || (h.registry != nil && h.registry.Get(candidate.Name) != nil) {
		integrationPath = "subscription_plugin"
	}

	attemptReq := withUsageMetadata(r, candidate.Name, integrationPath, operation)
	if um, ok := attemptReq.Context().Value(usageMetadataKey).(usageMetadata); ok {
		um.RouterMode = string(ctx.mode)
		um.SmartStrategy = string(ctx.strategy)
		um.HasToolUse = ctx.toolUse
		um.ToolCallCount = ctx.toolCount
		um.ToolChoice = ctx.toolChoice
		um.ModelRouted = ctx.meta.Model
		um.FallbackChain = ctx.fallbackChain
		um.AttemptSeq = index + 1
		if index > 0 && isSemanticSubstitutionFallback(candidate.Name, ctx.meta.Model) {
			um.ProviderObservabilityJSON = `{"fallback_kind":"semantic_substitution"}`
		}
		return attemptReq.WithContext(context.WithValue(attemptReq.Context(), usageMetadataKey, um))
	}
	return attemptReq
}

// trySubscriptionProvider attempts a registry provider; returns true if request was handled.
// This handles both TypeSubscription and TypeAPI candidates that are registered as local plugins
// (e.g. minimax, which is paid/TypeAPI but routes through the registry plugin, not Bifrost).
func (h *LLMHandler) trySubscriptionProvider(w http.ResponseWriter, attemptReq *http.Request, candidate routing.ProviderEntry, ctx *attemptContext, index int) bool {
	if h.registry == nil {
		return false
	}
	sub := h.registry.Get(candidate.Name)
	if sub == nil {
		return false
	}

	attemptStart := time.Now()
	lastAttempt := index == len(ctx.candidates)-1
	if h.trySubProvider(w, attemptReq, sub, ctx.body, ctx.meta, lastAttempt) {
		h.commitFallbackHeaders(w, ctx.fallbackChain, ctx.engineSkipped)
		ctx.stopped = true
		return true
	}
	h.recordFallbackAttempt(requestIDFromContext(attemptReq.Context()), candidate.Name, ctx.meta.Model, index, attemptStart, ctx.fallbackChain)
	return false
}

// tryBYOKProvider attempts BYOK credential resolution; returns true if request was handled.
func (h *LLMHandler) tryBYOKProvider(w http.ResponseWriter, attemptReq *http.Request, candidate routing.ProviderEntry, ctx *attemptContext, index int) bool {
	if h.byokResolver == nil {
		return false
	}
	cid := clientIDFromRequest(attemptReq)
	cred, err := h.byokResolver.Resolve(attemptReq.Context(), cid, candidate.Name)
	if err != nil || cred == nil {
		return false
	}

	proxy, proxyErr := byok.NewProxyProvider(candidate.Name, cred.APIKey)
	if proxyErr != nil {
		return false
	}

	w.Header().Set("X-BYOK", candidate.Name)
	w.Header().Set("X-BYOK-Owner", cred.Owner)
	attemptStart := time.Now()
	lastAttempt := index == len(ctx.candidates)-1

	if h.trySubProvider(w, attemptReq, proxy, ctx.body, ctx.meta, lastAttempt) {
		h.commitFallbackHeaders(w, ctx.fallbackChain, ctx.engineSkipped)
		ctx.stopped = true
		return true
	}
	h.recordFallbackAttempt(requestIDFromContext(attemptReq.Context()), "byok-"+candidate.Name, ctx.meta.Model, index, attemptStart, ctx.fallbackChain)
	return false
}

// handleExhaustedCandidates reports failure after all candidates have been tried.
func (h *LLMHandler) handleExhaustedCandidates(w http.ResponseWriter, fallbackChain, engineToolSkipped []string) {
	if len(engineToolSkipped) > 0 && len(fallbackChain) == 0 {
		w.Header().Set("X-Tool-Skip", strings.Join(engineToolSkipped, ","))
		writeJSONError(w, http.StatusServiceUnavailable, "no tool-compatible providers available")
		return
	}
	if len(fallbackChain) > 0 {
		w.Header().Set("X-Providers-Tried", strings.Join(fallbackChain, ","))
	}
	writeJSONError(w, http.StatusServiceUnavailable, "all providers failed")
}

// commitFallbackHeaders sets combined fallback headers after a successful provider match.
func (h *LLMHandler) commitFallbackHeaders(w http.ResponseWriter, fallbackChain, engineToolSkipped []string) {
	if len(engineToolSkipped) > 0 {
		w.Header().Set("X-Tool-Skip", strings.Join(engineToolSkipped, ","))
	}
	h.setFallbackHeaders(w, fallbackChain)
}

func (h *LLMHandler) handleParallelJudge(w http.ResponseWriter, r *http.Request, body []byte, meta chatCompletionMeta, candidates []routing.ProviderEntry) {
	w.Header().Set("X-Smart-Strategy-Action", "parallel-judge")
	// (Integration: Implementation of parallel calls and judge would go here)
	// For MVP, we'll try the first candidate and log the strategy.
	h.tryCandidates(w, r, body, meta, candidates, routing.ModeSmart, "parallel-judge-fallback", false)
}

func extractUserMessage(body []byte) string {
	var req struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	// Use manual parsing if json not imported, or ensure encoding/json is present.
	// handlers package usually has it.
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			return req.Messages[i].Content
		}
	}
	return ""
}
