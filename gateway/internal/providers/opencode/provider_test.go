package opencode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNew_Defaults(t *testing.T) {
	p := New(Config{})
	if p.Name() != "opencode" {
		t.Errorf("expected name 'opencode', got %q", p.Name())
	}
	if p.IsPaid() {
		t.Error("opencode should not be paid")
	}
}

func TestStripModelPrefix(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{`{"model":"opencode/claude-opus-4-6","messages":[]}`, `claude-opus-4-6`},
		{`{"model":"gpt-4o","messages":[]}`, `gpt-4o`},
		{`{"model":"opencode/gpt-4o-mini"}`, `gpt-4o-mini`},
		{`{invalid`, ``}, // returns original on parse error
	}
	for _, tc := range cases {
		out := stripModelPrefix([]byte(tc.input))
		if tc.expected == "" {
			// Invalid JSON — should return original
			if string(out) != tc.input {
				t.Errorf("invalid JSON: expected original back")
			}
			continue
		}
		if !strings.Contains(string(out), `"`+tc.expected+`"`) {
			t.Errorf("stripModelPrefix(%s) = %s, want model %q", tc.input, out, tc.expected)
		}
	}
}

func TestHealth_Unconfigured(t *testing.T) {
	p := New(Config{})
	h := p.Health(context.Background())
	if h.Status != "unconfigured" {
		t.Errorf("expected unconfigured, got %q", h.Status)
	}
}

func TestHealth_Configured(t *testing.T) {
	p := New(Config{APIKey: "test-key"})
	h := p.Health(context.Background())
	if h.Status != "healthy" {
		t.Errorf("expected healthy, got %q", h.Status)
	}
}

func TestExecute_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing auth header")
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "opencode/") {
			t.Error("model prefix was not stripped")
		}
		w.WriteHeader(200)
		w.Write([]byte(`{"id":"resp-1","model":"gpt-4o","choices":[]}`))
	}))
	defer srv.Close()

	p := New(Config{BaseURL: srv.URL, APIKey: "test-key"})
	resp, err := p.Execute(context.Background(), []byte(`{"model":"opencode/gpt-4o","messages":[]}`))
	if err != nil {
		t.Fatalf("execute error: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
	if resp.Provider != "opencode" {
		t.Errorf("expected provider opencode, got %q", resp.Provider)
	}
}

func TestExecuteStream_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		w.Write([]byte("data: {\"id\":\"chunk-1\"}\n\n"))
	}))
	defer srv.Close()

	p := New(Config{BaseURL: srv.URL, APIKey: "test-key"})
	resp, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","stream":true}`))
	if err != nil {
		t.Fatalf("stream error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("expected 200, got %d", resp.StatusCode)
	}
}

func TestExecuteStream_Error(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(429)
		w.Write([]byte(`{"error":"rate limited"}`))
	}))
	defer srv.Close()

	p := New(Config{BaseURL: srv.URL, APIKey: "test-key"})
	_, err := p.ExecuteStream(context.Background(), []byte(`{"model":"gpt-4o","stream":true}`))
	if err == nil {
		t.Fatal("expected error for 429")
	}
	if !strings.Contains(err.Error(), "429") {
		t.Errorf("error should mention status code: %v", err)
	}
}
