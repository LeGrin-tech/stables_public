package httpproxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// Config configures an HTTP proxy subscription provider.
type Config struct {
	Name         string            // stable identifier (e.g. "claude-max", "openai-pro-1")
	BaseURL      string            // upstream base URL (e.g. "http://cliproxyapi:8080")
	ChatPath     string            // path for chat completions (default: "/v1/chat/completions")
	HealthPath   string            // path for health check (default: "/health")
	AuthHeader   string            // optional auth header value (e.g. "Bearer <token>")
	ExtraHeaders map[string]string // additional headers set on every request (e.g. x-api-key)
	Timeout      time.Duration
}

// Provider is a generic HTTP proxy subscription provider.
// It forwards requests to an upstream service and returns raw responses.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates an HTTP proxy provider with the given config.
func New(cfg Config) *Provider {
	if cfg.ChatPath == "" {
		cfg.ChatPath = "/v1/chat/completions"
	}
	if cfg.HealthPath == "" {
		cfg.HealthPath = "/health"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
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

func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.BaseURL+p.cfg.HealthPath, nil)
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
		return providers.HealthStatus{Status: "healthy", LatencyMs: latency, AuthState: "ok", QuotaState: "ok", TransportState: "ok", LastChecked: time.Now()}
	}

	// Classify non-OK status codes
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

func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+p.cfg.ChatPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cfg.AuthHeader != "" {
		req.Header.Set("Authorization", p.cfg.AuthHeader)
	}
	for k, v := range p.cfg.ExtraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       respBody,
		Provider:   p.cfg.Name,
	}, nil
}

func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+p.cfg.ChatPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cfg.AuthHeader != "" {
		req.Header.Set("Authorization", p.cfg.AuthHeader)
	}
	for k, v := range p.cfg.ExtraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(body))
	}

	return &providers.ProxyStreamResponse{
		StatusCode: resp.StatusCode,
		Body:       resp.Body,
		Provider:   p.cfg.Name,
	}, nil
}
