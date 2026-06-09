// Package notify provides operator alerting for critical gateway events.
// The primary use case is notifying operators when a provider circuit breaker
// opens due to a hard failure (auth error, org-access block) that requires
// manual intervention (key rotation, subscription fix).
//
// All notifications are fire-and-forget: they never block the request path.
// A failed notification is logged but does not affect routing decisions.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"
)

// Notifier is the interface for operator alerting.
// Implementations must be safe for concurrent use and must not block.
type Notifier interface {
	// HardFailure is called when a provider circuit breaker opens due to a
	// hard failure. provider is the provider name, reason is a short human-readable
	// description (e.g. "auth_failed", "org_access_block"), and recoveryTimeoutSec
	// is how long the circuit will stay open before a probe is allowed.
	HardFailure(provider, reason string, recoveryTimeoutSec int)
}

// NoopNotifier is a Notifier that does nothing. Used when no webhook is configured.
type NoopNotifier struct{}

func (NoopNotifier) HardFailure(_, _ string, _ int) {}

// HardFailurePayload is the JSON body sent to the webhook URL.
type HardFailurePayload struct {
	Event              string `json:"event"`
	Provider           string `json:"provider"`
	Reason             string `json:"reason"`
	RecoveryTimeoutSec int    `json:"recovery_timeout_sec"`
	Timestamp          string `json:"timestamp"`
}

// WebhookNotifier sends operator alerts as HTTP POST requests to a configured URL.
// Requests are fire-and-forget: a 5-second timeout is applied and failures are
// logged but never propagated to the caller.
type WebhookNotifier struct {
	url    string
	client *http.Client
}

// NewWebhookNotifier creates a WebhookNotifier for the given URL.
// The URL must be non-empty; callers should use NoopNotifier when no URL is configured.
func NewWebhookNotifier(url string) *WebhookNotifier {
	return &WebhookNotifier{
		url: url,
		client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// HardFailure fires a webhook notification asynchronously.
// It never blocks the caller and never panics.
func (w *WebhookNotifier) HardFailure(provider, reason string, recoveryTimeoutSec int) {
	payload := HardFailurePayload{
		Event:              "provider.hard_failed",
		Provider:           provider,
		Reason:             reason,
		RecoveryTimeoutSec: recoveryTimeoutSec,
		Timestamp:          time.Now().UTC().Format(time.RFC3339),
	}
	go w.send(payload)
}

func (w *WebhookNotifier) send(payload HardFailurePayload) {
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("[notify] failed to marshal hard-failure payload: %v", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		log.Printf("[notify] failed to build webhook request: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := w.client.Do(req)
	if err != nil {
		log.Printf("[notify] webhook delivery failed provider=%s reason=%s: %v", payload.Provider, payload.Reason, err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		log.Printf("[notify] webhook returned non-2xx provider=%s reason=%s status=%d", payload.Provider, payload.Reason, resp.StatusCode)
		return
	}

	log.Printf("[notify] hard-failure alert delivered provider=%s reason=%s", payload.Provider, payload.Reason)
}

// NotifierFromURL returns a WebhookNotifier if url is non-empty, otherwise NoopNotifier.
// This is the canonical factory for wiring from environment variables.
func NotifierFromURL(url string) Notifier {
	if url == "" {
		return NoopNotifier{}
	}
	return NewWebhookNotifier(url)
}

// ReasonFromHTTPStatus returns a short reason string for use in HardFailure notifications.
func ReasonFromHTTPStatus(statusCode int) string {
	switch statusCode {
	case http.StatusUnauthorized:
		return "auth_failed_401"
	case http.StatusForbidden:
		return "auth_failed_403"
	default:
		return fmt.Sprintf("http_%d", statusCode)
	}
}
