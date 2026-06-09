package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

type countingModalityBYOKResolver struct {
	calls int
}

func (r *countingModalityBYOKResolver) ResolveForModality(context.Context, string, string) (*ModalityBYOKCred, error) {
	r.calls++
	return nil, nil
}

func TestResolveModalityProvider_Explicit(t *testing.T) {
	got := resolveModalityProvider("gemini", "some-model", "speech")
	if got != schemas.Gemini {
		t.Errorf("got %q, want gemini", got)
	}
}

func TestResolveModalityProvider_ExplicitOpenAIAlias(t *testing.T) {
	tests := []struct {
		name     string
		explicit string
		want     schemas.ModelProvider
	}{
		{"openai api alias", "openai-api", schemas.OpenAI},
		{"openai canonical", "openai", schemas.OpenAI},
		{"unsupported alias unchanged", "unsupported-provider", schemas.ModelProvider("unsupported-provider")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveModalityProvider(tt.explicit, "text-embedding-3-small", "embedding")
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveModalityProvider_ModelPrefix(t *testing.T) {
	tests := []struct {
		model    string
		modality string
		want     schemas.ModelProvider
	}{
		{"tts-1", "speech", schemas.OpenAI},
		{"tts-1-hd", "speech", schemas.OpenAI},
		{"gpt-4o-mini-tts", "speech", schemas.OpenAI},
		{"whisper-1", "transcription", schemas.OpenAI},
		{"gpt-4o-transcribe", "transcription", schemas.OpenAI},
		{"text-embedding-3-small", "embedding", schemas.OpenAI},
		{"openai/text-embedding-3-large", "embedding", schemas.OpenAI},
		{"gemini-2.5-flash", "image_generation", schemas.Gemini},
	}
	for _, tt := range tests {
		got := resolveModalityProvider("", tt.model, tt.modality)
		if got != tt.want {
			t.Errorf("model=%q modality=%q: got %q, want %q", tt.model, tt.modality, got, tt.want)
		}
	}
}

func TestResolveModalityProvider_ModalityDefault(t *testing.T) {
	tests := []struct {
		modality string
		want     schemas.ModelProvider
	}{
		{"speech", schemas.OpenAI},
		{"transcription", schemas.OpenAI},
		{"embedding", schemas.OpenAI},
		{"image_generation", schemas.OpenAI},
	}
	for _, tt := range tests {
		got := resolveModalityProvider("", "unknown-model", tt.modality)
		if got != tt.want {
			t.Errorf("modality=%q: got %q, want %q", tt.modality, got, tt.want)
		}
	}
}

func TestAliasTranscriptionModel(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"whisper-1", "whisper-1"},
		{"whisper-large-v3", "gpt-4o-transcribe"},
		{"gpt-4o-transcribe", "gpt-4o-transcribe"},
		{"gpt-4o-mini-transcribe", "gpt-4o-mini-transcribe"},
		{"some-other-model", "some-other-model"},
	}
	for _, tt := range tests {
		got := aliasTranscriptionModel(tt.input)
		if got != tt.want {
			t.Errorf("aliasTranscriptionModel(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestModalityHandler_Speech_MissingModel(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"input": "hello"}`
	req := httptest.NewRequest("POST", "/v1/audio/speech", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Speech(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestModalityHandler_Transcription_InvalidJSON(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", strings.NewReader("{bad"))
	w := httptest.NewRecorder()

	h.Transcription(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestModalityHandler_Embedding_MissingModel(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"input": "hello"}`
	req := httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Embedding(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestModalityHandler_ImageGeneration_MissingModel(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"prompt": "a cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestApplyModalityBYOK_AdminClientSkipsResolver(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	resolver := &countingModalityBYOKResolver{}
	h.SetBYOKResolver(resolver)
	req := httptest.NewRequest("POST", "/v1/images/generations", nil)
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: auth.AdminClientID, Name: "Admin"}))

	cred, err := h.applyModalityBYOK(req, "openai")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cred != nil {
		t.Fatal("expected nil credential for admin/system client")
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0", resolver.calls)
	}
}

func TestBuildGeminiImageRequest(t *testing.T) {
	result := buildGeminiImageRequest("a sunset over mountains")
	contents, ok := result["contents"].([]map[string]interface{})
	if !ok || len(contents) != 1 {
		t.Fatal("expected 1 content item")
	}
	parts, ok := contents[0]["parts"].([]map[string]interface{})
	if !ok || len(parts) != 1 {
		t.Fatal("expected 1 part")
	}
	if parts[0]["text"] != "a sunset over mountains" {
		t.Errorf("prompt not set correctly")
	}
	config, ok := result["generationConfig"].(map[string]interface{})
	if !ok {
		t.Fatal("missing generationConfig")
	}
	modalities, ok := config["responseModalities"].([]string)
	if !ok || len(modalities) != 2 || modalities[0] != "TEXT" || modalities[1] != "IMAGE" {
		t.Errorf("responseModalities = %v, want [TEXT, IMAGE]", modalities)
	}
}

func TestExtractGeminiImages(t *testing.T) {
	body := []byte(`{"candidates":[{"content":{"parts":[{"text":"Here is your image"},{"inlineData":{"mimeType":"image/png","data":"iVBORw0KGgo="}}]}}]}`)
	images := extractGeminiImages(body)
	if len(images) != 1 {
		t.Fatalf("expected 1 image, got %d", len(images))
	}
	if images[0]["b64_json"] != "iVBORw0KGgo=" {
		t.Errorf("b64_json = %q", images[0]["b64_json"])
	}
}

func TestExtractGeminiImages_NoImages(t *testing.T) {
	body := []byte(`{"candidates":[{"content":{"parts":[{"text":"No image"}]}}]}`)
	images := extractGeminiImages(body)
	if len(images) != 0 {
		t.Errorf("expected 0 images, got %d", len(images))
	}
}

func TestExtractGeminiImages_InvalidJSON(t *testing.T) {
	images := extractGeminiImages([]byte(`{bad`))
	if images != nil {
		t.Errorf("expected nil for invalid JSON")
	}
}

func TestGeminiImageGeneration_MissingPrompt(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestGeminiImageGeneration_UnsupportedFormat(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"cat","response_format":"url"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestGeminiImageGeneration_MissingAPIKey(t *testing.T) {
	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

func TestGeminiImageGeneration_WithMockServer(t *testing.T) {
	// Mock Gemini API server
	geminiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "test-key-123" {
			t.Errorf("missing or wrong API key header")
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"A beautiful cat"},{"inlineData":{"mimeType":"image/png","data":"dGVzdGltYWdl"}}]}}]}`))
	}))
	defer geminiServer.Close()

	// Temporarily override the gemini base URL
	origBase := geminiAPIBaseURL
	setGeminiAPIBase(geminiServer.URL)
	defer setGeminiAPIBase(origBase)

	h := NewModalityHandler(nil, nil)
	body := `{"model":"gemini-2.5-flash-image-preview","prompt":"a cute cat"}`
	req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(body))
	w := httptest.NewRecorder()

	t.Setenv("GEMINI_API_KEY", "test-key-123")
	h.ImageGeneration(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Provider-Used") != "gemini" {
		t.Errorf("X-Provider-Used = %q, want gemini", w.Header().Get("X-Provider-Used"))
	}

	// Verify response shape matches OpenAI format
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if _, ok := resp["created"]; !ok {
		t.Error("missing 'created' field")
	}
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) != 1 {
		t.Fatalf("expected 1 image in data, got %v", resp["data"])
	}
	img := data[0].(map[string]interface{})
	if img["b64_json"] != "dGVzdGltYWdl" {
		t.Errorf("b64_json = %q, want dGVzdGltYWdl", img["b64_json"])
	}
}
