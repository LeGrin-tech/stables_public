package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/stables-dev/stables/gateway/internal/googlecloud"
)

// SECTION: Google Cloud TTS/STT + Gemini native image generation handlers

var geminiAPIBaseURL = "https://generativelanguage.googleapis.com/v1beta"

// setGeminiAPIBase overrides the Gemini API base URL (for testing).
func setGeminiAPIBase(url string) { geminiAPIBaseURL = url }

// googleSpeech handles google/text-to-speech via Cloud TTS API.
func googleSpeech(w http.ResponseWriter, r *http.Request, body []byte, googleAudio *googlecloud.AudioClient, bh *BifrostHelper) {
	if googleAudio == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Google Cloud TTS not configured")
		return
	}

	var req struct {
		Input          string `json:"input"`
		Voice          string `json:"voice"`
		ResponseFormat string `json:"response_format"`
	}
	json.Unmarshal(body, &req)

	start := time.Now()
	cid := clientIDFromRequest(r)

	resp, err := googleAudio.Synthesize(&googlecloud.TTSRequest{
		Input:          req.Input,
		Voice:          req.Voice,
		ResponseFormat: req.ResponseFormat,
	})
	latencyMs := int(time.Since(start).Milliseconds())

	if err != nil {
		bh.LogModality(r, ModalityContext{
			ClientID:       cid,
			ModelRequested: googlecloud.TTSModel,
			ModelActual:    "",
			Provider:       "google",
			LatencyMs:      latencyMs,
			Operation:      "speech",
			Modality:       "tts",
		}, err.Error())
		writeJSONError(w, http.StatusBadGateway, "google tts: "+err.Error())
		return
	}

	bh.LogModality(r, ModalityContext{
		ClientID:       cid,
		ModelRequested: googlecloud.TTSModel,
		ModelActual:    googlecloud.TTSModel,
		Provider:       "google",
		LatencyMs:      latencyMs,
		Operation:      "speech",
		Modality:       "tts",
	}, "")

	w.Header().Set("Content-Type", resp.ContentType)
	w.Header().Set("X-Provider-Used", "google")
	w.Write(resp.Audio)
}

// googleTranscription handles google/speech-to-text-v2 via Cloud Speech v2 API.
func googleTranscription(w http.ResponseWriter, r *http.Request, body []byte, googleAudio *googlecloud.AudioClient, bh *BifrostHelper) {
	if googleAudio == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Google Cloud STT not configured")
		return
	}

	var req struct {
		Language string `json:"language"`
	}
	json.Unmarshal(body, &req)

	start := time.Now()
	cid := clientIDFromRequest(r)

	resp, err := googleAudio.Transcribe(&googlecloud.STTRequest{
		AudioContent: body,
		Language:     req.Language,
	})
	latencyMs := int(time.Since(start).Milliseconds())

	if err != nil {
		bh.LogModality(r, ModalityContext{
			ClientID:       cid,
			ModelRequested: googlecloud.STTModel,
			ModelActual:    "",
			Provider:       "google",
			LatencyMs:      latencyMs,
			Operation:      "transcription",
			Modality:       "stt",
		}, err.Error())
		writeJSONError(w, http.StatusBadGateway, "google stt: "+err.Error())
		return
	}

	bh.LogModality(r, ModalityContext{
		ClientID:       cid,
		ModelRequested: googlecloud.STTModel,
		ModelActual:    googlecloud.STTModel,
		Provider:       "google",
		LatencyMs:      latencyMs,
		Operation:      "transcription",
		Modality:       "stt",
	}, "")

	_ = bh.WriteJSONResponse(w, "google", resp) // client disconnect — not actionable
}

// geminiImageGeneration calls Google's native generateContent API for image generation.
// Converts OpenAI /v1/images/generations format to Gemini and back.
func geminiImageGeneration(w http.ResponseWriter, r *http.Request, meta *imageGenRequest, bh *BifrostHelper) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		writeJSONError(w, http.StatusInternalServerError, "GEMINI_API_KEY not configured")
		return
	}

	prompt := meta.Prompt
	if prompt == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required for image generation")
		return
	}

	if meta.ResponseFormat != "" && meta.ResponseFormat != "b64_json" {
		writeJSONError(w, http.StatusBadRequest, "only b64_json response_format is supported for Gemini")
		return
	}

	geminiBody := buildGeminiImageRequest(prompt)
	bodyJSON, _ := json.Marshal(geminiBody)

	url := fmt.Sprintf("%s/models/%s:generateContent", geminiAPIBaseURL, meta.Model)
	req2, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(bodyJSON))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "failed to create request")
		return
	}
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("x-goog-api-key", apiKey)

	start := time.Now()
	cid := clientIDFromRequest(r)

	client := &http.Client{Timeout: 120 * time.Second}
	resp, err := client.Do(req2)
	latencyMs := int(time.Since(start).Milliseconds())
	if err != nil {
		bh.LogModality(r, ModalityContext{
			ClientID:       cid,
			ModelRequested: meta.Model,
			ModelActual:    "",
			Provider:       "gemini",
			LatencyMs:      latencyMs,
			Operation:      "image_generation",
			Modality:       "image",
		}, err.Error())
		writeJSONError(w, http.StatusBadGateway, "gemini request failed: "+err.Error())
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		bh.LogModality(r, ModalityContext{
			ClientID:       cid,
			ModelRequested: meta.Model,
			ModelActual:    "",
			Provider:       "gemini",
			LatencyMs:      latencyMs,
			Operation:      "image_generation",
			Modality:       "image",
		}, "read error")
		writeJSONError(w, http.StatusBadGateway, "failed to read gemini response")
		return
	}

	if resp.StatusCode != http.StatusOK {
		errMsg := extractGeminiErrorMessage(respBody)
		bh.LogModality(r, ModalityContext{
			ClientID:       cid,
			ModelRequested: meta.Model,
			ModelActual:    "",
			Provider:       "gemini",
			LatencyMs:      latencyMs,
			Operation:      "image_generation",
			Modality:       "image",
		}, errMsg)
		status := resp.StatusCode
		if status >= 500 {
			status = http.StatusBadGateway
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"error": map[string]interface{}{
				"message":  errMsg,
				"type":     "image_generation_error",
				"provider": "gemini",
			},
		})
		return
	}

	images := extractGeminiImages(respBody)
	bh.LogModality(r, ModalityContext{
		ClientID:       cid,
		ModelRequested: meta.Model,
		ModelActual:    meta.Model,
		Provider:       "gemini",
		LatencyMs:      latencyMs,
		Operation:      "image_generation",
		Modality:       "image",
	}, "")

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Provider-Used", "gemini")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"created": time.Now().Unix(),
		"data":    images,
	})
}

// extractGeminiErrorMessage parses error message from a non-200 Gemini response.
func extractGeminiErrorMessage(body []byte) string {
	var errResp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(body, &errResp)
	if errResp.Error.Message != "" {
		return errResp.Error.Message
	}
	return "unknown Gemini error"
}
