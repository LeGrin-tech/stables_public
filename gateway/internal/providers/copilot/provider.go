package copilot

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

const (
	editorVersion            = "vscode/1.96.2"
	integrationID            = "vscode-chat"
	defaultCacheTTL          = 60 * time.Second
	chatCompletionsPath      = "/chat/completions"
	headerAuthorization      = "Authorization"
	headerContentType        = "Content-Type"
	headerEditorVersion      = "Editor-Version"
	headerCopilotIntegration = "Copilot-Integration-Id"
	contentTypeJSON          = "application/json"
	bearerPrefix             = "Bearer "
	healthStateOK            = "ok"
	statusReasonFmt          = "status %d"
)

// SECTION: Types

// Config configures the Copilot subscription provider.
type Config struct {
	Name            string        // stable identifier (e.g. "copilot")
	BaseURL         string        // Copilot Chat API URL
	GitHubModelsURL string        // GitHub Models API URL
	Token           string        // static Copilot token
	TokenFile       string        // path to token file (re-read on cache expiry)
	CacheTTL        time.Duration // token file cache TTL (default: 60s)
	HealthPath      string        // health check path (default: "/v1/models")
	Timeout         time.Duration // HTTP client timeout
}

// Provider is a GitHub Copilot subscription provider.
type Provider struct {
	cfg          Config
	client       *http.Client
	streamClient *http.Client

	mu          sync.RWMutex
	cachedToken string
	tokenReadAt time.Time

	initiator InitiatorStore
}

// SetInitiatorStore sets the initiator store for the provider.
func (p *Provider) SetInitiatorStore(s InitiatorStore) {
	p.initiator = s
}

// chatRequest is a minimal parse of the request body for header generation.
type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

type contentPart struct {
	Type string `json:"type"`
}

// SECTION: Constructor

// New creates a Copilot subscription provider.
func New(cfg Config) *Provider {
	if cfg.HealthPath == "" {
		cfg.HealthPath = "/v1/models"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 180 * time.Second
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = defaultCacheTTL
	}
	transport := &http.Transport{
		ResponseHeaderTimeout: 60 * time.Second,
		DisableCompression:    true,
		MaxIdleConnsPerHost:   4,
	}
	return &Provider{
		cfg:          cfg,
		client:       &http.Client{Timeout: cfg.Timeout, Transport: transport},
		streamClient: &http.Client{Transport: transport},
	}
}

// SECTION: Provider interface

func (p *Provider) Name() string { return p.cfg.Name }
func (p *Provider) IsPaid() bool { return false }

func (p *Provider) token() string {
	if p.cfg.TokenFile == "" {
		return p.cfg.Token
	}

	p.mu.RLock()
	if p.cachedToken != "" && time.Since(p.tokenReadAt) < p.cfg.CacheTTL {
		t := p.cachedToken
		p.mu.RUnlock()
		return t
	}
	p.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cachedToken != "" && time.Since(p.tokenReadAt) < p.cfg.CacheTTL {
		return p.cachedToken
	}

	data, err := os.ReadFile(p.cfg.TokenFile)
	if err != nil {
		return p.cachedToken
	}
	p.cachedToken = strings.TrimSpace(string(data))
	p.tokenReadAt = time.Now()
	return p.cachedToken
}

// SECTION: Request/Response handling

func (p *Provider) setHeaders(ctx context.Context, req *http.Request, messages []chatMessage) {
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set(headerEditorVersion, editorVersion)
	req.Header.Set(headerCopilotIntegration, integrationID)
	req.Header.Set("User-Agent", "opencode/1.4.0")
	req.Header.Set("Openai-Intent", "conversation-edits")

	initiator := detectInitiator(messages)
	if p.initiator != nil {
		// Use client ID from context to track state across multiple requests from the same client.
		// LLMHandler ensures this is propagated from authenticated client context.
		id := providers.ClientIDFromContext(ctx)
		if id == "" {
			// For unauthenticated/system clients, fall back to request ID to at least
			// ensure "first call = user" logic per-request.
			id = providers.RequestIDFromContext(ctx)
		}
		if id == "" {
			id = "unknown-client"
		}
		if resolved, err := p.initiator.GetAndRecord(ctx, id, initiator); err == nil {
			initiator = resolved
		}
	}
	req.Header.Set("X-Initiator", initiator)

	if hasVisionContent(messages) {
		req.Header.Set("Copilot-Vision-Request", "true")
	}
	if t := p.token(); t != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+t)
	}
}

// probeBody is a minimal chat request used for health probing.
var probeBody = []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"max_tokens":1}`)

func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.cfg.BaseURL+chatCompletionsPath, bytes.NewReader(probeBody))
	if err != nil {
		return providers.HealthStatus{Status: "error", Reason: err.Error(), TransportState: "unreachable", LastChecked: time.Now()}
	}
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set(headerEditorVersion, editorVersion)
	req.Header.Set(headerCopilotIntegration, integrationID)
	if t := p.token(); t != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+t)
	}

	resp, err := p.client.Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return providers.HealthStatus{Status: "error", Reason: err.Error(), LatencyMs: latency, TransportState: "unreachable", LastChecked: time.Now()}
	}
	defer resp.Body.Close()

	hs := providers.HealthStatus{LatencyMs: latency, LastChecked: time.Now()}
	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == 201:
		hs.Status = "healthy"
		hs.AuthState = healthStateOK
		hs.QuotaState = healthStateOK
		hs.TransportState = healthStateOK
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		hs.Status = "auth_expired"
		hs.AuthState = "expired"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	case resp.StatusCode == 429:
		hs.Status = "quota_exhausted"
		hs.QuotaState = "exhausted"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	default:
		hs.Status = "degraded"
		hs.TransportState = "degraded"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	}
	return hs
}

// resolveURL returns the upstream URL for the given model.
func (p *Provider) resolveURL(model string) string {
	if p.cfg.GitHubModelsURL == "" {
		return p.cfg.BaseURL
	}
	ep := ResolveEndpoint(model)
	if ep == "github-models" {
		return p.cfg.GitHubModelsURL
	}
	return p.cfg.BaseURL
}

// SECTION: Execute

func (p *Provider) Execute(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
	cr := p.parseBody(body)
	body, model := rewriteCopilotModel(body)
	if model == "" {
		model = strings.TrimPrefix(cr.Model, "copilot/")
	}

	// /responses-only models (e.g. gpt-5.5) cannot use /chat/completions.
	// Dispatch through the Responses API adapter instead.
	if isResponsesModel(model) {
		return p.executeResponses(ctx, body, cr.Messages, model)
	}

	url := p.resolveURL(model)
	body = rewriteMaxTokens(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req, cr.Messages)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// Unknown model fallback: if copilot-chat fails with model-not-found, try github-models
	if resp.StatusCode == 400 && ResolveEndpoint(model) == "" && p.cfg.GitHubModelsURL != "" {
		if isModelNotFoundError(respBody) {
			return p.executeOnURL(ctx, body, cr.Messages, p.cfg.GitHubModelsURL)
		}
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("upstream error %d: %s", resp.StatusCode, string(respBody))
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       normalizeChoices(respBody),
		Provider:   p.cfg.Name,
	}, nil
}

// executeOnURL sends a request to a specific URL (used for fallback).
func (p *Provider) executeOnURL(ctx context.Context, body []byte, messages []chatMessage, url string) (*providers.ProxyResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req, messages)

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
		Body:       normalizeChoices(respBody),
		Provider:   p.cfg.Name,
	}, nil
}

// executeResponses dispatches a request to the Copilot /responses endpoint
// for models that do not support /chat/completions (e.g. gpt-5.5).
// The response is translated back to Chat Completions format.
func (p *Provider) executeResponses(ctx context.Context, body []byte, messages []chatMessage, model string) (*providers.ProxyResponse, error) {
	responsesBody, err := convertToResponsesRequest(body)
	if err != nil {
		return nil, fmt.Errorf("build responses request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.BaseURL+responsesPath, bytes.NewReader(responsesBody))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req, messages)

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

	chatBody, err := convertResponsesResponseToChat(respBody, model)
	if err != nil {
		return nil, fmt.Errorf("translate response: %w", err)
	}

	return &providers.ProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       chatBody,
		Provider:   p.cfg.Name,
	}, nil
}

func (p *Provider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	cr := p.parseBody(body)
	body, model := rewriteCopilotModel(body)
	if model == "" {
		model = strings.TrimPrefix(cr.Model, "copilot/")
	}

	// gpt-5.5 and other /responses-only models: streaming via /responses SSE
	// is not yet implemented. Fail loud so callers know to use non-streaming.
	if isResponsesModel(model) {
		return nil, fmt.Errorf("copilot: streaming not supported for %s (/responses endpoint); use non-streaming", model)
	}

	url := p.resolveURL(model)
	body = rewriteMaxTokens(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	p.setHeaders(ctx, req, cr.Messages)

	resp, err := p.streamClient.Do(req)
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
