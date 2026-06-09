package minimax

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/anthropic"
)

const (
	defaultBaseURL        = "https://api.minimax.io"
	anthropicMessagesPath = "/anthropic/v1/messages"
	headerContentType     = "Content-Type"
	headerXAPIKey         = "X-Api-Key"
	contentTypeJSON       = "application/json"
	jsonKeyModel          = "model"
	providerPrefix        = "minimax/"
)

// Config configures the MiniMax pay-as-you-go provider.
type Config struct {
	Name    string        // stable identifier (e.g. "minimax")
	BaseURL string        // upstream base URL (default: "https://api.minimax.io")
	APIKey  string        // API key for x-api-key header
	Timeout time.Duration // HTTP client timeout (default: 60s)
}

// Provider is a MiniMax pay-as-you-go provider.
// Uses MiniMax's Anthropic-compatible API endpoint (/anthropic/v1/messages)
// with OpenAI ↔ Anthropic format conversion and MiniMax-specific error handling via base_resp.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates a MiniMax provider.
func New(cfg Config) *Provider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Timeout == 0 {
		// Long contexts (trading bot 200k+ prompts) routinely need ~90–120s to
		// first token. 60s produced steady "context deadline exceeded" 502s
		// with no retry budget left for fallback — 180s leaves MiniMax enough
		// air while still capping a runaway request.
		cfg.Timeout = 180 * time.Second
	}
	return &Provider{
		cfg: cfg,
		client: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

func (p *Provider) Name() string { return p.cfg.Name }

// IsPaid returns true — MiniMax is a pay-as-you-go API provider.
func (p *Provider) IsPaid() bool { return true }

// SECTION: instrumentation helpers

// shortReqID generates an 8-character random hex req_id using crypto/rand (no external deps).
func shortReqID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // rand.Read is always nil-error with crypto/rand
	return hex.EncodeToString(b)
}

// estimateTokensIn estimates input token count from request body using a cheap deterministic
// heuristic: sum of all message content strings and tools, divided by 4 (rough chars-per-token ratio).
// It counts: messages[].content (string or content blocks), system, and tools.
func estimateTokensIn(body []byte) int {
	var m map[string]interface{}
	if err := json.Unmarshal(body, &m); err != nil {
		return 0
	}
	var total int
	if msgs, ok := m["messages"].([]interface{}); ok {
		for _, msg := range msgs {
			if mm, ok := msg.(map[string]interface{}); ok {
				total += countMessageContent(mm["content"])
			}
		}
	}
	if system, ok := m["system"].(string); ok {
		total += len(system)
	}
	// Count tools field - serialize to JSON and count characters
	if tools, ok := m["tools"]; ok {
		toolsBytes, err := json.Marshal(tools)
		if err == nil {
			total += len(toolsBytes)
		}
	}
	// Approximate: ~4 chars per token for natural language
	return total / 4
}

// countMessageContent counts the text content of a message's content field,
// which can be either a string or an array of content blocks (Anthropic format).
func countMessageContent(content interface{}) int {
	if content == nil {
		return 0
	}
	switch v := content.(type) {
	case string:
		return len(v)
	case []interface{}:
		var total int
		for _, block := range v {
			total += countContentBlock(block)
		}
		return total
	}
	return 0
}

// countContentBlock counts text content within a single content block.
// Handles Anthropic content block types: text, tool_use, tool_result.
func countContentBlock(block interface{}) int {
	if block == nil {
		return 0
	}
	b, ok := block.(map[string]interface{})
	if !ok {
		return 0
	}
	// Count "text" field if present
	if text, ok := b["text"].(string); ok {
		return len(text)
	}
	// For tool_use blocks, count the input JSON
	if input, ok := b["input"]; ok {
		if inputBytes, err := json.Marshal(input); err == nil {
			return len(inputBytes)
		}
	}
	// For tool_result blocks, count the content string
	if content, ok := b["content"].(string); ok {
		return len(content)
	}
	return 0
}

// instrumentedDo wraps p.client.Do with httptrace.ClientTrace to capture GotFirstResponseByte
// and emits a parseable log line on completion. Returns the response and any error.
func (p *Provider) instrumentedDo(ctx context.Context, req *http.Request, reqID, requestedModel, upstreamModel string, bodyLen int) (*http.Response, error) {
	start := time.Now()
	var firstByteTime time.Time
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() {
			firstByteTime = time.Now()
		},
	}
	traceCtx := httptrace.WithClientTrace(ctx, trace)
	req = req.WithContext(traceCtx)

	resp, err := p.client.Do(req)
	ttcMs := int(time.Since(start).Milliseconds())
	ttfbMs := 0
	if !firstByteTime.IsZero() {
		ttfbMs = int(firstByteTime.Sub(start).Milliseconds())
	}
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	log.Printf("[minimax] req_id=%s ttfb_ms=%d ttc_ms=%d tokens_in=%d requested_model=%s upstream_model=%s status=%d",
		reqID, ttfbMs, ttcMs, bodyLen, requestedModel, upstreamModel, status)
	return resp, err
}

// SECTION: request transforms

// stripProviderPrefix drops a leading "minimax/" from the request's model
// field and normalises the resulting SKU to the canonical MiniMax- prefix.
//
// Internal routing carries names like `minimax/M2.7-highspeed` but
// MiniMax's Anthropic-compat endpoint expects `MiniMax-M2.7-highspeed`.
// Already-canonical names (e.g. `MiniMax-M2.5`) pass through unchanged.
func stripProviderPrefix(body []byte) []byte {
	var m map[string]interface{}
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	raw, _ := m[jsonKeyModel].(string)
	if raw == "" || !strings.HasPrefix(raw, providerPrefix) {
		return body
	}
	sku := strings.TrimPrefix(raw, providerPrefix)
	m[jsonKeyModel] = canonicalMinimaxSKU(sku)
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// canonicalMinimaxSKU ensures a bare SKU like "M2.7-highspeed" is returned
// as "MiniMax-M2.7-highspeed". Already-canonical names (those that already
// start with "MiniMax-") are returned unchanged.
func canonicalMinimaxSKU(sku string) string {
	if strings.HasPrefix(sku, "MiniMax-") {
		return sku
	}
	// Bare version SKUs start with an uppercase M followed by a digit,
	// e.g. "M2.5", "M2.7-highspeed". Prepend the canonical vendor prefix.
	if len(sku) >= 2 && sku[0] == 'M' && sku[1] >= '0' && sku[1] <= '9' {
		return "MiniMax-" + sku
	}
	return sku
}

// SECTION: execute

// Execute sends a non-streaming chat completion request to MiniMax.
func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	origBody := body // keep original for token estimation
	body = stripProviderPrefix(body)
	clamped, err := clampTemperature(body)
	if err != nil {
		return nil, fmt.Errorf("clamp temperature: %w", err)
	}

	// Convert OpenAI Chat Completions → Anthropic Messages format.
	anthropicBody, err := anthropic.ConvertToAnthropicRequest(clamped)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	// Extract requested/upstream model names before request for diagnostics.
	requestedModel, _ := extractRequestModel(origBody)
	upstreamModel, _ := extractRequestModel(anthropicBody)
	if upstreamModel == "" {
		upstreamModel = requestedModel
	}
	tokensIn := estimateTokensIn(origBody)
	reqID := shortReqID()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+anthropicMessagesPath, bytes.NewReader(anthropicBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set(headerXAPIKey, p.cfg.APIKey)

	resp, err := p.instrumentedDo(ctx, req, reqID, requestedModel, upstreamModel, tokensIn)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	if baseErr := checkBaseResp(respBody); baseErr != nil {
		return nil, baseErr
	}

	// Convert Anthropic Messages → OpenAI Chat Completions format.
	converted, err := anthropic.ConvertAnthropicResponseToOpenAI(respBody)
	if err != nil {
		log.Printf("[minimax] response conversion failed, passing through raw: %v", err)
		converted = respBody
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       converted,
		Provider:   p.cfg.Name,
		Headers:    resp.Header,
	}, nil
}

// ExecuteStream sends a streaming chat completion request to MiniMax.
func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	origBody := body // keep original for token estimation
	body = stripProviderPrefix(body)
	clamped, err := clampTemperature(body)
	if err != nil {
		return nil, fmt.Errorf("clamp temperature: %w", err)
	}

	// Convert OpenAI Chat Completions → Anthropic Messages format.
	anthropicBody, err := anthropic.ConvertToAnthropicRequest(clamped)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	// Extract requested/upstream model names before request for diagnostics.
	requestedModel, _ := extractRequestModel(origBody)
	upstreamModel, _ := extractRequestModel(anthropicBody)
	if upstreamModel == "" {
		upstreamModel = requestedModel
	}
	tokensIn := estimateTokensIn(origBody)
	reqID := shortReqID()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+anthropicMessagesPath, bytes.NewReader(anthropicBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set(headerXAPIKey, p.cfg.APIKey)

	resp, err := p.instrumentedDo(ctx, req, reqID, requestedModel, upstreamModel, tokensIn)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(errBody))
	}

	// Wrap the Anthropic SSE stream in a translator that emits OpenAI SSE.
	pr, pw := io.Pipe()
	go func() {
		defer resp.Body.Close()
		err := anthropic.TranslateAnthropicSSE(resp.Body, pw, upstreamModel)
		pw.CloseWithError(err)
	}()

	return &providers.ProxyStreamResponse{
		StatusCode: resp.StatusCode,
		Body:       pr,
		Provider:   p.cfg.Name,
	}, nil
}
