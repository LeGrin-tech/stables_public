// Package minimaxmedia wraps MiniMax's non-chat APIs (TTS + image generation).
// The chat path lives in providers/minimax; the two packages share only the
// upstream host + auth convention — payload shapes and response contracts
// diverge enough that collapsing them produced spaghetti.
package minimaxmedia

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	DefaultBaseURL    = "https://api.minimax.io"
	TTSPath           = "/v1/t2a_v2"
	ImagePath         = "/v1/image_generation"
	headerContentType = "Content-Type"
	contentTypeJSON   = "application/json"
)

// Config wires a client. Name + BaseURL default; Timeout defaults to 60 s.
type Config struct {
	Name    string
	BaseURL string
	APIKey  string
	Timeout time.Duration
}

// Client is the shared upstream transport for TTS + image generation.
// Call Synthesize / Generate — never reach into http.Client directly.
type Client struct {
	cfg  Config
	http *http.Client
}

// New returns a Client. Returns nil if APIKey is empty — callers treat nil as
// "provider not configured" so main.go can omit registration cleanly.
func New(cfg Config) *Client {
	if cfg.APIKey == "" {
		return nil
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.Name == "" {
		cfg.Name = "minimax-media"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// Name returns the provider identifier used in usage logs.
func (c *Client) Name() string { return c.cfg.Name }

// do performs a JSON POST against the MiniMax upstream with bearer auth.
// The caller owns unmarshalling — do stays shape-agnostic so the same helper
// can back both t2a_v2 and image_generation payloads.
func (c *Client) do(ctx context.Context, path string, payload any) ([]byte, int, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return respBody, resp.StatusCode, fmt.Errorf("upstream %d: %s", resp.StatusCode, truncate(respBody, 300))
	}
	return respBody, resp.StatusCode, nil
}

// baseResp mirrors the MiniMax envelope. status_code of 0 means success;
// anything else carries an error message even if the HTTP status is 200.
type baseResp struct {
	StatusCode int    `json:"status_code"`
	StatusMsg  string `json:"status_msg"`
}

func (b baseResp) err() error {
	if b.StatusCode == 0 {
		return nil
	}
	return fmt.Errorf("minimax base_resp %d: %s", b.StatusCode, b.StatusMsg)
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}
