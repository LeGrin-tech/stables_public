package handlers

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// mockStreamProvider extends mockSubProvider with a configurable ExecuteStream.
type mockStreamProvider struct {
	mockSubProvider
	streamFn func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error)
}

func (m *mockStreamProvider) ExecuteStream(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
	if m.streamFn != nil {
		return m.streamFn(ctx, body)
	}
	return nil, nil
}

// okStreamBody returns an io.ReadCloser that yields the given SSE data then EOF.
func okStreamBody(data string) io.ReadCloser {
	return io.NopCloser(strings.NewReader(data))
}

type partialStreamBody struct {
	data []byte
	read bool
}

func (p *partialStreamBody) Read(buf []byte) (int, error) {
	if p.read {
		return 0, io.ErrUnexpectedEOF
	}
	p.read = true
	n := copy(buf, p.data)
	return n, io.ErrUnexpectedEOF
}

func (p *partialStreamBody) Close() error { return nil }

// TestHandleSubProviderStream_CircuitOpen_Returns503 verifies that when the circuit
// breaker is OPEN for a provider, handleSubProviderStream returns 503 immediately
// without calling the provider at all (legacy direct streaming path, engine==nil).
func TestHandleSubProviderStream_CircuitOpen_Returns503(t *testing.T) {
	called := false
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			called = true
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusOK,
				Body:       okStreamBody("data: {}\n\n"),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	for i := 0; i < 5; i++ {
		breaker.RecordFailure("meridian")
	}

	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	if called {
		t.Error("expected provider NOT to be called when circuit is OPEN")
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("expected 503, got %d", w.Code)
	}
}

// TestHandleSubProviderStream_HardFailure_HTTP401_OpensCircuit verifies that a
// single HTTP 401 from the streaming path immediately opens the circuit breaker.
func TestHandleSubProviderStream_HardFailure_HTTP401_OpensCircuit(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusUnauthorized,
				Body:       okStreamBody(`{"error":{"message":"invalid api key"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after single 401, got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProviderStream_HardFailure_HTTP403_OpensCircuit verifies that a
// single HTTP 403 from the streaming path immediately opens the circuit breaker.
func TestHandleSubProviderStream_HardFailure_HTTP403_OpensCircuit(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "copilot"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusForbidden,
				Body:       okStreamBody(`{"error":{"message":"token expired"}}`),
				Provider:   "copilot",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "gpt-4o", "client-1", time.Now())

	if breaker.GetState("copilot") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after single 403, got %s", breaker.GetState("copilot"))
	}
}

// TestHandleSubProviderStream_TransientFailure_HTTP500_RecordsFailure verifies that
// an HTTP 500 from the streaming path records a transient failure (not hard failure).
func TestHandleSubProviderStream_TransientFailure_HTTP500_RecordsFailure(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusInternalServerError,
				Body:       okStreamBody(`{"error":{"message":"internal server error"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	// One 500 should not open the circuit (threshold is 5), but should record a failure.
	// Verify by adding 4 more failures and checking the circuit opens.
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("meridian")
	}
	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after 5 failures (1 HTTP 500 + 4 manual), got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProviderStream_ExecuteStreamError_RecordsFailure verifies that a
// connection-level error from ExecuteStream records a transient failure.
func TestHandleSubProviderStream_ExecuteStreamError_RecordsFailure(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return nil, io.ErrUnexpectedEOF
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502, got %d", w.Code)
	}
	// One failure recorded; 4 more should open the circuit.
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("meridian")
	}
	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after 5 failures, got %s", breaker.GetState("meridian"))
	}
}

// TestHandleSubProviderStream_Success_RecordsSuccess verifies that a successful
// stream records a circuit breaker success (resetting failure counter).
func TestHandleSubProviderStream_Success_RecordsSuccess(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusOK,
				Body:       okStreamBody("data: {\"choices\":[]}\n\ndata: [DONE]\n\n"),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("meridian")
	}

	h := &LLMHandler{breaker: breaker}
	// Use a ResponseRecorder that implements http.Flusher.
	w := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	// After success, 4 more failures should not open (counter was reset, need 5 fresh).
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("meridian")
	}
	if breaker.GetState("meridian") != routing.StateClosed {
		t.Errorf("expected CLOSED after success reset, got %s", breaker.GetState("meridian"))
	}
}

func TestHandleSubProviderStream_UnexpectedEOF_WritesDoneAndLogsFailure(t *testing.T) {
	var logBuf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(prev)

	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "copilot"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusOK,
				Body:       &partialStreamBody{data: []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")},
				Provider:   "copilot",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	r = r.WithContext(context.WithValue(r.Context(), requestIDKey, "req_stream_partial"))

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "gpt-4o", "client-1", time.Now())

	body := w.Body.String()
	if !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("expected graceful [DONE] terminator, got body=%q", body)
	}
	if !strings.Contains(logBuf.String(), "incomplete_chunked_read") {
		t.Fatalf("expected stream log to include incomplete_chunked_read, got %q", logBuf.String())
	}
	// One failure was recorded; four more should open the circuit.
	for i := 0; i < 4; i++ {
		breaker.RecordFailure("copilot")
	}
	if breaker.GetState("copilot") != routing.StateOpen {
		t.Fatalf("expected circuit OPEN after incomplete chunk read + 4 failures, got %s", breaker.GetState("copilot"))
	}
}

// TestHandleSubProviderStream_NilBreaker_DoesNotPanic verifies that
// handleSubProviderStream is safe when no circuit breaker is configured.
func TestHandleSubProviderStream_NilBreaker_DoesNotPanic(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusUnauthorized,
				Body:       okStreamBody(`{"error":{"message":"invalid api key"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	h := &LLMHandler{breaker: nil}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	// Must not panic.
	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())
}

// TestHandleSubProviderStream_OrgAccessBlock_InStreamInitBody_OpensCircuit verifies
// that an org-access block message arriving in a non-200 stream-init body immediately
// opens the circuit breaker (hard failure), not just a transient failure.
//
// This is the gap: HTTP 500 + org-access sentinel body was previously treated as a
// transient failure because the body was never read in the streaming init path.
func TestHandleSubProviderStream_OrgAccessBlock_InStreamInitBody_OpensCircuit(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusInternalServerError,
				Body:       okStreamBody(`{"error":{"message":"Your organization does not have access to Claude"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	// A single org-access block must immediately open the circuit (hard failure),
	// not merely record a transient failure that requires 3 hits to open.
	if breaker.GetState("meridian") != routing.StateOpen {
		t.Errorf("expected circuit OPEN after org-access block in stream-init body, got %s", breaker.GetState("meridian"))
	}
	if w.Code != http.StatusBadGateway {
		t.Errorf("expected 502 response, got %d", w.Code)
	}
}

// TestHandleSubProviderStream_OrgAccessBlock_HTTP500_NotTransient verifies that
// the org-access block detection in the stream-init body does NOT accidentally
// treat a plain HTTP 500 (no sentinel) as a hard failure.
func TestHandleSubProviderStream_OrgAccessBlock_HTTP500_NotTransient(t *testing.T) {
	sub := &mockStreamProvider{
		mockSubProvider: mockSubProvider{name: "meridian"},
		streamFn: func(ctx context.Context, body []byte) (*providers.ProxyStreamResponse, error) {
			return &providers.ProxyStreamResponse{
				StatusCode: http.StatusInternalServerError,
				Body:       okStreamBody(`{"error":{"message":"internal server error"}}`),
				Provider:   "meridian",
			}, nil
		},
	}

	breaker := routing.NewCircuitBreaker(nil)
	h := &LLMHandler{breaker: breaker}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)

	h.handleSubProviderStream(w, r, sub, []byte(`{}`), "claude-3-5-sonnet-20241022", "client-1", time.Now())

	// Plain 500 without org-access sentinel must NOT open the circuit immediately.
	if breaker.GetState("meridian") == routing.StateOpen {
		t.Errorf("expected circuit NOT open after plain 500 (no org-access block), got OPEN")
	}
}

// flusherRecorder wraps httptest.ResponseRecorder to implement http.Flusher,
// enabling tests that exercise the streaming path (which requires a Flusher).
type flusherRecorder struct {
	*httptest.ResponseRecorder
}

func (f *flusherRecorder) Flush() {}
