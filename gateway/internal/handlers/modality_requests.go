package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/routing"
)

const openAIPaygoProvider = schemas.OpenAI

// SECTION: Request/Response DTOs for non-chat modalities

// speechRequest is the minimal shape needed to route a TTS request.
type speechRequest struct {
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"`
}

// transcriptionRequest is the minimal shape for an STT request.
type transcriptionRequest struct {
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"`
}

// embeddingRequest is the minimal shape for an embeddings request.
type embeddingRequest struct {
	Model          string          `json:"model"`
	Provider       string          `json:"provider,omitempty"`
	Input          json.RawMessage `json:"input"`
	EncodingFormat string          `json:"encoding_format,omitempty"`
	Dimensions     *int            `json:"dimensions,omitempty"`
}

// imageGenRequest is the minimal shape for an image generation request.
type imageGenRequest struct {
	Model          string `json:"model"`
	Provider       string `json:"provider,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
	ResponseFormat string `json:"response_format,omitempty"`
}

// SECTION: Stateless modality helpers

// aliasTranscriptionModel upgrades legacy whisper-* models to gpt-4o-transcribe,
// EXCEPT for whisper-1 which is a direct catalog model and stays direct.
// Same price, better quality for non-direct whisper variants.
// Centralized at the hub so consumers don't manage it.
func aliasTranscriptionModel(model string) string {
	if model == "whisper-1" {
		return model // direct model stays direct
	}
	if len(model) >= 7 && model[:7] == "whisper" {
		return "gpt-4o-transcribe"
	}
	return model
}

// resolveModalityProvider determines the Bifrost provider for a non-chat modality.
// Priority: explicit provider field > model prefix > modality default.
func resolveModalityProvider(explicit, model, modality string) schemas.ModelProvider {
	if explicit != "" {
		return schemas.ModelProvider(routing.CanonicalProviderName(explicit))
	}

	// Model prefix detection
	if hasPrefix(model, "text-embedding-") || hasPrefix(model, "openai/text-embedding-") {
		return openAIPaygoProvider
	}
	if hasPrefix(model, "tts-") || hasPrefix(model, "whisper-") ||
		hasPrefix(model, "gpt-4o-mini-tts") || hasPrefix(model, "gpt-4o-transcribe") {
		return schemas.OpenAI
	}
	if hasPrefix(model, "gemini-") {
		return schemas.Gemini
	}

	// Modality defaults
	switch modality {
	case "embedding":
		return openAIPaygoProvider
	case "speech", "transcription":
		return schemas.OpenAI
	case "image_generation":
		return schemas.OpenAI
	default:
		return schemas.OpenAI
	}
}

// hasPrefix is a convenience wrapper for cleaner intent in resolveModalityProvider.
func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// upstreamEmbeddingModel strips the public catalog provider prefix before the
// request enters Bifrost/OpenAI. The catalog keeps openai/* IDs public, while
// upstream OpenAI expects the bare model name.
func upstreamEmbeddingModel(model string) string {
	const prefix = "openai/"
	if hasPrefix(model, prefix) {
		return model[len(prefix):]
	}
	return model
}

// buildGeminiImageRequest constructs the native Gemini generateContent body for image gen.
func buildGeminiImageRequest(prompt string) map[string]interface{} {
	return map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"role": "user",
				"parts": []map[string]interface{}{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"responseModalities": []string{"TEXT", "IMAGE"},
		},
	}
}

// extractGeminiImages parses Gemini generateContent response for inline image data.
func extractGeminiImages(body []byte) []map[string]string {
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData,omitempty"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil
	}

	var images []map[string]string
	for _, c := range resp.Candidates {
		for _, p := range c.Content.Parts {
			if p.InlineData != nil && p.InlineData.Data != "" {
				images = append(images, map[string]string{
					"b64_json": p.InlineData.Data,
				})
			}
		}
	}
	return images
}

// rejectUnsupportedModality writes a 400 invalid_request_error and returns true
// if the provider does not support the given modality. Callers must return
// immediately when this returns true.
// Canonical modality strings: "tts", "stt", "embeddings", "image_generation".
func rejectUnsupportedModality(w http.ResponseWriter, provider, modality string) bool {
	if routing.SupportsModality(provider, modality) {
		return false
	}
	msg := fmt.Sprintf("provider %q does not support modality %q", provider, modality)
	writeJSONError(w, http.StatusBadRequest, msg)
	return true
}
