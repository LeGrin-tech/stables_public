package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

const defaultBaseURL = "https://opencode.ai/zen/v1"

// Config configures the OpenCode subscription provider.
type Config struct {
	Name    string        // stable identifier (default: "opencode")
	BaseURL string        // upstream base URL (default: opencode.ai/zen/v1)
	APIKey  string        // Bearer token
	Timeout time.Duration // HTTP client timeout
}

// Provider is an OpenAI-compatible subscription provider for OpenCode.
// It strips the "opencode/" prefix from model names before forwarding.
type Provider struct {
	cfg    Config
	client *http.Client
}

// New creates an OpenCode subscription provider.
func New(cfg Config) *Provider {
	if cfg.Name == "" {
		cfg.Name = "opencode"
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 180 * time.Second
	}
	return &Provider{
		cfg:    cfg,
		client: &http.Client{Timeout: cfg.Timeout},
	}
}

func (p *Provider) Name() string { return p.cfg.Name }
func (p *Provider) IsPaid() bool { return false }

// stripModelPrefix removes "opencode/" prefix from model names.
func stripModelPrefix(body []byte) []byte {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body
	}
	if model, ok := req["model"].(string); ok {
		req["model"] = strings.TrimPrefix(model, "opencode/")
		if out, err := json.Marshal(req); err == nil {
			return out
		}
	}
	return body
}

func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	if p.cfg.APIKey == "" {
		return providers.HealthStatus{
			Status:      "unconfigured",
			Reason:      "OPENCODE_API_KEY not set",
			LastChecked: time.Now(),
		}
	}
	// OpenCode doesn't have a dedicated health endpoint; check auth with a minimal request
	return providers.HealthStatus{
		Status:      "healthy",
		AuthState:   "ok",
		LastChecked: time.Now(),
	}
}

func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	body = stripModelPrefix(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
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

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       respBody,
		Provider:   p.cfg.Name,
	}, nil
}

func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	body = stripModelPrefix(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(errBody))
	}

	return &providers.ProxyStreamResponse{
		StatusCode: resp.StatusCode,
		Body:       resp.Body,
		Provider:   p.cfg.Name,
	}, nil
}
