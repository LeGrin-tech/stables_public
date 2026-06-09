package copilot

import (
	"context"
	"fmt"
	"testing"
)

// testModelGPT55 is the model ID used across all tests in this package.
const testModelGPT55 = "gpt-5.5"

// testModelCopilotGPT55Full is the fully-qualified model ID (with provider prefix).
const testModelCopilotGPT55Full = "copilot/gpt-5.5"

// LESSON (2026-05-10): Copilot model presence in GET /models is insufficient.
// `supported_endpoints` controls transport. gpt-5.5 is only accessible via
// /responses, NOT /chat/completions. Always check supported_endpoints before
// routing a new Copilot model to /chat/completions.

// SECTION: Model routing tests

// TestGPT55_UsesResponsesEndpoint verifies that gpt-5.5 is routed to the
// /responses endpoint, not /chat/completions.
func TestGPT55_UsesResponsesEndpoint(t *testing.T) {
	if !isResponsesModel(testModelGPT55) {
		t.Error("gpt-5.5 must be routed to /responses, not /chat/completions")
	}
}

// TestGPT54_UsesCompletionsEndpoint verifies existing gpt-5.4 stays on /chat/completions.
func TestGPT54_UsesCompletionsEndpoint(t *testing.T) {
	if isResponsesModel("gpt-5.4") {
		t.Error("gpt-5.4 must stay on /chat/completions, not /responses")
	}
}

// TestGPT4o_UsesCompletionsEndpoint verifies gpt-4o stays on /chat/completions.
func TestGPT4o_UsesCompletionsEndpoint(t *testing.T) {
	if isResponsesModel("gpt-4o") {
		t.Error("gpt-4o must stay on /chat/completions, not /responses")
	}
}

// SECTION: Streaming tests

// TestGPT55_StreamFailsLoud verifies that streaming for gpt-5.5 returns a
// typed error (not a silent 400) since /responses SSE is not yet implemented.
func TestGPT55_StreamFailsLoud(t *testing.T) {
	p := &Provider{cfg: Config{
		Name:    "copilot",
		BaseURL: "https://api.githubcopilot.com",
	}}
	body := []byte(fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}],"stream":true}`, testModelCopilotGPT55Full))
	_, err := p.ExecuteStream(context.Background(), body)
	if err == nil {
		t.Fatal("ExecuteStream for gpt-5.5 must return an error (streaming not supported)")
	}
	if !containsStr(err.Error(), "streaming not supported") {
		t.Errorf("error must mention 'streaming not supported', got: %v", err)
	}
}

// TestGPT55_StreamError_MessageIsClientVisible verifies the streaming error
// message is surfaced clearly and is client-visible (not swallowed by handler).
func TestGPT55_StreamError_MessageIsClientVisible(t *testing.T) {
	p := &Provider{cfg: Config{
		Name:    "copilot",
		BaseURL: "https://api.githubcopilot.com",
	}}
	body := []byte(fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}],"stream":true}`, testModelCopilotGPT55Full))
	_, err := p.ExecuteStream(context.Background(), body)
	if err == nil {
		t.Fatal("ExecuteStream for gpt-5.5 must return an error")
	}
	msg := err.Error()
	if msg == "" {
		t.Error("streaming error message must not be empty")
	}
	if !containsStr(msg, "streaming not supported") && !containsStr(msg, testModelGPT55) {
		t.Errorf("streaming error must mention 'streaming not supported' or 'gpt-5.5', got: %q", msg)
	}
}

// SECTION: String helpers (shared across test files in this package)

func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsSubstring(s, sub))
}

func containsSubstring(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
