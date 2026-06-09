package providers

import (
	"context"
	"io"
	"net/http"
	"time"
)

// SubProvider is the contract for subscription-backed providers (Claude Max, OpenAI Pro, Copilot).
// These are NOT normal API providers — they proxy to external services with separate auth lifecycles.
// See PROVIDER-CONTRACTS.md for the full specification.
type SubProvider interface {
	// Name returns a stable identifier (e.g. "claude-max", "openai-pro-1").
	Name() string

	// IsPaid always returns false for subscription providers.
	IsPaid() bool

	// Health checks the provider's current status.
	Health(ctx context.Context) HealthStatus

	// Execute sends a non-streaming chat completion request.
	// The body is the raw OpenAI-compatible JSON request.
	// Returns the raw response body, HTTP status, and response headers.
	Execute(ctx context.Context, body []byte) (*ProxyResponse, error)

	// ExecuteStream sends a streaming chat completion request.
	// Returns a reader for the SSE stream and response metadata.
	ExecuteStream(ctx context.Context, body []byte) (*ProxyStreamResponse, error)
}

// ProxyResponse wraps a non-streaming response from a subscription proxy.
type ProxyResponse struct {
	StatusCode int
	Body       []byte
	Provider   string      // echoed from Name()
	Model      string      // actual model used upstream
	Headers    http.Header // upstream response headers (optional, for observability)
}

// ProxyStreamResponse wraps a streaming response from a subscription proxy.
type ProxyStreamResponse struct {
	StatusCode int
	Body       io.ReadCloser
	Provider   string
}

type ctxKey string

const (
	requestIDCtxKey ctxKey = "provider_request_id"
	clientIDCtxKey  ctxKey = "provider_client_id"
)

// WithRequestID attaches a request ID to the context for upstream propagation.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDCtxKey, id)
}

// RequestIDFromContext extracts the request ID from context.
func RequestIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDCtxKey).(string); ok {
		return id
	}
	return ""
}

// WithClientID attaches a client ID to the context for stateful provider logic.
func WithClientID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, clientIDCtxKey, id)
}

// ClientIDFromContext extracts the client ID from context.
func ClientIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(clientIDCtxKey).(string); ok {
		return id
	}
	return ""
}

// HealthStatus represents the current state of a subscription provider.
// Fields aligned with PROVIDER-CONTRACTS.md health contract.
type HealthStatus struct {
	Status         string    `json:"status"` // healthy, degraded, error, unconfigured, auth_expired, quota_exhausted, disabled
	Reason         string    `json:"reason,omitempty"`
	LatencyMs      int       `json:"latency_ms,omitempty"`
	LastChecked    time.Time `json:"last_checked"`
	LastSuccess    time.Time `json:"last_success_at,omitempty"`
	AuthState      string    `json:"auth_state,omitempty"`      // ok, expired, unknown
	QuotaState     string    `json:"quota_state,omitempty"`     // ok, exhausted, probably_exhausted, unknown
	TransportState string    `json:"transport_state,omitempty"` // ok, error, timeout
}
