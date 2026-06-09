package agency

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPTool_POST(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 1024)
		n, _ := r.Body.Read(b)
		gotBody = string(b[:n])
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"result":"42"}`)
	}))
	defer srv.Close()

	exec := NewHTTPToolExecutor([]ToolDef{
		{Name: "calc", Endpoint: srv.URL + "/calc", Method: "POST"},
	})

	result := exec.Execute(context.Background(), ToolCall{
		ID: "t1", Name: "calc", Input: json.RawMessage(`{"expr":"6*7"}`),
	})

	if result.IsError {
		t.Errorf("unexpected error: %s", result.Content)
	}
	if result.Content != `{"result":"42"}` {
		t.Errorf("unexpected content: %s", result.Content)
	}
	if result.ToolCallID != "t1" {
		t.Errorf("expected tool_call_id=t1, got %s", result.ToolCallID)
	}
	if gotBody != `{"expr":"6*7"}` {
		t.Errorf("unexpected body sent: %s", gotBody)
	}
}

func TestHTTPTool_GET_WithPathParam(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `{"name":"towel"}`)
	}))
	defer srv.Close()

	exec := NewHTTPToolExecutor([]ToolDef{
		{Name: "get_item", Endpoint: srv.URL + "/items/{id}", Method: "GET"},
	})

	result := exec.Execute(context.Background(), ToolCall{
		ID: "t2", Name: "get_item", Input: json.RawMessage(`{"id":"42"}`),
	})

	if result.IsError {
		t.Errorf("unexpected error: %s", result.Content)
	}
	if gotPath != "/items/42" {
		t.Errorf("expected /items/42, got %s", gotPath)
	}
	if result.Content != `{"name":"towel"}` {
		t.Errorf("unexpected content: %s", result.Content)
	}
}

func TestHTTPTool_UnknownTool(t *testing.T) {
	exec := NewHTTPToolExecutor(nil)
	result := exec.Execute(context.Background(), ToolCall{ID: "t1", Name: "missing"})

	if !result.IsError {
		t.Error("expected error for unknown tool")
	}
	if result.Content != "unknown tool: missing" {
		t.Errorf("unexpected error message: %s", result.Content)
	}
}

func TestHTTPTool_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "internal error")
	}))
	defer srv.Close()

	exec := NewHTTPToolExecutor([]ToolDef{
		{Name: "broken", Endpoint: srv.URL + "/broken", Method: "POST"},
	})

	result := exec.Execute(context.Background(), ToolCall{
		ID: "t1", Name: "broken", Input: json.RawMessage(`{}`),
	})

	if !result.IsError {
		t.Error("expected error for server 500")
	}
}

func TestHTTPTool_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Second):
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	exec := NewHTTPToolExecutor([]ToolDef{
		{Name: "slow", Endpoint: srv.URL + "/slow", Method: "GET", Timeout: 10 * time.Millisecond},
	})

	result := exec.Execute(context.Background(), ToolCall{
		ID: "t1", Name: "slow", Input: json.RawMessage(`{}`),
	})

	if !result.IsError {
		t.Error("expected error for timeout")
	}
}

func TestExpandEndpoint(t *testing.T) {
	tests := []struct {
		endpoint string
		input    string
		want     string
	}{
		{"/items/{id}", `{"id":"42"}`, "/items/42"},
		{"/items/{id}/sub/{sub}", `{"id":"1","sub":"detail"}`, "/items/1/sub/detail"},
		{"/plain", `{"id":"42"}`, "/plain"},
		{"/items/{id}", `invalid`, "/items/{id}"},
	}

	for _, tt := range tests {
		got := expandEndpoint(tt.endpoint, json.RawMessage(tt.input))
		if got != tt.want {
			t.Errorf("expandEndpoint(%q, %s) = %q, want %q", tt.endpoint, tt.input, got, tt.want)
		}
	}
}
