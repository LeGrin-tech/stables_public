package googlecloud

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Model constants matching v1.
const (
	TTSModel = "google/text-to-speech"
	STTModel = "google/speech-to-text-v2"
)

// SECTION: API response types

// googleErrorResponse is the structure for Google Cloud API error responses.
type googleErrorResponse struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ttsAPIResponse wraps the Google TTS synthesize response.
type ttsAPIResponse struct {
	AudioContent string `json:"audioContent"`
}

// sttTranscriptAlternative represents one transcription alternative.
type sttTranscriptAlternative struct {
	Transcript string `json:"transcript"`
}

// sttTranscriptResult represents one result from the STT API.
type sttTranscriptResult struct {
	Alternatives []sttTranscriptAlternative `json:"alternatives"`
}

// sttAPIResponse wraps the Google STT recognize response.
type sttAPIResponse struct {
	Results []sttTranscriptResult `json:"results"`
}

// IsGoogleAudioModel returns true if the model targets Google Cloud audio APIs.
func IsGoogleAudioModel(model string) bool {
	return model == TTSModel || model == STTModel
}

// Voice mapping: OpenAI voice names → Google Cloud TTS voice config (v1 parity).
var voiceMap = map[string]ttsVoice{
	"alloy":   {LanguageCode: "en-US", Name: "en-US-Chirp3-HD-Achernar"},
	"nova":    {LanguageCode: "en-US", Name: "en-US-Chirp3-HD-Achernar"},
	"shimmer": {LanguageCode: "en-US", Name: "en-US-Chirp3-HD-Achernar"},
}

type ttsVoice struct {
	LanguageCode string `json:"languageCode"`
	Name         string `json:"name"`
}

// Audio format mapping: OpenAI format names → Google Cloud encoding (v1 parity).
var audioFormats = map[string]audioFormat{
	"mp3": {Encoding: "MP3", ContentType: "audio/mpeg"},
	"wav": {Encoding: "LINEAR16", ContentType: "audio/wav"},
	"ogg": {Encoding: "OGG_OPUS", ContentType: "audio/ogg"},
}

type audioFormat struct {
	Encoding    string
	ContentType string
}

// TTSRequest represents an OpenAI-compatible speech request.
type TTSRequest struct {
	Model          string `json:"model"`
	Input          string `json:"input"`
	Voice          string `json:"voice"`
	ResponseFormat string `json:"response_format"`
}

// TTSResponse holds the synthesized audio.
type TTSResponse struct {
	Audio       []byte
	ContentType string
}

// STTRequest holds the speech-to-text parameters.
type STTRequest struct {
	AudioContent []byte // raw audio bytes (base64-encoded for API)
	Language     string // BCP-47 language code (optional)
}

// STTResponse holds the transcription result.
type STTResponse struct {
	Text string `json:"text"`
}

// AudioClient handles Google Cloud TTS and STT API calls.
type AudioClient struct {
	auth       *Auth
	httpClient *http.Client
	// Overridable base URLs for testing.
	TTSBaseURL string
	STTBaseURL string
}

// NewAudioClient creates a Google Cloud audio client.
func NewAudioClient(auth *Auth) *AudioClient {
	return &AudioClient{
		auth:       auth,
		httpClient: &http.Client{Timeout: 120 * time.Second},
		TTSBaseURL: "https://texttospeech.googleapis.com",
		STTBaseURL: "https://speech.googleapis.com",
	}
}

// Synthesize calls Google Cloud TTS API. v1 parity: synthesizeGoogleSpeech.
func (c *AudioClient) Synthesize(req *TTSRequest) (*TTSResponse, error) {
	if req.Input == "" {
		return nil, fmt.Errorf("input is required for %s", TTSModel)
	}

	token, err := c.auth.GetAccessToken()
	if err != nil {
		return nil, fmt.Errorf("google cloud auth: %w", err)
	}

	voice := resolveVoice(req.Voice)
	format := resolveAudioFormat(req.ResponseFormat)

	body, _ := json.Marshal(map[string]interface{}{
		"input":       map[string]string{"text": req.Input},
		"voice":       voice,
		"audioConfig": map[string]string{"audioEncoding": format.Encoding},
	})

	url := c.TTSBaseURL + "/v1/text:synthesize"
	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("google tts request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read tts response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google tts error %d: %s", resp.StatusCode, extractErrorMessage(respBody))
	}

	var ttsResp ttsAPIResponse
	if err := json.Unmarshal(respBody, &ttsResp); err != nil {
		return nil, fmt.Errorf("parse tts response: %w", err)
	}

	audio, err := base64.StdEncoding.DecodeString(ttsResp.AudioContent)
	if err != nil {
		return nil, fmt.Errorf("decode audio: %w", err)
	}

	return &TTSResponse{Audio: audio, ContentType: format.ContentType}, nil
}

// Transcribe calls Google Cloud Speech-to-Text v2 API. v1 parity: transcribeWithGoogle.
func (c *AudioClient) Transcribe(req *STTRequest) (*STTResponse, error) {
	if len(req.AudioContent) == 0 {
		return nil, fmt.Errorf("audio content is required for %s", STTModel)
	}

	token, err := c.auth.GetAccessToken()
	if err != nil {
		return nil, fmt.Errorf("google cloud auth: %w", err)
	}

	projectID := ProjectID()
	if projectID == "" {
		return nil, fmt.Errorf("Google Cloud project ID not configured. Set GOOGLE_CLOUD_PROJECT_ID")
	}

	config := map[string]interface{}{
		"autoDecodingConfig": map[string]interface{}{},
	}
	if req.Language != "" {
		config["languageCodes"] = []string{req.Language}
	}

	body, _ := json.Marshal(map[string]interface{}{
		"config":  config,
		"content": base64.StdEncoding.EncodeToString(req.AudioContent),
	})

	url := fmt.Sprintf("%s/v2/projects/%s/locations/global/recognizers/_:recognize", c.STTBaseURL, projectID)
	httpReq, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("google stt request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read stt response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google stt error %d: %s", resp.StatusCode, extractErrorMessage(respBody))
	}

	var sttResp sttAPIResponse
	if err := json.Unmarshal(respBody, &sttResp); err != nil {
		return nil, fmt.Errorf("parse stt response: %w", err)
	}

	var sb strings.Builder
	for _, r := range sttResp.Results {
		for _, a := range r.Alternatives {
			if sb.Len() > 0 {
				sb.WriteString(" ")
			}
			sb.WriteString(a.Transcript)
		}
	}

	return &STTResponse{Text: sb.String()}, nil
}

func resolveVoice(voice string) ttsVoice {
	if v, ok := voiceMap[voice]; ok {
		return v
	}
	return voiceMap["alloy"]
}

func resolveAudioFormat(format string) audioFormat {
	if format == "" {
		format = "mp3"
	}
	if f, ok := audioFormats[format]; ok {
		return f
	}
	return audioFormats["mp3"]
}

func extractErrorMessage(body []byte) string {
	var errResp googleErrorResponse
	if json.Unmarshal(body, &errResp) == nil && errResp.Error.Message != "" {
		return errResp.Error.Message
	}
	if len(body) > 200 {
		return string(body[:200])
	}
	return string(body)
}
