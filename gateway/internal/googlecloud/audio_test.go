package googlecloud

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func stubAuth() *Auth {
	a := NewAuth()
	a.SetTokenFetcher(func() (string, time.Time, error) {
		return "test-token", time.Now().Add(time.Hour), nil
	})
	return a
}

func TestIsGoogleAudioModel(t *testing.T) {
	tests := []struct {
		model string
		want  bool
	}{
		{TTSModel, true},
		{STTModel, true},
		{"tts-1", false},
		{"whisper-1", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := IsGoogleAudioModel(tc.model); got != tc.want {
			t.Errorf("IsGoogleAudioModel(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

func TestSynthesize_Success(t *testing.T) {
	audioData := []byte("fake-audio-data")
	b64Audio := base64.StdEncoding.EncodeToString(audioData)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("expected Bearer test-token, got %s", r.Header.Get("Authorization"))
		}
		json.NewEncoder(w).Encode(map[string]string{"audioContent": b64Audio})
	}))
	defer srv.Close()

	client := NewAudioClient(stubAuth())
	client.TTSBaseURL = srv.URL

	resp, err := client.Synthesize(&TTSRequest{
		Input: "Hello world",
		Voice: "alloy",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(resp.Audio) != string(audioData) {
		t.Errorf("audio mismatch: got %d bytes, want %d", len(resp.Audio), len(audioData))
	}
	if resp.ContentType != "audio/mpeg" {
		t.Errorf("content type = %q, want audio/mpeg", resp.ContentType)
	}
}

func TestSynthesize_EmptyInput(t *testing.T) {
	client := NewAudioClient(stubAuth())
	_, err := client.Synthesize(&TTSRequest{})
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestSynthesize_UpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": map[string]string{"message": "permission denied"},
		})
	}))
	defer srv.Close()

	client := NewAudioClient(stubAuth())
	client.TTSBaseURL = srv.URL

	_, err := client.Synthesize(&TTSRequest{Input: "test"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestTranscribe_Success(t *testing.T) {
	t.Setenv("GOOGLE_CLOUD_PROJECT_ID", "test-project")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("expected Bearer test-token, got %s", r.Header.Get("Authorization"))
		}
		// Verify URL contains project ID
		if r.URL.Path != "/v2/projects/test-project/locations/global/recognizers/_:recognize" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"results": []map[string]interface{}{
				{
					"alternatives": []map[string]string{
						{"transcript": "hello"},
					},
				},
				{
					"alternatives": []map[string]string{
						{"transcript": "world"},
					},
				},
			},
		})
	}))
	defer srv.Close()

	client := NewAudioClient(stubAuth())
	client.STTBaseURL = srv.URL

	resp, err := client.Transcribe(&STTRequest{
		AudioContent: []byte("fake-audio"),
		Language:     "en-US",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Text != "hello world" {
		t.Errorf("text = %q, want %q", resp.Text, "hello world")
	}
}

func TestTranscribe_EmptyAudio(t *testing.T) {
	client := NewAudioClient(stubAuth())
	_, err := client.Transcribe(&STTRequest{})
	if err == nil {
		t.Fatal("expected error for empty audio")
	}
}

func TestTranscribe_NoProjectID(t *testing.T) {
	t.Setenv("GOOGLE_CLOUD_PROJECT_ID", "")
	client := NewAudioClient(stubAuth())
	_, err := client.Transcribe(&STTRequest{AudioContent: []byte("audio")})
	if err == nil {
		t.Fatal("expected error for missing project ID")
	}
}

func TestTranscribe_UpstreamError(t *testing.T) {
	t.Setenv("GOOGLE_CLOUD_PROJECT_ID", "test-project")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": map[string]string{"message": "invalid audio"},
		})
	}))
	defer srv.Close()

	client := NewAudioClient(stubAuth())
	client.STTBaseURL = srv.URL

	_, err := client.Transcribe(&STTRequest{AudioContent: []byte("bad")})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestResolveVoice(t *testing.T) {
	v := resolveVoice("nova")
	if v.Name != "en-US-Chirp3-HD-Achernar" {
		t.Errorf("nova voice = %q", v.Name)
	}
	v2 := resolveVoice("unknown")
	if v2.Name != "en-US-Chirp3-HD-Achernar" {
		t.Errorf("unknown voice should default to alloy, got %q", v2.Name)
	}
}

func TestResolveAudioFormat(t *testing.T) {
	tests := []struct {
		input       string
		wantEnc     string
		wantContent string
	}{
		{"mp3", "MP3", "audio/mpeg"},
		{"wav", "LINEAR16", "audio/wav"},
		{"ogg", "OGG_OPUS", "audio/ogg"},
		{"", "MP3", "audio/mpeg"},
		{"flac", "MP3", "audio/mpeg"},
	}
	for _, tc := range tests {
		f := resolveAudioFormat(tc.input)
		if f.Encoding != tc.wantEnc {
			t.Errorf("format(%q).Encoding = %q, want %q", tc.input, f.Encoding, tc.wantEnc)
		}
		if f.ContentType != tc.wantContent {
			t.Errorf("format(%q).ContentType = %q, want %q", tc.input, f.ContentType, tc.wantContent)
		}
	}
}

func TestIsAvailable(t *testing.T) {
	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", "")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
	if IsAvailable() {
		t.Error("expected not available with no env vars")
	}

	t.Setenv("GOOGLE_SERVICE_ACCOUNT_JSON", `{"project_id":"test"}`)
	if !IsAvailable() {
		t.Error("expected available with GOOGLE_SERVICE_ACCOUNT_JSON")
	}
}

func TestExtractErrorMessage(t *testing.T) {
	// JSON error
	msg := extractErrorMessage([]byte(`{"error":{"message":"quota exceeded"}}`))
	if msg != "quota exceeded" {
		t.Errorf("expected 'quota exceeded', got %q", msg)
	}
	// Plain text
	msg2 := extractErrorMessage([]byte("plain error"))
	if msg2 != "plain error" {
		t.Errorf("expected 'plain error', got %q", msg2)
	}
	// Long text truncation
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'x'
	}
	msg3 := extractErrorMessage(long)
	if len(msg3) != 200 {
		t.Errorf("expected truncated to 200 chars, got %d", len(msg3))
	}
}

func TestAuthCaching(t *testing.T) {
	callCount := 0
	a := NewAuth()
	a.SetTokenFetcher(func() (string, time.Time, error) {
		callCount++
		return "token-" + string(rune('0'+callCount)), time.Now().Add(time.Hour), nil
	})

	t1, _ := a.GetAccessToken()
	t2, _ := a.GetAccessToken()
	if t1 != t2 {
		t.Errorf("expected cached token, got %q then %q", t1, t2)
	}
	if callCount != 1 {
		t.Errorf("expected 1 fetch call, got %d", callCount)
	}
}
