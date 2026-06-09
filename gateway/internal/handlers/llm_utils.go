package handlers

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/providers"
)

// maxRequestBodySize limits request body reads (v1 parity: express.json({ limit: "10mb" })).
const maxRequestBodySize = 10 << 20 // 10 MB

// SECTION: Context helpers

func withRequestID(r *http.Request) *http.Request {
	b := make([]byte, 8)
	rand.Read(b)
	id := "req_" + hex.EncodeToString(b)
	ctx := context.WithValue(r.Context(), requestIDKey, id)
	ctx = context.WithValue(ctx, originalRequestKey, r)
	// Propagate request ID to subscription providers for upstream correlation (v1 parity)
	ctx = providers.WithRequestID(ctx, id)

	// Propagate client ID for stateful provider logic (e.g. Copilot initiator tracking)
	if cid := clientIDFromRequest(r); cid != "" {
		ctx = providers.WithClientID(ctx, cid)
	}

	return r.WithContext(ctx)
}

func requestIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey).(string); ok {
		return id
	}
	return ""
}

func withUsageMetadata(r *http.Request, routedProvider, integrationPath, operation string) *http.Request {
	requestID := requestIDFromContext(r.Context())
	meta := usageMetadata{
		RequestedProvider: strings.TrimSpace(r.Header.Get("X-Preferred-Provider")),
		RoutedProvider:    strings.TrimSpace(routedProvider),
		Operation:         operation,
		Modality:          "text",
		IntegrationPath:   integrationPath,
		RootRequestID:     requestID,
		ChainID:           requestID,
	}
	return r.WithContext(context.WithValue(r.Context(), usageMetadataKey, meta))
}

// setObservabilityJSON updates the context with provider observability data.
func setObservabilityJSON(ctx context.Context, obsJSON string) context.Context {
	meta, _ := ctx.Value(usageMetadataKey).(usageMetadata)
	meta.ProviderObservabilityJSON = obsJSON
	return context.WithValue(ctx, usageMetadataKey, meta)
}

func usageMetadataFromContext(ctx context.Context, provider string) usageMetadata {
	meta, _ := ctx.Value(usageMetadataKey).(usageMetadata)
	if strings.TrimSpace(meta.RoutedProvider) == "" {
		meta.RoutedProvider = provider
	}
	if strings.TrimSpace(meta.Operation) == "" {
		meta.Operation = "chat.completions"
	}
	if strings.TrimSpace(meta.Modality) == "" {
		meta.Modality = "text"
	}
	requestID := requestIDFromContext(ctx)
	if strings.TrimSpace(meta.RootRequestID) == "" {
		meta.RootRequestID = requestID
	}
	if strings.TrimSpace(meta.ChainID) == "" {
		meta.ChainID = requestID
	}
	return meta
}

// SECTION: Request body helpers

// readLimitedBody reads the request body up to maxRequestBodySize.
// Returns the body bytes or writes a 413 error and returns nil.
func readLimitedBody(w http.ResponseWriter, r *http.Request) []byte {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodySize)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if err.Error() == "http: request body too large" {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large (max 10MB)")
		} else {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
		}
		return nil
	}
	return body
}

// SECTION: Token / usage helpers

func hadThinkingTokens(u *schemas.BifrostLLMUsage) bool {
	if u == nil || u.CompletionTokensDetails == nil {
		return false
	}
	return u.CompletionTokensDetails.ReasoningTokens > 0
}

func safeTokenCount(u *schemas.BifrostLLMUsage, input bool) int {
	if u == nil {
		return 0
	}
	if input {
		return u.PromptTokens
	}
	return u.CompletionTokens
}

// getModelTimeout returns the appropriate request timeout for a model.
// Opus and o3 reasoning models need longer timeouts (v1 parity: timeout.js).
// Timeouts are relaxed to handle slow providers and high-load scenarios.
func getModelTimeout(model string) time.Duration {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "opus") || strings.Contains(m, "minimax"):
		return 180 * time.Second // Minimax and Opus can be very slow on first token
	case strings.Contains(m, "o3") && !strings.Contains(m, "o3-mini"):
		return 120 * time.Second
	case strings.Contains(m, "sonnet") || strings.Contains(m, "gpt-4"):
		return 90 * time.Second
	default:
		return 60 * time.Second
	}
}

// getAttemptTimeout returns the timeout for a concrete provider attempt.
// Provider-specific overrides cover stripped model names such as MiniMax M2.7.
func getAttemptTimeout(provider, model string) time.Duration {
	p := strings.ToLower(provider)
	m := strings.ToLower(model)
	if parts := strings.SplitN(m, "/", 2); len(parts) == 2 {
		m = parts[1]
	}
	if p == "minimax" && m != "gpt-5.5" {
		return 180 * time.Second
	}
	return getModelTimeout(m)
}

// extractTokensFromResponse parses token usage from a subscription provider's raw response body.
// Supports both OpenAI format (prompt_tokens/completion_tokens) and Anthropic format (input_tokens/output_tokens).
func extractTokensFromResponse(body []byte) (tokensIn, tokensOut int) {
	var resp usageEnvelope
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, 0
	}
	tokensIn, tokensOut = resp.tokens()
	return tokensIn, tokensOut
}

type usageEnvelope struct {
	Usage   usageTokenFields `json:"usage"`
	Message struct {
		Usage usageTokenFields `json:"usage"`
	} `json:"message"`
}

type usageTokenFields struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
}

func (e usageEnvelope) tokens() (tokensIn, tokensOut int) {
	tokensIn, tokensOut = e.Usage.tokens()
	nestedIn, nestedOut := e.Message.Usage.tokens()
	return mergeTokenValues(tokensIn, nestedIn), mergeTokenValues(tokensOut, nestedOut)
}

func (u usageTokenFields) tokens() (tokensIn, tokensOut int) {
	tokensIn = mergeTokenValues(u.PromptTokens, u.InputTokens)
	tokensOut = mergeTokenValues(u.CompletionTokens, u.OutputTokens)
	return tokensIn, tokensOut
}

func mergeTokenValues(current, next int) int {
	if next > 0 {
		return next
	}
	return current
}

type streamUsageParser struct {
	buffer    []byte
	tokensIn  int
	tokensOut int
	hadUsage  bool
}

func newStreamUsageParser() *streamUsageParser {
	return &streamUsageParser{}
}

func (p *streamUsageParser) Feed(chunk []byte) (tokensIn, tokensOut int, ok bool) {
	p.buffer = append(p.buffer, chunk...)
	for {
		idx := strings.Index(string(p.buffer), "\n\n")
		if idx < 0 {
			break
		}
		event := p.buffer[:idx]
		p.buffer = p.buffer[idx+2:]
		in, out, hasUsage := extractTokensFromSSEEvent(event)
		if !hasUsage {
			continue
		}
		p.tokensIn = mergeTokenValues(p.tokensIn, in)
		p.tokensOut = mergeTokenValues(p.tokensOut, out)
		p.hadUsage = true
		ok = true
	}
	if ok {
		return p.tokensIn, p.tokensOut, true
	}
	return 0, 0, false
}

func (p *streamUsageParser) Tokens() (tokensIn, tokensOut int, ok bool) {
	return p.tokensIn, p.tokensOut, p.hadUsage
}

func extractTokensFromStreamChunk(chunk []byte) (tokensIn, tokensOut int, ok bool) {
	return newStreamUsageParser().Feed(chunk)
}

func extractTokensFromSSEEvent(event []byte) (tokensIn, tokensOut int, ok bool) {
	for _, line := range strings.Split(string(event), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		in, out := extractTokensFromResponse([]byte(data))
		if in > 0 || out > 0 {
			return in, out, true
		}
	}
	return 0, 0, false
}

func buildSubProviderStreamObservability(provider, doneSource string, termErr streamTerminalError, tokensIn, tokensOut int, streamHadUsage bool) string {
	obs := map[string]interface{}{
		"upstream_provider": provider,
		"stream":            true,
		"done_source":       doneSource,
		"terminal_error":    string(termErr),
	}
	if streamHadUsage {
		obs["usage_status"] = "provided"
		obs["prompt_tokens"] = tokensIn
		obs["completion_tokens"] = tokensOut
		obs["total_tokens"] = tokensIn + tokensOut
	} else {
		obs["usage_status"] = "unavailable"
		obs["usage_reason"] = "stream_usage_not_provided"
	}
	data, err := json.Marshal(obs)
	if err != nil {
		return ""
	}
	return string(data)
}

// setCacheTokens updates the context with provider cache token data from Bifrost usage.
func setCacheTokens(ctx context.Context, u *schemas.BifrostLLMUsage) context.Context {
	if u == nil || u.PromptTokensDetails == nil {
		return ctx
	}
	d := u.PromptTokensDetails
	if d.CachedReadTokens == 0 && d.CachedWriteTokens == 0 {
		return ctx
	}
	meta, _ := ctx.Value(usageMetadataKey).(usageMetadata)
	meta.CacheReadTokens = d.CachedReadTokens
	meta.CacheWriteTokens = d.CachedWriteTokens
	return context.WithValue(ctx, usageMetadataKey, meta)
}

// SECTION: Observability JSON

// buildObservabilityJSON serializes upstream response metadata for forensics.
func buildObservabilityJSON(provider, model string, u *schemas.BifrostLLMUsage) string {
	obs := map[string]interface{}{
		"upstream_provider": provider,
		"upstream_model":    model,
	}
	if u != nil {
		obs["usage_status"] = "provided"
		obs["prompt_tokens"] = u.PromptTokens
		obs["completion_tokens"] = u.CompletionTokens
		obs["total_tokens"] = u.TotalTokens
		if u.CompletionTokensDetails != nil && u.CompletionTokensDetails.ReasoningTokens > 0 {
			obs["reasoning_tokens"] = u.CompletionTokensDetails.ReasoningTokens
		}
		if u.PromptTokensDetails != nil {
			if u.PromptTokensDetails.CachedReadTokens > 0 {
				obs["cache_read_tokens"] = u.PromptTokensDetails.CachedReadTokens
			}
			if u.PromptTokensDetails.CachedWriteTokens > 0 {
				obs["cache_write_tokens"] = u.PromptTokensDetails.CachedWriteTokens
			}
		}
	} else {
		obs["usage_status"] = "unavailable"
		obs["usage_reason"] = "provider_usage_not_provided"
	}
	data, err := json.Marshal(obs)
	if err != nil {
		return ""
	}
	return string(data)
}

// SECTION: HTTP response helpers

// writeJSONError writes an OpenAI-compatible error response.
// Format: {"error": {"message": "...", "type": "...", "code": N}}
func writeJSONError(w http.ResponseWriter, status int, msg string) {
	errType := "server_error"
	switch {
	case status == 400:
		errType = "invalid_request_error"
	case status == 401:
		errType = "authentication_error"
	case status == 403:
		errType = "permission_error"
	case status == 404:
		errType = "not_found_error"
	case status == 413:
		errType = "invalid_request_error"
	case status == 429:
		errType = "rate_limit_error"
	case status == 502 || status == 503:
		errType = "api_error"
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]interface{}{
			"message": msg,
			"type":    errType,
			"code":    status,
		},
	})
}

func writeBifrostError(w http.ResponseWriter, bifrostErr *schemas.BifrostError) {
	status := http.StatusBadGateway
	if bifrostErr.StatusCode != nil && *bifrostErr.StatusCode > 0 {
		status = *bifrostErr.StatusCode
	}
	msg := "upstream provider error"
	if bifrostErr.Error != nil && bifrostErr.Error.Message != "" {
		msg = sanitizeUpstreamError(fmt.Errorf("%s", bifrostErr.Error.Message))
	}
	writeJSONError(w, status, msg)
}

// SECTION: Error sanitization

// sanitizeUpstreamError extracts a safe error message from provider errors.
// Internal details (URLs, connection strings, stack traces) are stripped.
// Full error is still logged via logUsage for operator debugging.
func sanitizeUpstreamError(err error) string {
	msg := err.Error()
	if strings.HasPrefix(msg, "upstream error ") {
		parts := strings.SplitN(msg, ": ", 2)
		if len(parts) == 2 {
			return parts[0]
		}
	}
	switch {
	case strings.Contains(msg, "connection refused"):
		return "upstream provider unavailable"
	case strings.Contains(msg, "timeout"), strings.Contains(msg, "deadline exceeded"):
		return "upstream request timed out"
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "DNS"):
		return "upstream provider unreachable"
	case strings.Contains(msg, "TLS"), strings.Contains(msg, "certificate"):
		return "upstream TLS error"
	default:
		return "upstream provider error"
	}
}

// sanitizeUpstreamErrorFromBody extracts a safe error message from a JSON response body.
// Used when the provider returned an HTTP error response (non-nil body, non-200 status).
// Falls back to "upstream provider error" if the body cannot be parsed.
func sanitizeUpstreamErrorFromBody(body []byte) string {
	if len(body) == 0 {
		return "upstream provider error"
	}
	var envelope struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Error.Message != "" {
		return envelope.Error.Message
	}
	return "upstream provider error"
}

// SECTION: CML execution context helpers (type stays in llm.go; called from routing methods)
