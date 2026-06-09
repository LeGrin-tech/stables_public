package handlers

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/providers/minimaxmedia"
)

// SECTION: MiniMax media handlers (TTS + image generation).
// Pattern mirrors modality_google.go — direct HTTP against a dedicated
// provider client, no Bifrost roundtrip, so we can unmarshal MiniMax's
// envelope (hex-encoded audio, base_resp status) without contorting the
// Bifrost schema.

// speechMatchesMinimax returns true when `model` should be routed through
// MiniMax TTS. Accepts bare speech-2.8-hd style names and minimax/ prefix.
func speechMatchesMinimax(model string) bool {
	lower := strings.ToLower(model)
	if strings.HasPrefix(lower, "minimax/speech-") {
		return true
	}
	return strings.HasPrefix(lower, "speech-2.8") ||
		strings.HasPrefix(lower, "speech-2.6") ||
		strings.HasPrefix(lower, "speech-02") ||
		strings.HasPrefix(lower, "speech-01")
}

// imageMatchesMinimax returns true for MiniMax's image-generation model IDs.
func imageMatchesMinimax(model string) bool {
	lower := strings.ToLower(model)
	return strings.HasPrefix(lower, "minimax/image-") ||
		lower == "image-01" ||
		strings.HasPrefix(lower, "image-01-")
}

// stripMinimaxPrefix normalises "minimax/speech-2.8-hd" → "speech-2.8-hd".
func stripMinimaxPrefix(model string) string {
	return strings.TrimPrefix(strings.TrimPrefix(model, "minimax/"), "MiniMax/")
}

// minimaxSpeechRequest reflects the OpenAI /v1/audio/speech payload plus the
// MiniMax-specific optional fields we care about. Unknown fields pass
// through JSON decode silently.
type minimaxSpeechRequest struct {
	Model          string  `json:"model"`
	Input          string  `json:"input"`
	Voice          string  `json:"voice"`           // OpenAI-style; mapped to MiniMax voice_id
	VoiceID        string  `json:"voice_id"`        // MiniMax-native override
	Speed          float64 `json:"speed"`           // OpenAI-style; 0.25..4.0 there, clamped to MiniMax 0.5..2.0
	ResponseFormat string  `json:"response_format"` // mp3 | pcm | flac | wav
	SampleRate     int     `json:"sample_rate"`
	Emotion        string  `json:"emotion"`
}

// minimaxSpeech handles /v1/audio/speech for MiniMax models.
func minimaxSpeech(
	w http.ResponseWriter, r *http.Request, body []byte,
	client *minimaxmedia.Client, bh *BifrostHelper,
) {
	if client == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "MiniMax media not configured (MINIMAX_API_KEY missing)")
		return
	}

	var req minimaxSpeechRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if req.Input == "" {
		writeJSONError(w, http.StatusBadRequest, "input is required")
		return
	}

	voice := req.VoiceID
	if voice == "" {
		voice = req.Voice
	}
	speed := clampSpeed(req.Speed)

	start := time.Now()
	cid := clientIDFromRequest(r)
	model := stripMinimaxPrefix(req.Model)
	const providerName schemas.ModelProvider = "minimax"

	resp, err := client.Synthesize(r.Context(), minimaxmedia.SynthesizeRequest{
		Model:      model,
		Text:       req.Input,
		VoiceID:    voice,
		Speed:      speed,
		Format:     req.ResponseFormat,
		SampleRate: req.SampleRate,
		Emotion:    req.Emotion,
	})
	latencyMs := int(time.Since(start).Milliseconds())

	if err != nil {
		bh.LogModality(r, buildModalityContext(cid, req.Model, model, providerName, latencyMs, "speech", "tts"), err.Error())
		writeJSONError(w, http.StatusBadGateway, "minimax tts: "+err.Error())
		return
	}

	bh.LogModality(r, buildModalityContext(cid, req.Model, resp.Model, providerName, latencyMs, "speech", "tts"), "")
	w.Header().Set("Content-Type", audioMIME(resp.Format))
	w.Header().Set("X-Provider-Used", string(providerName))
	if resp.TraceID != "" {
		w.Header().Set("X-MiniMax-Trace-Id", resp.TraceID)
	}
	_, _ = w.Write(resp.Audio)
}

// minimaxImageGeneration handles /v1/images/generations for MiniMax image-01.
// Returns the OpenAI-compatible envelope so dashboards and clients don't
// need to special-case the response shape.
func minimaxImageGeneration(
	w http.ResponseWriter, r *http.Request, body []byte,
	client *minimaxmedia.Client, bh *BifrostHelper,
) {
	if client == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "MiniMax media not configured (MINIMAX_API_KEY missing)")
		return
	}

	// Full body decode — we need fields that imageGenRequest omits (n, size,
	// aspect_ratio). The shared handler already consumed r.Body into `body`.
	var req struct {
		Model       string `json:"model"`
		Prompt      string `json:"prompt"`
		N           int    `json:"n"`
		AspectRatio string `json:"aspect_ratio"`
		Size        string `json:"size"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, errInvalidJSON)
		return
	}
	if req.Prompt == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required")
		return
	}
	if req.AspectRatio == "" {
		req.AspectRatio = aspectRatioFromSize(req.Size)
	}

	start := time.Now()
	cid := clientIDFromRequest(r)
	model := stripMinimaxPrefix(req.Model)
	const providerName schemas.ModelProvider = "minimax"

	resp, err := client.Generate(r.Context(), minimaxmedia.GenerateRequest{
		Model:       model,
		Prompt:      req.Prompt,
		N:           req.N,
		AspectRatio: req.AspectRatio,
	})
	latencyMs := int(time.Since(start).Milliseconds())

	if err != nil {
		bh.LogModality(r, buildModalityContext(cid, req.Model, model, providerName, latencyMs, "image_generation", "image"), err.Error())
		writeJSONError(w, http.StatusBadGateway, "minimax image: "+err.Error())
		return
	}

	out := map[string]any{
		"created": time.Now().Unix(),
		"data":    make([]map[string]any, 0, len(resp.Images)),
	}
	data := out["data"].([]map[string]any)
	for _, img := range resp.Images {
		data = append(data, map[string]any{"b64_json": base64.StdEncoding.EncodeToString(img)})
	}
	out["data"] = data

	bh.LogModality(r, buildModalityContext(cid, req.Model, resp.Model, providerName, latencyMs, "image_generation", "image"), "")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", string(providerName))
	if resp.TraceID != "" {
		w.Header().Set("X-MiniMax-Trace-Id", resp.TraceID)
	}
	_ = json.NewEncoder(w).Encode(out)
}

// clampSpeed rounds OpenAI's 0.25..4.0 range into MiniMax's 0.5..2.0.
func clampSpeed(v float64) float64 {
	if v == 0 {
		return 1.0
	}
	if v < 0.5 {
		return 0.5
	}
	if v > 2.0 {
		return 2.0
	}
	return v
}

func audioMIME(format string) string {
	switch strings.ToLower(format) {
	case "mp3":
		return "audio/mpeg"
	case "wav":
		return "audio/wav"
	case "flac":
		return "audio/flac"
	case "pcm":
		return "audio/pcm"
	default:
		return "application/octet-stream"
	}
}

// aspectRatioFromSize converts OpenAI "1024x1024" → MiniMax "1:1" and handles
// a few common sizes. Empty / unknown falls through to default later.
func aspectRatioFromSize(size string) string {
	switch size {
	case "1024x1024", "512x512", "256x256", "":
		return "1:1"
	case "1792x1024", "1344x768":
		return "16:9"
	case "1024x1792", "768x1344":
		return "9:16"
	case "1152x896":
		return "4:3"
	case "896x1152":
		return "3:4"
	}
	// fall through to default at client layer
	return ""
}
