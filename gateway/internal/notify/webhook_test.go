package notify_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/notify"
)

// TestNoopNotifier_DoesNothing verifies the noop implementation never panics.
func TestNoopNotifier_DoesNothing(t *testing.T) {
	n := notify.NoopNotifier{}
	n.HardFailure("copilot", "auth_failed_401", 600) // must not panic
}

// TestNotifierFromURL_EmptyURL returns NoopNotifier.
func TestNotifierFromURL_EmptyURL(t *testing.T) {
	n := notify.NotifierFromURL("")
	if _, ok := n.(notify.NoopNotifier); !ok {
		t.Fatalf("expected NoopNotifier for empty URL, got %T", n)
	}
}

// TestNotifierFromURL_NonEmptyURL returns WebhookNotifier.
func TestNotifierFromURL_NonEmptyURL(t *testing.T) {
	n := notify.NotifierFromURL("http://example.com/hook")
	if _, ok := n.(*notify.WebhookNotifier); !ok {
		t.Fatalf("expected *WebhookNotifier for non-empty URL, got %T", n)
	}
}

// TestWebhookNotifier_DeliveryPayload verifies the JSON payload shape and field values.
func TestWebhookNotifier_DeliveryPayload(t *testing.T) {
	var mu sync.Mutex
	var received []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		buf := make([]byte, r.ContentLength)
		r.Body.Read(buf)
		received = buf
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	n := notify.NewWebhookNotifier(srv.URL)
	n.HardFailure("codex", "auth_failed_401", 600)

	// Wait for async delivery (up to 2s).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := len(received)
		mu.Unlock()
		if got > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()

	if len(received) == 0 {
		t.Fatal("webhook was not called within 2s")
	}

	var payload notify.HardFailurePayload
	if err := json.Unmarshal(received, &payload); err != nil {
		t.Fatalf("invalid JSON payload: %v", err)
	}

	if payload.Event != "provider.hard_failed" {
		t.Errorf("event = %q, want provider.hard_failed", payload.Event)
	}
	if payload.Provider != "codex" {
		t.Errorf("provider = %q, want codex", payload.Provider)
	}
	if payload.Reason != "auth_failed_401" {
		t.Errorf("reason = %q, want auth_failed_401", payload.Reason)
	}
	if payload.RecoveryTimeoutSec != 600 {
		t.Errorf("recovery_timeout_sec = %d, want 600", payload.RecoveryTimeoutSec)
	}
	if payload.Timestamp == "" {
		t.Error("timestamp must not be empty")
	}
}

// TestWebhookNotifier_FailOpen_BadURL verifies that a bad URL does not panic or block.
func TestWebhookNotifier_FailOpen_BadURL(t *testing.T) {
	n := notify.NewWebhookNotifier("http://127.0.0.1:0/nonexistent")
	// Must return immediately (fire-and-forget).
	done := make(chan struct{})
	go func() {
		n.HardFailure("meridian", "org_access_block", 600)
		close(done)
	}()
	select {
	case <-done:
		// Good — returned immediately.
	case <-time.After(100 * time.Millisecond):
		t.Fatal("HardFailure blocked for >100ms on bad URL")
	}
}

// TestWebhookNotifier_FailOpen_Non2xx verifies non-2xx responses are logged but do not panic.
func TestWebhookNotifier_FailOpen_Non2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	n := notify.NewWebhookNotifier(srv.URL)
	n.HardFailure("copilot", "auth_failed_403", 600) // must not panic
	time.Sleep(200 * time.Millisecond)               // let goroutine finish
}

// TestReasonFromHTTPStatus verifies the reason string mapping.
func TestReasonFromHTTPStatus(t *testing.T) {
	cases := []struct {
		code   int
		reason string
	}{
		{401, "auth_failed_401"},
		{403, "auth_failed_403"},
		{500, "http_500"},
		{429, "http_429"},
	}
	for _, tc := range cases {
		got := notify.ReasonFromHTTPStatus(tc.code)
		if got != tc.reason {
			t.Errorf("ReasonFromHTTPStatus(%d) = %q, want %q", tc.code, got, tc.reason)
		}
	}
}
