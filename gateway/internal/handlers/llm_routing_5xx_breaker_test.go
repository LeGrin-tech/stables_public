package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// TestTrySubProvider_HTTP5xx_RecordsCircuitBreakerFailure verifies that when a
// subscription provider returns HTTP 500 (e.g. "organization does not have access
// to Claude"), the circuit breaker records a failure so subsequent requests skip
// the provider immediately rather than hammering it.
func TestTrySubProvider_HTTP5xx_RecordsCircuitBreakerFailure(t *testing.T) {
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
	h := &LLMHandler{
		breaker: breaker,
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022", Stream: false}

	// isLast=true so the error is written to w
	h.trySubProvider(w, r, sub, []byte(`{"model":"claude-3-5-sonnet-20241022"}`), meta, true)

	// The circuit breaker must have recorded a failure for "meridian"
	// After 3 failures the breaker opens; after 1 failure the count should be 1.
	// We verify by recording 2 more failures and checking the breaker opens.
	breaker.RecordFailure("meridian")
	breaker.RecordFailure("meridian")

	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit breaker to be OPEN after 3 failures (1 from HTTP 500 + 2 manual), got %s",
			breaker.GetState("meridian"))
	}
}

// TestTrySubProvider_HTTP500_FallsBackToNextCandidate verifies that a non-last
// provider returning HTTP 500 causes trySubProvider to return false (allowing
// the caller to try the next candidate).
func TestTrySubProvider_HTTP500_FallsBackToNextCandidate(t *testing.T) {
	sub := &mockSubProvider{
		name: "copilot",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusInternalServerError,
				Body:       []byte(`{"error":{"message":"service unavailable"}}`),
				Provider:   "copilot",
			}, nil
		},
	}

	h := &LLMHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "gpt-4o", Stream: false}

	// isLast=false: should return false so caller can try next candidate
	result := h.trySubProvider(w, r, sub, []byte(`{"model":"gpt-4o"}`), meta, false)

	if result {
		t.Error("expected trySubProvider to return false for HTTP 500 non-last provider, got true")
	}
}

// TestTrySubProvider_HTTP200_RecordsCircuitBreakerSuccess verifies that a
// successful HTTP 200 response still records a circuit breaker success.
func TestTrySubProvider_HTTP200_RecordsCircuitBreakerSuccess(t *testing.T) {
	sub := &mockSubProvider{
		name: "meridian",
		execFn: func(ctx context.Context, body []byte) (*providers.ProxyResponse, error) {
			return &providers.ProxyResponse{
				StatusCode: http.StatusOK,
				Body:       []byte(`{"choices":[{"message":{"content":"hello"}}]}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	// Pre-load 2 failures so one success won't close but we can verify it was called
	breaker.RecordFailure("meridian")
	breaker.RecordFailure("meridian")

	h := &LLMHandler{
		breaker: breaker,
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022", Stream: false}

	result := h.trySubProvider(w, r, sub, []byte(`{"model":"claude-3-5-sonnet-20241022"}`), meta, true)

	if !result {
		t.Error("expected trySubProvider to return true for HTTP 200")
	}
	// After 2 failures + 1 success, failures should be reset (CLOSED state resets on success)
	// Add 2 more failures — if success was recorded, we need 3 total to open; if not, only 2 more
	breaker.RecordFailure("meridian")
	breaker.RecordFailure("meridian")
	// State should still be CLOSED (2 failures after success reset, not 3 total)
	if breaker.GetState("meridian") != routing.StateClosed {
		t.Errorf("expected CLOSED after success reset, got %s", breaker.GetState("meridian"))
	}
}

// TestTrySubProvider_HTTP401_ImmediatelyOpensCircuit verifies that a single HTTP 401
// (auth failure) immediately opens the circuit breaker via RecordHardFailure,
// protecting all subsequent users without needing 3 consecutive failures.
func TestTrySubProvider_HTTP401_ImmediatelyOpensCircuit(t *testing.T) {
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
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022", Stream: false}

	h.trySubProvider(w, r, sub, []byte(`{"model":"claude-3-5-sonnet-20241022"}`), meta, true)

	// Single 401 must immediately open the circuit — no threshold needed.
	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after single HTTP 401, got %s", breaker.GetState("meridian"))
	}
}

// TestTrySubProvider_OrgAccessBlock_ImmediatelyOpensCircuit verifies that a
// Meridian "organization does not have access" 500 immediately opens the circuit.
func TestTrySubProvider_OrgAccessBlock_ImmediatelyOpensCircuit(t *testing.T) {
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
	meta := chatCompletionMeta{Model: "claude-3-5-sonnet-20241022", Stream: false}

	h.trySubProvider(w, r, sub, []byte(`{"model":"claude-3-5-sonnet-20241022"}`), meta, false)

	// Single org-access block must immediately open the circuit.
	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after org-access block, got %s", breaker.GetState("meridian"))
	}
}
