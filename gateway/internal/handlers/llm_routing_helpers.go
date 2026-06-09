package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

const (
	headerPreferredProvider = "X-Preferred-Provider"
	headerTokenExpired      = "X-Token-Expired"
)

// anthropicRateLimitHeaders mirrors v1 coordinator.js rl5h/rl7d/overage headers (for operator visibility).
var anthropicRateLimitHeaders = []string{
	"Anthropic-Ratelimit-Unified-5h-Utilization",
	"Anthropic-Ratelimit-Unified-7d-Utilization",
	"Anthropic-Ratelimit-Unified-Overage-Utilization",
	"Anthropic-Ratelimit-Requests-Limit",
	"Anthropic-Ratelimit-Requests-Remaining",
	"Anthropic-Ratelimit-Requests-Reset",
	"Anthropic-Ratelimit-Tokens-Limit",
	"Anthropic-Ratelimit-Tokens-Remaining",
	"Anthropic-Ratelimit-Tokens-Reset",
}

// rewriteModelInBody replaces the "model" field in a JSON request body.
func rewriteModelInBody(body []byte, newModel string) []byte {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body
	}
	req["model"] = newModel
	out, err := json.Marshal(req)
	if err != nil {
		return body
	}
	return out
}

// rewriteGPT5MaxTokens rewrites max_tokens → max_completion_tokens for OpenAI GPT-5 family models.
// GPT-5 family (gpt-5.5, gpt-5.4, gpt-5-mini, etc.) rejects max_tokens with HTTP 400;
// the correct parameter is max_completion_tokens (verified via live paid calls, 2026-05-07).
//
// Rules:
//   - Only applies when model name starts with "gpt-5" (stripped, no provider prefix).
//   - If max_completion_tokens is already present, it is preserved; max_tokens is still removed.
//   - If max_tokens is absent, body is returned unchanged.
//   - All other fields (stream, tools, tool_choice, messages, etc.) are preserved.
func rewriteGPT5MaxTokens(body []byte, model string) []byte {
	if !strings.HasPrefix(model, "gpt-5") {
		return body
	}
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body
	}
	maxTokens, hasMaxTokens := req["max_tokens"]
	if !hasMaxTokens {
		return body
	}
	// Preserve existing max_completion_tokens; only inject from max_tokens if absent.
	if _, hasMaxCompletion := req["max_completion_tokens"]; !hasMaxCompletion {
		req["max_completion_tokens"] = maxTokens
	}
	delete(req, "max_tokens")
	out, err := json.Marshal(req)
	if err != nil {
		return body
	}
	return out
}

// knownProviderPrefixes maps v1 provider/model prefixes to provider names.
// When a model is sent as "openai/gpt-4o", the prefix selects the provider
// and the stripped model ("gpt-4o") is forwarded upstream.
var knownProviderPrefixes = []string{
	"meridian", "codex", "openai", "copilot",
	"gemini", "opencode", "openrouter",
	"minimax", "claude-max", "bedrock",
}

// resolveProviderPrefix splits "provider/model" into (provider, strippedModel, true)
// or returns ("", model, false) if no known prefix matches.
func resolveProviderPrefix(model string) (string, string, bool) {
	for _, p := range knownProviderPrefixes {
		if strings.HasPrefix(model, p+"/") {
			return p, strings.TrimPrefix(model, p+"/"), true
		}
	}
	return "", model, false
}

// isValidPublicModel checks if a model string follows the public contract:
// - "router/..." forms (router modes) are valid
// - "provider/model" forms (known prefixes) are valid
// - bare models are NOT valid (no inference)
func isValidPublicModel(model string) bool {
	// Router modes are always valid
	if strings.HasPrefix(model, "router/") {
		return true
	}
	// Provider/model format is valid if it has a known provider prefix
	_, _, hasPrefix := resolveProviderPrefix(model)
	return hasPrefix
}

// modelToProvider maps model name to Bifrost provider via prefix.
func modelToProvider(model string) schemas.ModelProvider {
	switch {
	case strings.HasPrefix(model, "claude-"):
		return schemas.Anthropic
	case strings.HasPrefix(model, "gemini-"):
		return schemas.Gemini
	case strings.Contains(model, "/"):
		// Models with "/" are OpenRouter-style (e.g. "anthropic/claude-3-opus")
		return schemas.OpenRouter
	default:
		return schemas.OpenAI
	}
}

// cmlContext holds parsed CML execution context headers (v1 parity: cml-headers.js).
type cmlContext struct {
	AgentName     string
	AgentRole     string
	EVOContext    string
	Strategy      string
	ForceModel    string
	MinTier       int
	ExecutionMode string
}

// parseCMLHeaders extracts CML execution context from request headers.
func parseCMLHeaders(r *http.Request) cmlContext {
	minTier := -1
	if raw := strings.TrimSpace(r.Header.Get("X-CML-Min-Tier")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 2 {
			minTier = v
		}
	}
	return cmlContext{
		AgentName:     strings.TrimSpace(r.Header.Get("X-Agent-Name")),
		AgentRole:     strings.TrimSpace(r.Header.Get("X-Agent-Role")),
		EVOContext:    strings.TrimSpace(r.Header.Get("X-EVO-Context")),
		Strategy:      strings.TrimSpace(r.Header.Get("X-CML-Strategy")),
		ForceModel:    strings.TrimSpace(r.Header.Get("X-CML-Force-Model")),
		MinTier:       minTier,
		ExecutionMode: strings.TrimSpace(r.Header.Get("X-Stables-Execution-Mode")),
	}
}

// resolveCMLStrategy maps X-CML-Strategy header value to a SmartStrategy.
func resolveCMLStrategy(raw string) (routing.SmartStrategy, bool) {
	switch raw {
	case "advisory", "1":
		return routing.StrategyAdvisory, true
	case "cheap-first", "2":
		return routing.StrategyCheapFirst, true
	default:
		return "", false
	}
}

// applyMinTierFloor enforces a minimum complexity tier floor on an advisory classification.
// 0=simple, 1=medium, 2=reasoning. Mirrors v1 tier0.js MIN_TIER_MAP.
func applyMinTierFloor(c routing.AdvisoryClassification, minTier int) routing.AdvisoryClassification {
	floors := []routing.Complexity{routing.ComplexitySimple, routing.ComplexityMedium, routing.ComplexityReasoning}
	if minTier < 0 || minTier >= len(floors) {
		return c
	}
	floor := floors[minTier]
	order := map[routing.Complexity]int{
		routing.ComplexitySimple:    0,
		routing.ComplexityMedium:    1,
		routing.ComplexityComplex:   2,
		routing.ComplexityReasoning: 3,
	}
	if order[c.Complexity] < order[floor] {
		c.Complexity = floor
	}
	return c
}

// isSingleCallStrict returns true if execution mode disables fallback.
func isSingleCallStrict(cml cmlContext) bool {
	return cml.ExecutionMode == executionModeSingleCallStrict
}

// withCMLContext attaches CML agent identity to the request's usage metadata.
func withCMLContext(r *http.Request, cml cmlContext) *http.Request {
	if cml.AgentName == "" && cml.AgentRole == "" && cml.EVOContext == "" {
		return r
	}
	meta, _ := r.Context().Value(usageMetadataKey).(usageMetadata)
	meta.AgentName = cml.AgentName
	meta.AgentRole = cml.AgentRole
	meta.EVOContext = cml.EVOContext
	return r.WithContext(context.WithValue(r.Context(), usageMetadataKey, meta))
}

// clientIDFromRequest extracts the client ID from the request context.
// Returns "" (→ NULL in DB) in three cases:
//  1. No client in context.
//  2. Client ID is not a well-formed UUID (e.g. legacy "admin" string → 22P02).
//  3. Client is a system/sentinel client (AdminClientID, DefaultClientID) that
//     has no row in the clients table → would cause FK violation (23503).
func clientIDFromRequest(r *http.Request) string {
	c, ok := auth.ClientFromContext(r.Context())
	if !ok {
		return ""
	}
	if auth.IsSystemClient(c) {
		return ""
	}
	if isValidUUID(c.ID) {
		return c.ID
	}
	return ""
}

// isModelAllowed checks if a model is in the client's allowed_models whitelist.
func isModelAllowed(model string, allowed []string) bool {
	for _, m := range allowed {
		if m == model {
			return true
		}
	}
	return false
}

// forwardAnthropicRateLimitHeaders forwards Anthropic rate-limit headers upstream.
func forwardAnthropicRateLimitHeaders(w http.ResponseWriter, headers http.Header) {
	if headers == nil {
		return
	}
	for _, h := range anthropicRateLimitHeaders {
		if v := headers.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
}

// logAndClassifyError logs usage and classifies error. Returns true if terminal
// (last provider or non-fallback-eligible), in which case error is written to w.
//
// Hard failures (auth errors, org-access blocks) immediately open the circuit
// breaker via RecordHardFailure, bypassing the normal threshold counter.
// This protects all concurrent users from being routed to a provider that
// cannot serve them — not just the user whose request triggered the failure.
func (h *LLMHandler) logAndClassifyError(ctx context.Context, w http.ResponseWriter, r *http.Request, cid string, meta chatCompletionMeta, sub providers.SubProvider, start time.Time, err error, isLast bool) bool {
	latencyMs := int(time.Since(start).Milliseconds())
	h.logUsage(ctx, cid, meta.Model, "", sub.Name(), latencyMs, 0, 0, err.Error(), false)
	ec := providers.ClassifyError(err)
	if ec.Class == providers.ErrAuthExpired {
		w.Header().Set(headerTokenExpired, sub.Name())
	}
	// Hard failures (auth, org-access) immediately open the circuit — one failure
	// is enough to protect all subsequent users sharing this provider.
	if h.breaker != nil && (ec.IsHardFailure() || providers.IsOrgAccessBlock(err.Error())) {
		reason := "error_classified_hard"
		if providers.IsOrgAccessBlock(err.Error()) {
			reason = "org_access_block"
		} else if ec.Class == providers.ErrAuthFailed || ec.Class == providers.ErrAuthExpired {
			reason = "auth_failed"
		}
		h.breaker.RecordHardFailure(sub.Name(), reason)
	}
	if isLast || !ec.FallbackEligible {
		writeJSONError(w, http.StatusBadGateway, sanitizeUpstreamError(err))
		return true
	}
	return false
}

// responseRecorder captures an HTTP response for dedup replay.
type responseRecorder struct {
	header http.Header
	body   []byte
	code   int
}

func (r *responseRecorder) Header() http.Header  { return r.header }
func (r *responseRecorder) WriteHeader(code int) { r.code = code }
func (r *responseRecorder) Write(b []byte) (int, error) {
	r.body = append(r.body, b...)
	return len(b), nil
}
