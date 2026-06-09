package main

// RED PHASE — E2E test for OpenAI Chat non-streaming.
//
// This test calls the gateway at http://localhost:8080 (docker compose up).
// It SKIPS when OPENAI_API_KEY is absent.
// It FAILS when the key is present but the openai provider is not wired — which
// is the expected state right now (no internal/providers/openai package exists).
//
// GREEN-on-arrival is only allowed with strict proof that the wiring is complete.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	openAIE2EGatewayURL = "http://localhost:8080"
	openAIE2EModel      = "openai/gpt-4o"
	openAIE2EMarker     = "stables-openai-e2e"
	openAIE2EAdminKey   = "admin-key-test" // matches harness default; real deploy uses env
)

// TestOpenAIChatNonStreaming is the RED-phase E2E test for OpenAI chat completions.
//
// Prerequisites:
//   - docker compose up (gateway listening on :8080)
//   - OPENAI_API_KEY env var set to a valid key
//   - GATEWAY_API_KEY env var set (or falls back to openAIE2EAdminKey)
//
// The test will FAIL until:
//  1. internal/providers/openai package is implemented
//  2. The provider is registered in the gateway startup
//  3. Routing for model prefix "openai/" is wired
func TestOpenAIChatNonStreaming(t *testing.T) {
	// --- Skip guard ---
	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		t.Skip("OPENAI_API_KEY not set — skipping real OpenAI E2E test")
	}

	// Gateway client API key (the key used to authenticate with OUR gateway, not OpenAI).
	gatewayKey := os.Getenv("GATEWAY_API_KEY")
	if gatewayKey == "" {
		gatewayKey = openAIE2EAdminKey
	}

	// --- Build request body ---
	reqBody := map[string]interface{}{
		"model": openAIE2EModel,
		"messages": []map[string]string{
			{
				"role":    "user",
				"content": fmt.Sprintf("Reply with exactly the word: %s", openAIE2EMarker),
			},
		},
		"max_tokens": 16,
		"stream":     false,
	}
	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		t.Fatalf("failed to marshal request body: %v", err)
	}

	// --- Gateway liveness check (skip if docker compose is not up) ---
	liveClient := &http.Client{Timeout: 2 * time.Second}
	if _, liveErr := liveClient.Get(openAIE2EGatewayURL + "/health"); liveErr != nil {
		t.Skipf("gateway not reachable at %s (docker compose up?): %v", openAIE2EGatewayURL, liveErr)
	}

	// --- Send request ---
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(
		http.MethodPost,
		openAIE2EGatewayURL+"/v1/chat/completions",
		bytes.NewReader(bodyBytes),
	)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+gatewayKey)

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed (is docker compose up?): %v", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("failed to read response body: %v", err)
	}

	// --- Assertion 1: HTTP 200 ---
	if resp.StatusCode == http.StatusUnauthorized && strings.Contains(string(rawBody), "invalid API key") {
		t.Skipf("gateway API key is not valid for local live E2E (set GATEWAY_API_KEY or seed a local client): %s", string(rawBody))
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d — body: %s", resp.StatusCode, string(rawBody))
	}

	// --- Assertion 2: X-Provider-Used == "openai" (prevents silent fallback) ---
	providerUsed := resp.Header.Get("X-Provider-Used")
	if providerUsed != "openai" {
		t.Errorf("expected X-Provider-Used=openai, got %q — silent fallback detected or provider not wired", providerUsed)
	}

	// --- Assertion 3: Response is JSON (not SSE) ---
	contentType := resp.Header.Get("Content-Type")
	if strings.Contains(contentType, "text/event-stream") {
		t.Errorf("expected JSON response, got SSE content-type: %s", contentType)
	}

	// --- Parse JSON ---
	var chatResp struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Choices []struct {
			Index   int `json:"index"`
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawBody, &chatResp); err != nil {
		t.Fatalf("response is not valid JSON: %v — body: %s", err, string(rawBody))
	}

	// --- Assertion 4: len(choices) > 0 ---
	if len(chatResp.Choices) == 0 {
		t.Fatalf("expected at least one choice, got 0 — body: %s", string(rawBody))
	}

	// --- Assertion 5: choices[0].message.role == "assistant" ---
	role := chatResp.Choices[0].Message.Role
	if role != "assistant" {
		t.Errorf("expected choices[0].message.role=assistant, got %q", role)
	}

	// --- Assertion 6: content contains marker ---
	content := chatResp.Choices[0].Message.Content
	if !strings.Contains(content, openAIE2EMarker) {
		t.Errorf("expected response content to contain %q, got: %q", openAIE2EMarker, content)
	}
}
