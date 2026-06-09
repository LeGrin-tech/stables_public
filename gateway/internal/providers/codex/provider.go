package codex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

const (
	jsonKeyArguments           = "arguments"
	jsonKeyContent             = "content"
	jsonKeyFunction            = "function"
	jsonKeyID                  = "id"
	jsonKeyModel               = "model"
	jsonKeyName                = "name"
	jsonKeyRole                = "role"
	jsonKeyType                = "type"
	jsonKeyToolCalls           = "tool_calls"
	jsonTypeFunction           = "function"
	jsonTypeFunctionCall       = "function_call"
	jsonTypeFunctionCallOutput = "function_call_output"
	jsonTypeMessage            = "message"
	jsonContentType            = "application/json"
	objectChatCompletion       = "chat.completion"
	objectChatCompletionChunk  = "chat.completion.chunk"
	finishReasonToolCalls      = "tool_calls"
	roleAssistant              = "assistant"
)

// Config configures the Codex backend subscription provider.
type Config struct {
	Name            string        // stable identifier (e.g. "codex")
	BaseURL         string        // upstream base URL (default: https://chatgpt.com)
	APIKey          string        // static token (used if TokenFile is empty)
	TokenFile       string        // path to token file (re-read on cache expiry)
	CredentialsFile string        // path to JSON credentials file (~/.codex/auth.json format)
	CacheTTL        time.Duration // how long to cache the token from file (default: 30s)
	Timeout         time.Duration // HTTP client timeout
}

// Provider is a ChatGPT Codex backend subscription provider.
// Converts Chat Completions requests to Codex backend (Responses API) format,
// hits chatgpt.com/backend-api/codex/responses, and translates SSE back to
// standard OpenAI format for the downstream handler.
type Provider struct {
	cfg    Config
	client *http.Client

	mu          sync.RWMutex
	cachedToken string
	accountID   string
	tokenReadAt time.Time
}

// New creates a Codex backend subscription provider.
func New(cfg Config) *Provider {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://chatgpt.com"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 120 * time.Second
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = 30 * time.Second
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

// Health implements the providers.Provider interface.
// Validates token availability and checks JWT expiry.
func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	tok := p.token()
	if tok == "" {
		return providers.HealthStatus{
			Status:      "unconfigured",
			Reason:      "no token available",
			AuthState:   "unknown",
			LastChecked: time.Now(),
		}
	}

	parts := strings.Split(tok, ".")
	if len(parts) == 3 {
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err == nil {
			var claims struct {
				Exp int64 `json:"exp"`
			}
			if json.Unmarshal(payload, &claims) == nil && claims.Exp > 0 {
				if time.Now().Unix() >= claims.Exp {
					return providers.HealthStatus{
						Status:      "auth_expired",
						Reason:      "JWT expired",
						AuthState:   "expired",
						LastChecked: time.Now(),
					}
				}
			}
		}
	}

	return providers.HealthStatus{
		Status:      "healthy",
		AuthState:   "ok",
		QuotaState:  "ok",
		LastChecked: time.Now(),
	}
}

// Execute performs a non-streaming Chat Completions request against the Codex backend.
// The backend always returns SSE; this method collects all events into a single response.
func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	codexBody, err := convertToCodexRequest(body)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.cfg.BaseURL+"/backend-api/codex/responses", bytes.NewReader(codexBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(req)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(errBody))
	}

	model, _ := extractModel(body)
	chatResp, err := collectCodexResponse(resp.Body, model)
	if err != nil {
		return nil, fmt.Errorf("collect response: %w", err)
	}

	respBytes, err := json.Marshal(chatResp)
	if err != nil {
		return nil, fmt.Errorf("marshal response: %w", err)
	}

	return &providers.ProxyResponse{
		StatusCode: http.StatusOK,
		Body:       respBytes,
		Provider:   p.cfg.Name,
	}, nil
}

// ExecuteStream performs a streaming Chat Completions request against the Codex backend.
// Returns an OpenAI SSE stream by translating Codex backend SSE on a goroutine.
func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	codexBody, err := convertToCodexRequest(body)
	if err != nil {
		return nil, fmt.Errorf("convert request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.cfg.BaseURL+"/backend-api/codex/responses", bytes.NewReader(codexBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(req)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}

	if resp.StatusCode >= 400 {
		errBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(errBody))
	}

	model, _ := extractModel(body)

	// Pipe: Codex SSE → OpenAI SSE
	pr, pw := io.Pipe()
	go func() {
		defer resp.Body.Close()
		err := translateCodexSSE(resp.Body, pw, model)
		pw.CloseWithError(err)
	}()

	return &providers.ProxyStreamResponse{
		StatusCode: http.StatusOK,
		Body:       pr,
		Provider:   p.cfg.Name,
	}, nil
}

// setHeaders configures the HTTP headers for Codex backend requests.
func (p *Provider) setHeaders(req *http.Request) {
	req.Header.Set("Content-Type", jsonContentType)
	req.Header.Set("User-Agent", "stables-codex-backend/0.1")
	req.Header.Set("originator", "codex_cli_rs")
	if t := p.token(); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	if acct := p.getAccountID(); acct != "" {
		req.Header.Set("ChatGPT-Account-ID", acct)
	}
}
