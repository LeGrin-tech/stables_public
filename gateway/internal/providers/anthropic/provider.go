package anthropic

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// SECTION: Constants

const (
	jsonContentType = "application/json"
	messagesPath    = "/v1/messages"
	statusOK        = "ok"
)

// SECTION: Context key for beta header

type contextKey string

const betaKey contextKey = "anthropic-beta"

// WithAnthropicBeta attaches an anthropic-beta header value to the context.
func WithAnthropicBeta(ctx context.Context, beta string) context.Context {
	return context.WithValue(ctx, betaKey, beta)
}

// SECTION: Config & Provider (core types)

type contextKey2 string

// Config configures the Anthropic subscription provider.
type Config struct {
	Name             string        // stable identifier (e.g. "claude-max")
	SidecarURL       string        // upstream sidecar base URL
	AnthropicVersion string        // anthropic-version header value (e.g. "2023-06-01")
	HealthPath       string        // health check path (default: "/health")
	Timeout          time.Duration // HTTP client timeout
}

// Provider is an Anthropic-native subscription provider.
// It forwards requests to a sidecar using native /v1/messages format,
// preserving Anthropic headers, content blocks, and tool semantics.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates an Anthropic subscription provider.
func New(cfg Config) *Provider {
	if cfg.HealthPath == "" {
		cfg.HealthPath = "/health"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 120 * time.Second
	}
	return &Provider{
		cfg: cfg,
		client: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

func (p *Provider) Name() string { return p.cfg.Name }
func (p *Provider) IsPaid() bool { return false }

// SECTION: Health check

func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.SidecarURL+p.cfg.HealthPath, nil)
	if err != nil {
		return providers.HealthStatus{Status: "error", Reason: err.Error(), TransportState: "unreachable", LastChecked: time.Now()}
	}

	resp, err := p.client.Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return providers.HealthStatus{Status: "error", Reason: err.Error(), LatencyMs: latency, TransportState: "unreachable", LastChecked: time.Now()}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return providers.HealthStatus{
			Status:         "healthy",
			LatencyMs:      latency,
			AuthState:      statusOK,
			QuotaState:     statusOK,
			TransportState: statusOK,
			LastChecked:    time.Now(),
		}
	}

	hs := providers.HealthStatus{
		Reason:      fmt.Sprintf("status %d", resp.StatusCode),
		LatencyMs:   latency,
		LastChecked: time.Now(),
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		hs.Status = "auth_expired"
		hs.AuthState = "expired"
	case resp.StatusCode == 429:
		hs.Status = "quota_exhausted"
		hs.QuotaState = "exhausted"
	default:
		hs.Status = "degraded"
		hs.TransportState = "degraded"
	}
	return hs
}

// SECTION: Execute (non-streaming)

func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	body, err := ConvertToAnthropicRequest(body)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	log.Printf("[anthropic] DEBUG request to %s (%d bytes): %s", p.cfg.SidecarURL, len(body), string(body))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.SidecarURL+messagesPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	log.Printf("[anthropic] DEBUG response status=%d body=%s", resp.StatusCode, string(respBody))

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	// Convert Anthropic Messages API response to OpenAI Chat Completions format.
	converted, err := ConvertAnthropicResponseToOpenAI(respBody)
	if err != nil {
		log.Printf("[anthropic] response conversion failed, passing through raw: %v", err)
		converted = respBody
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       converted,
		Provider:   p.cfg.Name,
		Headers:    resp.Header,
	}, nil
}

// SECTION: ExecuteStream (streaming)

func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	body, err := ConvertToAnthropicRequest(body)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.SidecarURL+messagesPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(errBody))
	}

	// Extract the model from the original request for chunk metadata.
	requestModel, _ := extractRequestModel(body)

	// Wrap the Anthropic SSE stream in a translator that emits OpenAI SSE.
	pr, pw := io.Pipe()
	go func() {
		defer resp.Body.Close()
		err := TranslateAnthropicSSE(resp.Body, pw, requestModel)
		pw.CloseWithError(err)
	}()

	return &providers.ProxyStreamResponse{
		StatusCode: resp.StatusCode,
		Body:       pr,
		Provider:   p.cfg.Name,
	}, nil
}

// SECTION: Header helpers

// setHeaders applies Anthropic-native headers to the outgoing request.
func (p *Provider) setHeaders(ctx context.Context, req *http.Request) {
	req.Header.Set("Content-Type", jsonContentType)
	if p.cfg.AnthropicVersion != "" {
		req.Header.Set("Anthropic-Version", p.cfg.AnthropicVersion)
	}
	if beta, ok := ctx.Value(betaKey).(string); ok && beta != "" {
		req.Header.Set("Anthropic-Beta", beta)
	}
	// Propagate request ID for upstream correlation (v1 parity: x-request-id header)
	if rid := providers.RequestIDFromContext(ctx); rid != "" {
		req.Header.Set("X-Request-ID", rid)
	}
}
