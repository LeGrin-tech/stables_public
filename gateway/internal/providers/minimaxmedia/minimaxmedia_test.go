package minimaxmedia

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newTestClient returns a Client pointed at the given test server URL.
func newTestClient(baseURL, apiKey string) *Client {
	return New(Config{
		BaseURL: baseURL,
		APIKey:  apiKey,
	})
}

// ── New / Config ─────────────────────────────────────────────────────────────

func TestNew_NilOnEmptyAPIKey(t *testing.T) {
	if c := New(Config{}); c != nil {
		t.Fatal("expected nil client when APIKey is empty")
	}
}

func TestNew_DefaultsApplied(t *testing.T) {
	c := New(Config{APIKey: "k"})
	if c == nil {
		t.Fatal("expected non-nil client")
	}
	if c.cfg.BaseURL != DefaultBaseURL {
		t.Errorf("BaseURL = %q, want %q", c.cfg.BaseURL, DefaultBaseURL)
	}
	if c.cfg.Name != "minimax-media" {
		t.Errorf("Name = %q, want minimax-media", c.cfg.Name)
	}
	if c.cfg.Timeout == 0 {
		t.Error("Timeout should not be zero")
	}
}

func TestNew_NameOverride(t *testing.T) {
	c := New(Config{APIKey: "k", Name: "custom"})
	if c.Name() != "custom" {
		t.Errorf("Name() = %q, want custom", c.Name())
	}
}

// ── Synthesize ───────────────────────────────────────────────────────────────

func ttsSuccessResponse(audioHex, traceID string) map[string]any {
	return map[string]any{
		"data": map[string]any{
			"audio":  audioHex,
			"status": 0,
		},
		"extra_info": map[string]any{
			"audio_format":      "mp3",
			"audio_sample_rate": 32000,
			"audio_length":      1200,
			"usage_characters":  11,
		},
		"trace_id":  traceID,
		"base_resp": map[string]any{"status_code": 0, "status_msg": ""},
	}
}

func TestSynthesize_Success(t *testing.T) {
	audioBytes := []byte("fake-audio-data")
	audioHex := hex.EncodeToString(audioBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		if r.URL.Path != TTSPath {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(ttsSuccessResponse(audioHex, "trace-1"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "test-key")
	resp, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "Hello world"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(resp.Audio) != string(audioBytes) {
		t.Errorf("audio mismatch: got %d bytes, want %d", len(resp.Audio), len(audioBytes))
	}
	if resp.Format != "mp3" {
		t.Errorf("Format = %q, want mp3", resp.Format)
	}
	if resp.TraceID != "trace-1" {
		t.Errorf("TraceID = %q, want trace-1", resp.TraceID)
	}
	if resp.InputChars != 11 {
		t.Errorf("InputChars = %d, want 11", resp.InputChars)
	}
}

func TestSynthesize_DefaultsApplied(t *testing.T) {
	var capturedBody map[string]any
	audioHex := hex.EncodeToString([]byte("audio"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&capturedBody)
		json.NewEncoder(w).Encode(ttsSuccessResponse(audioHex, "t"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedBody["model"] != DefaultTTSModel {
		t.Errorf("model = %v, want %s", capturedBody["model"], DefaultTTSModel)
	}
	vs, _ := capturedBody["voice_setting"].(map[string]any)
	if vs["voice_id"] != DefaultVoiceID {
		t.Errorf("voice_id = %v, want %s", vs["voice_id"], DefaultVoiceID)
	}
	as, _ := capturedBody["audio_setting"].(map[string]any)
	if as["format"] != DefaultAudioFormat {
		t.Errorf("format = %v, want %s", as["format"], DefaultAudioFormat)
	}
}

func TestSynthesize_EmptyText(t *testing.T) {
	c := newTestClient("http://unused", "k")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{})
	if err == nil {
		t.Fatal("expected error for empty text")
	}
}

func TestSynthesize_UpstreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"message":"invalid key"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "bad-key")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err == nil {
		t.Fatal("expected error on 401")
	}
}

func TestSynthesize_BaseRespError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":       map[string]any{"audio": "", "status": 0},
			"extra_info": map[string]any{},
			"trace_id":   "t",
			"base_resp":  map[string]any{"status_code": 1002, "status_msg": "quota exceeded"},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err == nil {
		t.Fatal("expected error from base_resp status_code != 0")
	}
}

func TestSynthesize_EmptyAudioPayload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":       map[string]any{"audio": "", "status": 0},
			"extra_info": map[string]any{},
			"trace_id":   "t",
			"base_resp":  map[string]any{"status_code": 0, "status_msg": ""},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err == nil {
		t.Fatal("expected error for empty audio payload")
	}
}

func TestSynthesize_InvalidHexAudio(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":       map[string]any{"audio": "not-valid-hex!!", "status": 0},
			"extra_info": map[string]any{},
			"trace_id":   "t",
			"base_resp":  map[string]any{"status_code": 0, "status_msg": ""},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Synthesize(context.Background(), SynthesizeRequest{Text: "hi"})
	if err == nil {
		t.Fatal("expected error for invalid hex audio")
	}
}

// ── Generate ─────────────────────────────────────────────────────────────────

func imageSuccessResponse(b64Images []string, traceID string) map[string]any {
	return map[string]any{
		"data": map[string]any{
			"image_base64": b64Images,
		},
		"model":     DefaultImageModel,
		"id":        traceID,
		"base_resp": map[string]any{"status_code": 0, "status_msg": ""},
	}
}

func TestGenerate_Success(t *testing.T) {
	imgBytes := []byte("fake-image-data")
	b64 := base64.StdEncoding.EncodeToString(imgBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ImagePath {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(imageSuccessResponse([]string{b64}, "img-trace-1"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	resp, err := c.Generate(context.Background(), GenerateRequest{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Images) != 1 {
		t.Fatalf("expected 1 image, got %d", len(resp.Images))
	}
	if string(resp.Images[0]) != string(imgBytes) {
		t.Errorf("image data mismatch")
	}
	if resp.TraceID != "img-trace-1" {
		t.Errorf("TraceID = %q, want img-trace-1", resp.TraceID)
	}
}

func TestGenerate_DefaultsApplied(t *testing.T) {
	var capturedBody map[string]any
	b64 := base64.StdEncoding.EncodeToString([]byte("img"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&capturedBody)
		json.NewEncoder(w).Encode(imageSuccessResponse([]string{b64}, "t"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "dog"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedBody["model"] != DefaultImageModel {
		t.Errorf("model = %v, want %s", capturedBody["model"], DefaultImageModel)
	}
	if capturedBody["aspect_ratio"] != DefaultImageAspectRatio {
		t.Errorf("aspect_ratio = %v, want %s", capturedBody["aspect_ratio"], DefaultImageAspectRatio)
	}
	if capturedBody["n"] != float64(1) {
		t.Errorf("n = %v, want 1", capturedBody["n"])
	}
}

func TestGenerate_NormalizesAcceptedImageModelIDs(t *testing.T) {
	tests := []struct {
		name  string
		model string
		want  string
	}{
		{name: "prefixed mixed case", model: "minimax/Image-01", want: "image-01"},
		{name: "vendor mixed case", model: "MiniMax/Image-01", want: "image-01"},
		{name: "vendor uppercase", model: "MINIMAX/Image-01", want: "image-01"},
		{name: "bare mixed case", model: "Image-01", want: "image-01"},
		{name: "prefixed lowercase", model: "minimax/image-01", want: "image-01"},
		{name: "live mixed case", model: "MiniMax/Image-01-Live", want: "image-01-live"},
		{name: "live vendor title case", model: "Minimax/Image-01-Live", want: "image-01-live"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var capturedBody map[string]any
			b64 := base64.StdEncoding.EncodeToString([]byte("img"))
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewDecoder(r.Body).Decode(&capturedBody)
				json.NewEncoder(w).Encode(imageSuccessResponse([]string{b64}, "t"))
			}))
			defer srv.Close()

			c := newTestClient(srv.URL, "k")
			_, err := c.Generate(context.Background(), GenerateRequest{Model: tt.model, Prompt: "dog"})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if capturedBody["model"] != tt.want {
				t.Errorf("model = %v, want %s", capturedBody["model"], tt.want)
			}
		})
	}
}

func TestGenerate_NClampedToMax(t *testing.T) {
	var capturedBody map[string]any
	b64 := base64.StdEncoding.EncodeToString([]byte("img"))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&capturedBody)
		json.NewEncoder(w).Encode(imageSuccessResponse([]string{b64}, "t"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "dog", N: 99})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if capturedBody["n"] != float64(9) {
		t.Errorf("n = %v, want 9 (clamped)", capturedBody["n"])
	}
}

func TestGenerate_EmptyPrompt(t *testing.T) {
	c := newTestClient("http://unused", "k")
	_, err := c.Generate(context.Background(), GenerateRequest{})
	if err == nil {
		t.Fatal("expected error for empty prompt")
	}
}

func TestGenerate_UpstreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"error":"rate limited"}`))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "cat"})
	if err == nil {
		t.Fatal("expected error on 429")
	}
}

func TestGenerate_BaseRespError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":      map[string]any{"image_base64": []string{}},
			"model":     DefaultImageModel,
			"id":        "t",
			"base_resp": map[string]any{"status_code": 2013, "status_msg": "content policy"},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "cat"})
	if err == nil {
		t.Fatal("expected error from base_resp status_code != 0")
	}
}

func TestGenerate_EmptyImagePayload(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":      map[string]any{"image_base64": []string{}},
			"model":     DefaultImageModel,
			"id":        "t",
			"base_resp": map[string]any{"status_code": 0, "status_msg": ""},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "cat"})
	if err == nil {
		t.Fatal("expected error for empty image payload")
	}
}

func TestGenerate_InvalidBase64Image(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data":      map[string]any{"image_base64": []string{"not-valid-base64!!!"}},
			"model":     DefaultImageModel,
			"id":        "t",
			"base_resp": map[string]any{"status_code": 0, "status_msg": ""},
		})
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	_, err := c.Generate(context.Background(), GenerateRequest{Prompt: "cat"})
	if err == nil {
		t.Fatal("expected error for invalid base64 image")
	}
}

func TestGenerate_MultipleImages(t *testing.T) {
	imgs := [][]byte{[]byte("img1"), []byte("img2"), []byte("img3")}
	b64s := make([]string, len(imgs))
	for i, img := range imgs {
		b64s[i] = base64.StdEncoding.EncodeToString(img)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(imageSuccessResponse(b64s, "multi"))
	}))
	defer srv.Close()

	c := newTestClient(srv.URL, "k")
	resp, err := c.Generate(context.Background(), GenerateRequest{Prompt: "cats", N: 3})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Images) != 3 {
		t.Fatalf("expected 3 images, got %d", len(resp.Images))
	}
	for i, img := range resp.Images {
		if string(img) != string(imgs[i]) {
			t.Errorf("image[%d] mismatch", i)
		}
	}
}
