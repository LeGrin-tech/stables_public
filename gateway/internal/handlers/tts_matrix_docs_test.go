package handlers

import (
	"os"
	"testing"

	"gopkg.in/yaml.v3"
)

// ---------------------------------------------------------------------------
// Regression tests — OpenAI TTS catalog
// ---------------------------------------------------------------------------

// TestProviderModelMatrix_TTS_Section_Exists_And_Documents_OpenAI_TTS reads
// docs/schema/provider-model-matrix.yaml and asserts that:
//   - a top-level "tts" key exists
//   - endpoint == "POST /v1/audio/speech"
//   - tts.models contains entries for openai/tts-1, openai/tts-1-hd, and
//     openai/gpt-4o-mini-tts
//   - tts.unsupported_providers includes "codex" and "copilot"
//
// Regression: verifies the tts section exists in provider-model-matrix.yaml.
func TestProviderModelMatrix_TTS_Section_Exists_And_Documents_OpenAI_TTS(t *testing.T) {
	matrixPath := "../../../docs/schema/provider-model-matrix.yaml"

	data, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatalf("cannot read provider-model-matrix.yaml: %v", err)
	}

	var matrix map[string]interface{}
	if err := yaml.Unmarshal(data, &matrix); err != nil {
		t.Fatalf("cannot parse provider-model-matrix.yaml: %v", err)
	}

	// 1. Assert top-level "tts" key exists.
	ttsRaw, ok := matrix["tts"]
	if !ok {
		t.Fatal("provider-model-matrix.yaml missing top-level 'tts' key")
	}

	tts, ok := ttsRaw.(map[string]interface{})
	if !ok {
		t.Fatalf("'tts' key is not a map, got %T", ttsRaw)
	}

	// 2. Assert endpoint is documented.
	endpoint, _ := tts["endpoint"].(string)
	if endpoint != "POST /v1/audio/speech" {
		t.Errorf("tts.endpoint = %q, want %q", endpoint, "POST /v1/audio/speech")
	}

	// 3. Assert tts.models contains the three canonical OpenAI TTS model IDs.
	modelsRaw, hasModels := tts["models"]
	if !hasModels {
		t.Fatal("tts section missing 'models' key")
	}

	// models may be a []interface{} of strings or a map[string]interface{}.
	// Normalise to a string slice for the existence check.
	var modelIDs []string
	switch v := modelsRaw.(type) {
	case []interface{}:
		modelIDs = toStringSlice(modelsRaw)
	case map[string]interface{}:
		for k := range v {
			modelIDs = append(modelIDs, k)
		}
	default:
		t.Fatalf("tts.models has unexpected type %T", modelsRaw)
	}

	requiredModels := []string{
		"openai/tts-1",
		"openai/tts-1-hd",
		"openai/gpt-4o-mini-tts",
	}
	for _, id := range requiredModels {
		if !containsStr(modelIDs, id) {
			t.Errorf("tts.models does not contain %q, got %v", id, modelIDs)
		}
	}

	// 4. Assert codex and copilot are listed as unsupported.
	unsupportedRaw, hasUnsup := tts["unsupported_providers"]
	if !hasUnsup {
		t.Fatal("tts section missing 'unsupported_providers' key")
	}
	unsupported := toStringSlice(unsupportedRaw)
	for _, p := range []string{"codex", "copilot"} {
		if !containsStr(unsupported, p) {
			t.Errorf("tts.unsupported_providers does not contain %q, got %v", p, unsupported)
		}
	}
}
