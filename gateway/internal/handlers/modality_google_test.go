package handlers

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/googlecloud"
)

// stubGoogleAuth creates a googlecloud.Auth with a fixed test token.
func stubGoogleAuth() *googlecloud.Auth {
	a := googlecloud.NewAuth()
	a.SetTokenFetcher(func() (string, time.Time, error) {
		return "test-token", time.Now().Add(time.Hour), nil
	})
	return a
}

// SECTION: extractGeminiErrorMessage tests

func TestExtractGeminiErrorMessage_ValidMessage(t *testing.T) {
	body := []byte(`{"error":{"message":"quota exceeded","code":429}}`)
	got := extractGeminiErrorMessage(body)
	if got != "quota exceeded" {
		t.Errorf("got %q, want %q", got, "quota exceeded")
	}
}

func TestExtractGeminiErrorMessage_EmptyMessage(t *testing.T) {
	body := []byte(`{"error":{"message":""}}`)
	got := extractGeminiErrorMessage(body)
	if got != "unknown Gemini error" {
		t.Errorf("got %q, want %q", got, "unknown Gemini error")
	}
}

func TestExtractGeminiErrorMessage_InvalidJSON(t *testing.T) {
	body := []byte(`not valid json at all`)
	got := extractGeminiErrorMessage(body)
	if got != "unknown Gemini error" {
		t.Errorf("got %q, want %q", got, "unknown Gemini error")
	}
}

// SECTION: googleSpeech handler tests

func TestGoogleSpeech_NilAudioClient(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	if h.googleAudio != nil {
		t.Fatal("googleAudio should be nil")
	}

	body := `{"model":"google/text-to-speech","input":"hello","voice":"alloy"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Speech(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}

func TestGoogleSpeech_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("expected Bearer token, got %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"audioContent": base64.StdEncoding.EncodeToString([]byte("abc"))})
	}))
	defer srv.Close()

	client := googlecloud.NewAudioClient(stubGoogleAuth())
	client.TTSBaseURL = srv.URL

	h := NewModalityHandler(nil, nil)
	h.SetGoogleAudio(client)

	body := `{"model":"google/text-to-speech","input":"hello world","voice":"alloy"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Speech(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200, body: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Provider-Used") != "google" {
		t.Errorf("X-Provider-Used = %q, want google", w.Header().Get("X-Provider-Used"))
	}
}

// SECTION: googleTranscription handler tests

func TestGoogleTranscription_NilAudioClient(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	if h.googleAudio != nil {
		t.Fatal("googleAudio should be nil")
	}

	body := `{"model":"google/speech-to-text-v2","language":"en-US"}`
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}

func TestGoogleTranscription_Success(t *testing.T) {
	t.Setenv("GOOGLE_CLOUD_PROJECT_ID", "test-project")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("expected Bearer token, got %s", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"results": []map[string]interface{}{
				{
					"alternatives": []map[string]string{
						{"transcript": "hello world"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client := googlecloud.NewAudioClient(stubGoogleAuth())
	client.STTBaseURL = srv.URL

	h := NewModalityHandler(nil, nil)
	h.SetGoogleAudio(client)

	body := `{"model":"google/speech-to-text-v2","language":"en-US"}`
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200, body: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Provider-Used") != "google" {
		t.Errorf("X-Provider-Used = %q, want google", w.Header().Get("X-Provider-Used"))
	}
}

// SECTION: geminiImageGeneration error path tests

func TestGeminiImageGeneration_Non200WithValidErrorJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
	}))
	defer srv.Close()

	origBase := geminiAPIBaseURL
	setGeminiAPIBase(srv.URL)
	defer setGeminiAPIBase(origBase)

	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"a cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("status = %d, want 429, body: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	errObj, ok := resp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}
	if errObj["message"] != "rate limit exceeded" {
		t.Errorf("error message = %q, want %q", errObj["message"], "rate limit exceeded")
	}
}

func TestGeminiImageGeneration_Non200WithInvalidErrorJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`internal server error`))
	}))
	defer srv.Close()

	origBase := geminiAPIBaseURL
	setGeminiAPIBase(srv.URL)
	defer setGeminiAPIBase(origBase)

	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"a cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502 (500→502 mapping), body: %s", w.Code, w.Body.String())
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	errObj, ok := resp["error"].(map[string]interface{})
	if !ok {
		t.Fatal("expected error object in response")
	}
	if errObj["message"] != "unknown Gemini error" {
		t.Errorf("error message = %q, want %q", errObj["message"], "unknown Gemini error")
	}
}

func TestGeminiImageGeneration_500StatusCodeMapping(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error":{"message":"backend error"}}`))
	}))
	defer srv.Close()

	origBase := geminiAPIBaseURL
	setGeminiAPIBase(srv.URL)
	defer setGeminiAPIBase(origBase)

	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"a cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502", w.Code)
	}
}
