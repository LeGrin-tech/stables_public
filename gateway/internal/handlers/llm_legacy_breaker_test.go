package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// TestHandleSubProvider_CircuitOpen_Returns503 verifies that when the circuit
// breaker is OPEN for a provider, handleSubProvider returns 503 immediately
// without calling the provider at all (legacy direct path, engine==nil).
func TestHandleSubProvider_CircuitOpen_Returns503(t *testing.T) {
	called := false
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			called = true
			return &providers.ProxyResponse{StatusCode: 200, Body: []byte(`{}`), Provider: "meridian"}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	// Force the circuit open by recording 5 failures
	for i := 0; i < 5; i++ {
		breaker.RecordFailure("meridian")
	}

	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}

	h.handleSubProvider(w, r, sub, []byte(`{}`), meta)

	if called {
		t.Error("expected provider NOT to be called when circuit is OPEN")
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", w.Code)
	}
}

// TestHandleSubProvider_HardFailure_OpensCircuit verifies that a single HTTP 401
// from the legacy direct path immediately opens the circuit breaker.
func TestHandleSubProvider_HardFailure_OpensCircuit(t *testing.T) {
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusUnauthorized,
				Body:       []byte(`{"error":{"message":"invalid api key"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}

	h.handleSubProvider(w, r, sub, []byte(`{}`), meta)

	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after single 401, got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProvider_OrgAccessBlock_OpensCircuit verifies that a Meridian
// org-access block (HTTP 500 + sentinel message) immediately opens the circuit.
func TestHandleSubProvider_OrgAccessBlock_OpensCircuit(t *testing.T) {
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusInternalServerError,
				Body:       []byte(`{"error":{"message":"organization does not have access to Claude"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}

	h.handleSubProvider(w, r, sub, []byte(`{}`), meta)

	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after org-access block, got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProvider_Success_RecordsSuccess verifies that a successful response
// records a circuit breaker success (resetting failure counter).
func TestHandleSubProvider_Success_RecordsSuccess(t *testing.T) {
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusOK,
				Body:       []byte(`{"choices":[]}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	// Pre-load 2 failures; success should reset the counter
	breaker.RecordFailure("meridian")
	breaker.RecordFailure("meridian")

	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}

	h.handleSubProvider(w, r, sub, []byte(`{}`), meta)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	// After success, 4 more failures should not open (counter was reset, need 5 fresh)
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("meridian")
	}
	if breaker.GetState("meridian") != routing.StateClosed {
		t.Errorf("expected CLOSED after success reset, got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProvider_NilBreaker_DoesNotPanic verifies that handleSubProvider
// is safe when no circuit breaker is configured (nil-safe).
func TestHandleSubProvider_NilBreaker_DoesNotPanic(t *testing.T) {
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusUnauthorized,
				Body:       []byte(`{"error":{"message":"invalid api key"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	h := &LLMHandler{breaker: nil}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022"}

	// Must not panic
	h.handleSubProvider(w, r, sub, []byte(`{}`), meta)
}
