package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestModalityHandler_Transcription_JSON_UnsupportedProviderPreflight tests that
// POST /v1/audio/transcriptions with provider=copilot returns 400 before
// hitting Bifrost, with an error message containing both "copilot" and "stt".
//
// RED phase: implementation does not exist yet — this test must FAIL.
// GREEN phase: add rejectUnsupportedModality helper in modality_requests.go,
// call it from transcriptionJSON after model validation and before resolveModalityProvider.
func TestModalityHandler_Transcription_JSON_UnsupportedProviderPreflight(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	// JSON body with explicit provider=copilot (copilot has no STT support)
	body := `{"model": "gpt-4o-transcribe", "provider": "copilot"}`
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	// Must reject before Bifrost with 400 invalid_request_error
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	// Error message must identify the provider and modality
	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error message should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "stt") {
		t.Errorf("error message should contain 'stt' (modality), got: %s", respBody)
	}
}

// ---------------------------------------------------------------------------
// TTS preflight tests — RED phase: implementation does not exist yet.
// These tests MUST FAIL until:
//   1. rejectUnsupportedModality uses the `modality` arg (not hardcoded "stt")
//   2. ModalityHandler.Speech calls rejectUnsupportedModality for unsupported providers
//
// nil gateway is intentional: preflight must reject before any Bifrost call.
// If the handler reaches Bifrost with a nil gateway it will panic — which is
// a secondary signal that preflight is missing, but the primary assertion is
// the 400 status + body content.
// ---------------------------------------------------------------------------

// TestModalityHandler_Speech_UnsupportedProviderPreflight_Copilot asserts that
// POST /v1/audio/speech with provider=copilot is rejected 400 before Bifrost.
// Error body must contain "copilot" and "tts" (NOT "stt").
func TestModalityHandler_Speech_UnsupportedProviderPreflight_Copilot(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "tts-1", "provider": "copilot", "input": "hello", "voice": "alloy"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error message should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "tts") {
		t.Errorf("error message should contain 'tts' (modality), got: %s", respBody)
	}
	if strings.Contains(respBody, "stt") {
		t.Errorf("error message must NOT contain 'stt' for TTS preflight, got: %s", respBody)
	}
}

// TestModalityHandler_Speech_UnsupportedProviderPreflight_Codex asserts that
// POST /v1/audio/speech with provider=codex is rejected 400 before Bifrost.
func TestModalityHandler_Speech_UnsupportedProviderPreflight_Codex(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "tts-1", "provider": "codex", "input": "hello", "voice": "alloy"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "codex") {
		t.Errorf("error message should contain 'codex', got: %s", respBody)
	}
	if !strings.Contains(respBody, "tts") {
		t.Errorf("error message should contain 'tts' (modality), got: %s", respBody)
	}
	if strings.Contains(respBody, "stt") {
		t.Errorf("error message must NOT contain 'stt' for TTS preflight, got: %s", respBody)
	}
}

// TestModalityHandler_Speech_SupportedProvider_OpenAI asserts that
// POST /v1/audio/speech with provider=openai is NOT rejected at preflight.
// With a nil gateway the call will fail downstream, but the preflight must pass (no 400).
func TestModalityHandler_Speech_SupportedProvider_OpenAI(t *testing.T) {
	// nil gateway — downstream will error, but we only care that preflight doesn't reject
	h := NewModalityHandler(nil, nil)

	body := `{"model": "tts-1", "provider": "openai", "input": "hello", "voice": "alloy"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Speech(w, req)

	// Must NOT be a 400 caused by preflight rejection
	if w.Code == http.StatusBadRequest {
		respBody := w.Body.String()
		if strings.Contains(respBody, "tts") && strings.Contains(respBody, "openai") {
			t.Errorf("openai is a supported TTS provider and must not be rejected at preflight, got: %s", respBody)
		}
	}
}

// ---------------------------------------------------------------------------
// Unit tests for rejectUnsupportedModality — RED phase.
// These test the helper directly to catch the hardcoded "(stt)" bug.
// ---------------------------------------------------------------------------

// TestRejectUnsupportedModality_TTS_Copilot_Rejects verifies that calling
// rejectUnsupportedModality(w, "copilot", "tts") returns true, writes 400,
// and the body contains "copilot" and "tts" — NOT "stt".
// This test catches the hardcoded "(stt)" suffix bug in modality_requests.go.
func TestRejectUnsupportedModality_TTS_Copilot_Rejects(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "copilot", "tts")

	if !rejected {
		t.Error("rejectUnsupportedModality returned false, want true for unsupported copilot+tts")
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error body should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "tts") {
		t.Errorf("error body should contain 'tts', got: %s", respBody)
	}
	if strings.Contains(respBody, "stt") {
		t.Errorf("error body must NOT contain hardcoded 'stt' when modality is 'tts', got: %s", respBody)
	}
}

// TestRejectUnsupportedModality_TTS_OpenAI_Allows verifies that calling
// rejectUnsupportedModality(w, "openai", "tts") returns false and writes nothing.
func TestRejectUnsupportedModality_TTS_OpenAI_Allows(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "openai", "tts")

	if rejected {
		t.Error("rejectUnsupportedModality returned true, want false for supported openai+tts")
	}
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (no error written for supported provider)", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("body should be empty for allowed provider, got: %s", w.Body.String())
	}
}

// TestModalityHandler_Transcription_Multipart_UnsupportedProviderPreflight tests that
// multipart transcription with provider=copilot also returns 400 before Bifrost.
func TestModalityHandler_Transcription_Multipart_UnsupportedProviderPreflight(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	// Multipart form with provider=copilot
	body, ct := buildMultipart(t,
		map[string]string{"model": "whisper-1", "provider": "copilot"},
		"file", "audio.wav", []byte("RIFF....fakeaudio"),
	)
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error message should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "stt") {
		t.Errorf("error message should contain 'stt' (modality), got: %s", respBody)
	}
}

// ---------------------------------------------------------------------------
// Embeddings preflight tests — RED phase: guard not yet implemented.
// These tests MUST FAIL until Embedding() calls rejectUnsupportedModality.
//
// nil gateway is intentional: preflight must reject BEFORE any Bifrost call.
// If the handler reaches Bifrost with a nil gateway it will panic — which is
// a secondary signal that preflight is missing, but the primary assertion is
// the 400 status + body content.
// ---------------------------------------------------------------------------

// TestModalityHandler_Embedding_UnsupportedProviderPreflight_Copilot asserts that
// POST /v1/embeddings with provider=copilot is rejected 400 before Bifrost.
// Error body must contain "copilot" and "embeddings".
func TestModalityHandler_Embedding_UnsupportedProviderPreflight_Copilot(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "text-embedding-3-small", "provider": "copilot", "input": "hello"}`
	req := httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error message should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "embeddings") {
		t.Errorf("error message should contain 'embeddings' (modality), got: %s", respBody)
	}
}

// TestModalityHandler_Embedding_UnsupportedProviderPreflight_Codex asserts that
// POST /v1/embeddings with provider=codex is rejected 400 before Bifrost.
// Error body must contain "codex" and "embeddings".
func TestModalityHandler_Embedding_UnsupportedProviderPreflight_Codex(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "text-embedding-3-small", "provider": "codex", "input": "hello"}`
	req := httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "codex") {
		t.Errorf("error message should contain 'codex', got: %s", respBody)
	}
	if !strings.Contains(respBody, "embeddings") {
		t.Errorf("error message should contain 'embeddings' (modality), got: %s", respBody)
	}
}

// TestModalityHandler_Embedding_SupportedProvider_OpenAI asserts that
// POST /v1/embeddings with provider=openai is NOT rejected at preflight.
// With a nil gateway the call will fail downstream, but the preflight must pass (no 400).
func TestModalityHandler_Embedding_SupportedProvider_OpenAI(t *testing.T) {
	// nil gateway — downstream will error, but we only care that preflight doesn't reject
	h := NewModalityHandler(nil, nil)

	body := `{"model": "text-embedding-3-small", "provider": "openai", "input": "hello"}`
	req := httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	// Must NOT be a 400 caused by preflight rejection
	if w.Code == http.StatusBadRequest {
		respBody := w.Body.String()
		if strings.Contains(respBody, "embeddings") && strings.Contains(respBody, "openai") {
			t.Errorf("openai is a supported embeddings provider and must not be rejected at preflight, got: %s", respBody)
		}
	}
}

// ---------------------------------------------------------------------------
// Unit tests for rejectUnsupportedModality with "embeddings" modality — RED phase.
// ---------------------------------------------------------------------------

// TestRejectUnsupportedModality_Embeddings_Copilot_Rejects verifies that calling
// rejectUnsupportedModality(w, "copilot", "embeddings") returns true, writes 400,
// and the body contains "copilot" and "embeddings".
func TestRejectUnsupportedModality_Embeddings_Copilot_Rejects(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "copilot", "embeddings")

	if !rejected {
		t.Error("rejectUnsupportedModality returned false, want true for unsupported copilot+embeddings")
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error body should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "embeddings") {
		t.Errorf("error body should contain 'embeddings', got: %s", respBody)
	}
}

// TestRejectUnsupportedModality_Embeddings_OpenAI_Allows verifies that calling
// rejectUnsupportedModality(w, "openai", "embeddings") returns false and writes nothing.
func TestRejectUnsupportedModality_Embeddings_OpenAI_Allows(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "openai", "embeddings")

	if rejected {
		t.Error("rejectUnsupportedModality returned true, want false for supported openai+embeddings")
	}
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (no error written for supported provider)", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("body should be empty for allowed provider, got: %s", w.Body.String())
	}
}

// ---------------------------------------------------------------------------
// ImageGeneration preflight tests — RED phase.
// Tests 1-2 MUST FAIL until ImageGeneration handler calls rejectUnsupportedModality.
// Test 3 may already pass (openai is supported; preflight absent means no rejection).
//
// nil gateway is intentional: preflight must reject before any Bifrost call.
// If the handler reaches Bifrost with a nil gateway it will panic — which is
// a secondary signal that preflight is missing, but the primary assertion is
// the 400 status + body content.
// ---------------------------------------------------------------------------

// TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Copilot asserts that
// POST /v1/images/generations with provider=copilot is rejected 400 before Bifrost.
// Error body must contain "copilot" and "image_generation".
//
// RED phase: ImageGeneration handler does not call rejectUnsupportedModality yet — MUST FAIL.
func TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Copilot(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "dall-e-3", "provider": "copilot", "prompt": "a red apple"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error message should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "image_generation") {
		t.Errorf("error message should contain 'image_generation' (modality), got: %s", respBody)
	}
}

// TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Codex asserts that
// POST /v1/images/generations with provider=codex is rejected 400 before Bifrost.
// Error body must contain "codex" and "image_generation".
//
// RED phase: ImageGeneration handler does not call rejectUnsupportedModality yet — MUST FAIL.
func TestModalityHandler_ImageGeneration_UnsupportedProviderPreflight_Codex(t *testing.T) {
	h := NewModalityHandler(nil, nil)

	body := `{"model": "dall-e-3", "provider": "codex", "prompt": "a blue sky"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (unsupported provider rejected before Bifrost)", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "codex") {
		t.Errorf("error message should contain 'codex', got: %s", respBody)
	}
	if !strings.Contains(respBody, "image_generation") {
		t.Errorf("error message should contain 'image_generation' (modality), got: %s", respBody)
	}
}

// TestModalityHandler_ImageGeneration_SupportedProvider_OpenAI asserts that
// POST /v1/images/generations with provider=openai is NOT rejected at preflight.
// With a nil gateway the call will panic downstream (nil bh), but the preflight
// must pass — i.e. no 400 with "image_generation"+"openai" preflight body.
// We recover from the downstream panic so the test can assert on the recorder.
func TestModalityHandler_ImageGeneration_SupportedProvider_OpenAI(t *testing.T) {
	// nil gateway — downstream will panic, but we only care that preflight doesn't reject
	h := NewModalityHandler(nil, nil)

	body := `{"model": "dall-e-3", "provider": "openai", "prompt": "a green forest"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	func() {
		defer func() { recover() }() //nolint:errcheck // intentional: nil gateway panics downstream
		h.ImageGeneration(w, req)
	}()

	// Must NOT be a 400 caused by preflight rejection
	if w.Code == http.StatusBadRequest {
		respBody := w.Body.String()
		if strings.Contains(respBody, "image_generation") && strings.Contains(respBody, "openai") {
			t.Errorf("openai is a supported image_generation provider and must not be rejected at preflight, got: %s", respBody)
		}
	}
}

// ---------------------------------------------------------------------------
// Unit tests for rejectUnsupportedModality with "image_generation" modality.
// ---------------------------------------------------------------------------

// TestRejectUnsupportedModality_ImageGen_Copilot_Rejects verifies that calling
// rejectUnsupportedModality(w, "copilot", "image_generation") returns true, writes 400,
// and the body contains "copilot" and "image_generation".
func TestRejectUnsupportedModality_ImageGen_Copilot_Rejects(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "copilot", "image_generation")

	if !rejected {
		t.Error("rejectUnsupportedModality returned false, want true for unsupported copilot+image_generation")
	}
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}

	respBody := w.Body.String()
	if !strings.Contains(respBody, "copilot") {
		t.Errorf("error body should contain 'copilot', got: %s", respBody)
	}
	if !strings.Contains(respBody, "image_generation") {
		t.Errorf("error body should contain 'image_generation', got: %s", respBody)
	}
}

// TestRejectUnsupportedModality_ImageGen_OpenAI_Allows verifies that calling
// rejectUnsupportedModality(w, "openai", "image_generation") returns false and writes nothing.
func TestRejectUnsupportedModality_ImageGen_OpenAI_Allows(t *testing.T) {
	w := httptest.NewRecorder()

	rejected := rejectUnsupportedModality(w, "openai", "image_generation")

	if rejected {
		t.Error("rejectUnsupportedModality returned true, want false for supported openai+image_generation")
	}
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (no error written for supported provider)", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("body should be empty for allowed provider, got: %s", w.Body.String())
	}
}
