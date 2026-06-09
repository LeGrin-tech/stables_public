package httpproxy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProvider_Name(t *testing.T) {
	p := New(Config{Name: "test-sub"})
	if p.Name() != "test-sub" {
		t.Errorf("expected test-sub, got %s", p.Name())
	}
}

func TestProvider_IsPaid(t *testing.T) {
	p := New(Config{Name: "sub"})
	if p.IsPaid() {
		t.Error("subscription provider should not be paid")
	}
}

func TestProvider_Health_Healthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"status":"ok"}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "test", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %s", h.Status)
	}
	if h.LatencyMs < 0 {
		t.Error("expected non-negative latency")
	}
}

func TestProvider_Health_Error(t *testing.T) {
	p := New(Config{Name: "test", BaseURL: "http://127.0.0.1:1"}) // unreachable
	h := p.Health(context.Background())
	if h.Status != "error" {
		t.Errorf("expected error, got %s", h.Status)
	}
}

func TestProvider_Health_Degraded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	p := New(Config{Name: "test", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "degraded" {
		t.Errorf("expected degraded, got %s", h.Status)
	}
}

func TestProvider_Health_AuthExpired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	p := New(Config{Name: "test", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "auth_expired" {
		t.Errorf("expected auth_expired, got %s", h.Status)
	}
	if h.AuthState != "expired" {
		t.Errorf("expected auth_state=expired, got %s", h.AuthState)
	}
}

func TestProvider_Health_QuotaExhausted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	p := New(Config{Name: "test", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.Status != "quota_exhausted" {
		t.Errorf("expected quota_exhausted, got %s", h.Status)
	}
	if h.QuotaState != "exhausted" {
		t.Errorf("expected quota_state=exhausted, got %s", h.QuotaState)
	}
}

func TestProvider_Health_Healthy_StateFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	p := New(Config{Name: "test", BaseURL: srv.URL})
	h := p.Health(context.Background())
	if h.AuthState != "ok" || h.QuotaState != "ok" || h.TransportState != "ok" {
		t.Errorf("expected all states ok, got auth=%s quota=%s transport=%s", h.AuthState, h.QuotaState, h.TransportState)
	}
}

func TestProvider_Health_Error_TransportState(t *testing.T) {
	p := New(Config{Name: "test", BaseURL: "http://127.0.0.1:1"})
	h := p.Health(context.Background())
	if h.TransportState != "unreachable" {
		t.Errorf("expected transport_state=unreachable, got %s", h.TransportState)
	}
}

func TestProvider_Execute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("expected /v1/chat/completions, got %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("expected auth header, got %s", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"hello"}}]}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "sub", BaseURL: srv.URL, AuthHeader: "Bearer test-key"})
	resp, err := p.Execute(context.Background(), []byte(`{"model":"gpt-4o","messages":[]}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	if resp.Provider != "sub" {
		t.Errorf("expected provider sub, got %s", resp.Provider)
	}
	if string(resp.Body) != `{"choices":[{"message":{"content":"hello"}}]}` {
		t.Errorf("unexpected body: %s", resp.Body)
	}
}

func TestProvider_Execute_UpstreamError(t *testing.T) {
	p := New(Config{Name: "sub", BaseURL: "http://127.0.0.1:1"})
	_, err := p.Execute(context.Background(), []byte(`{}`))
	if err == nil {
		t.Error("expected error for unreachable upstream")
	}
}

func TestProvider_ExecuteStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: {\"chunk\":1}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	p := New(Config{Name: "sub", BaseURL: srv.URL})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","stream":true}`))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()
	if resp.Provider != "sub" {
		t.Errorf("expected provider sub, got %s", resp.Provider)
	}
}

func TestProvider_ExecuteStream_UpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"error":"server error"}`)
	}))
	defer srv.Close()

	p := New(Config{Name: "sub", BaseURL: srv.URL})
	_, err := p.ExecuteStream(context.Background(), []byte(`{}`))
	if err == nil {
		t.Error("expected error for 500 response")
	}
}
