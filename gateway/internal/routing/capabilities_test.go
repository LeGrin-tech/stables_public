package routing

import "testing"

// ---------------------------------------------------------------------------
// Modality contract tests — these FAIL until ProviderCapability gains
// Embeddings/TTS/STT/ImageGeneration fields and SupportsModality is added.
// ---------------------------------------------------------------------------

func TestProviderCapability_ModalityFieldsExist(t *testing.T) {
	// Constructing a struct literal with all four modality fields must compile.
	// If the fields don't exist, this file won't compile → test fails.
	allTrue := ProviderCapability{
		ToolCalls:       true,
		Streaming:       true,
		Vision:          true,
		Thinking:        true,
		Embeddings:      true,
		TTS:             true,
		STT:             true,
		ImageGeneration: true,
	}
	allFalse := ProviderCapability{
		Embeddings:      false,
		TTS:             false,
		STT:             false,
		ImageGeneration: false,
	}
	if !allTrue.Embeddings || !allTrue.TTS || !allTrue.STT || !allTrue.ImageGeneration {
		t.Error("expected all modality fields to be true in allTrue")
	}
	if allFalse.Embeddings || allFalse.TTS || allFalse.STT || allFalse.ImageGeneration {
		t.Error("expected all modality fields to be false in allFalse")
	}
}

func TestProviderCapabilities_ModalityMatrix_AllProviders(t *testing.T) {
	tests := []struct {
		provider        string
		embeddings      bool
		tts             bool
		stt             bool
		imageGeneration bool
	}{
		{"openai", true, true, true, true},
		{"gemini", true, false, false, true},
		{"minimax", false, true, false, true},
		{"anthropic", false, false, false, false},
		{"claude-max", false, false, false, false},
		{"meridian", false, false, false, false},
		{"codex", false, false, false, false},
		{"copilot", false, false, false, false},
		{"opencode", false, false, false, false},
		{"openrouter", false, false, false, false},
		{"bedrock", false, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			cap, ok := ProviderCapabilities[tt.provider]
			if !ok {
				t.Fatalf("provider %q missing from ProviderCapabilities", tt.provider)
			}
			if cap.Embeddings != tt.embeddings {
				t.Errorf("Embeddings: got %v, want %v", cap.Embeddings, tt.embeddings)
			}
			if cap.TTS != tt.tts {
				t.Errorf("TTS: got %v, want %v", cap.TTS, tt.tts)
			}
			if cap.STT != tt.stt {
				t.Errorf("STT: got %v, want %v", cap.STT, tt.stt)
			}
			if cap.ImageGeneration != tt.imageGeneration {
				t.Errorf("ImageGeneration: got %v, want %v", cap.ImageGeneration, tt.imageGeneration)
			}
		})
	}
}

func TestProviderCapabilities_ExistingFieldsUnchanged(t *testing.T) {
	tests := []struct {
		provider  string
		toolCalls bool
		streaming bool
		vision    bool
		thinking  bool
	}{
		{"openai", true, true, true, true},
		{"bedrock", false, true, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			cap, ok := ProviderCapabilities[tt.provider]
			if !ok {
				t.Fatalf("provider %q missing from ProviderCapabilities", tt.provider)
			}
			if cap.ToolCalls != tt.toolCalls {
				t.Errorf("ToolCalls: got %v, want %v", cap.ToolCalls, tt.toolCalls)
			}
			if cap.Streaming != tt.streaming {
				t.Errorf("Streaming: got %v, want %v", cap.Streaming, tt.streaming)
			}
			if cap.Vision != tt.vision {
				t.Errorf("Vision: got %v, want %v", cap.Vision, tt.vision)
			}
			if cap.Thinking != tt.thinking {
				t.Errorf("Thinking: got %v, want %v", cap.Thinking, tt.thinking)
			}
		})
	}
}

func TestProviderCapabilities_AllProvidersCovered_WithModality(t *testing.T) {
	required := []string{
		"claude-max", "anthropic", "meridian",
		"codex", "copilot", "opencode",
		"openai", "gemini", "openrouter",
		"minimax", "bedrock",
	}
	if len(required) != 11 {
		t.Fatalf("test setup error: expected 11 required providers, got %d", len(required))
	}
	for _, p := range required {
		if _, ok := ProviderCapabilities[p]; !ok {
			t.Errorf("provider %q missing from ProviderCapabilities", p)
		}
	}
}

func TestSupportsModality_ContractBehavior(t *testing.T) {
	tests := []struct {
		provider string
		modality string
		want     bool
	}{
		{"openai", "embeddings", true},
		{"openai-api", "embeddings", true},
		{"openai-api", "tts", true},
		{"openai", "tts", true},
		{"openai", "stt", true},
		{"openai", "image_generation", true},
		{"gemini", "embeddings", true},
		{"gemini", "image_generation", true},
		{"gemini", "tts", false},
		{"minimax", "tts", true},
		{"minimax", "image_generation", true},
		{"anthropic", "embeddings", false},
		{"codex", "embeddings", false},
		{"copilot", "tts", false},
	}
	for _, tt := range tests {
		t.Run(tt.provider+"/"+tt.modality, func(t *testing.T) {
			got := SupportsModality(tt.provider, tt.modality)
			if got != tt.want {
				t.Errorf("SupportsModality(%q, %q) = %v, want %v", tt.provider, tt.modality, got, tt.want)
			}
		})
	}
}

func TestProviderAlias_OpenAIAPIUsesOpenAICapabilities(t *testing.T) {
	if got := CanonicalProviderName("openai-api"); got != "openai" {
		t.Fatalf("CanonicalProviderName(openai-api) = %q, want openai", got)
	}
	if !SupportsToolCalls("openai-api") {
		t.Fatal("openai-api alias should support OpenAI tool calls")
	}
	if !SupportsModality("openai-api", "embeddings") {
		t.Fatal("openai-api alias should support OpenAI embeddings")
	}
}

func TestSupportsModality_UnknownProvider_StrictFalse(t *testing.T) {
	tests := []struct {
		provider string
		modality string
	}{
		{"unknown-provider", "embeddings"},
		{"new-provider", "tts"},
		{"", "stt"},
	}
	for _, tt := range tests {
		t.Run(tt.provider+"/"+tt.modality, func(t *testing.T) {
			if SupportsModality(tt.provider, tt.modality) {
				t.Errorf("SupportsModality(%q, %q) = true, want false (unknown provider → strict false)", tt.provider, tt.modality)
			}
		})
	}
}

func TestSupportsModality_UnknownModality_StrictFalse(t *testing.T) {
	tests := []struct {
		provider string
		modality string
	}{
		{"openai", "unknown-modality"},
		{"openai", ""},
		{"gemini", "speech"},
	}
	for _, tt := range tests {
		t.Run(tt.provider+"/"+tt.modality, func(t *testing.T) {
			if SupportsModality(tt.provider, tt.modality) {
				t.Errorf("SupportsModality(%q, %q) = true, want false (unknown modality → strict false)", tt.provider, tt.modality)
			}
		})
	}
}

func TestSupportsModality_ModalityStrings_CaseSensitive(t *testing.T) {
	tests := []struct {
		provider string
		modality string
		want     bool
	}{
		{"openai", "Embeddings", false},       // capitalized → wrong
		{"openai", "EMBEDDINGS", false},       // all caps → wrong
		{"openai", "tts", true},               // correct lowercase
		{"openai", "TTS", false},              // all caps → wrong
		{"openai", "image-generation", false}, // hyphen instead of underscore → wrong
	}
	for _, tt := range tests {
		t.Run(tt.provider+"/"+tt.modality, func(t *testing.T) {
			got := SupportsModality(tt.provider, tt.modality)
			if got != tt.want {
				t.Errorf("SupportsModality(%q, %q) = %v, want %v", tt.provider, tt.modality, got, tt.want)
			}
		})
	}
}

func TestSupportsModality_ZeroValueProviderCapability(t *testing.T) {
	zero := ProviderCapability{}
	if zero.Embeddings {
		t.Error("zero-value ProviderCapability.Embeddings should be false")
	}
	if zero.TTS {
		t.Error("zero-value ProviderCapability.TTS should be false")
	}
	if zero.STT {
		t.Error("zero-value ProviderCapability.STT should be false")
	}
	if zero.ImageGeneration {
		t.Error("zero-value ProviderCapability.ImageGeneration should be false")
	}
}

func TestSupportsModality_ConsistentWithStructFields(t *testing.T) {
	checks := []struct {
		provider string
		modality string
		field    func(ProviderCapability) bool
	}{
		{"openai", "embeddings", func(c ProviderCapability) bool { return c.Embeddings }},
		{"openai", "tts", func(c ProviderCapability) bool { return c.TTS }},
		{"openai", "stt", func(c ProviderCapability) bool { return c.STT }},
		{"openai", "image_generation", func(c ProviderCapability) bool { return c.ImageGeneration }},
		{"gemini", "embeddings", func(c ProviderCapability) bool { return c.Embeddings }},
		{"gemini", "tts", func(c ProviderCapability) bool { return c.TTS }},
		{"gemini", "image_generation", func(c ProviderCapability) bool { return c.ImageGeneration }},
		{"minimax", "tts", func(c ProviderCapability) bool { return c.TTS }},
		{"minimax", "image_generation", func(c ProviderCapability) bool { return c.ImageGeneration }},
	}
	for _, tt := range checks {
		t.Run(tt.provider+"/"+tt.modality, func(t *testing.T) {
			cap, ok := ProviderCapabilities[tt.provider]
			if !ok {
				t.Fatalf("provider %q missing from ProviderCapabilities", tt.provider)
			}
			fromStruct := tt.field(cap)
			fromHelper := SupportsModality(tt.provider, tt.modality)
			if fromStruct != fromHelper {
				t.Errorf("SupportsModality(%q, %q) = %v but struct field = %v (inconsistent)", tt.provider, tt.modality, fromHelper, fromStruct)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// End of modality contract tests.
// ---------------------------------------------------------------------------

func TestSupportsToolCalls(t *testing.T) {
	tests := []struct {
		provider string
		want     bool
	}{
		{"openai", true},
		{"anthropic", true},
		{"meridian", true},
		{"copilot", true},
		{"codex", true},
		{"opencode", true},
		{"gemini", true},
		{"openrouter", true},
		{"minimax", true},
		// Bedrock provider-level default is conservative (false) — Nova models don't support tools.
		// Per-model truth is available via BedrockModelCapabilities.
		{"bedrock", false},
		{"unknown-provider", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			if got := SupportsToolCalls(tt.provider); got != tt.want {
				t.Errorf("SupportsToolCalls(%q) = %v, want %v", tt.provider, got, tt.want)
			}
		})
	}
}

func TestSupportsStreaming(t *testing.T) {
	tests := []struct {
		provider string
		want     bool
	}{
		{"openai", true},
		{"copilot", true},
		{"unknown-provider", true}, // safe default
		{"", true},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			if got := SupportsStreaming(tt.provider); got != tt.want {
				t.Errorf("SupportsStreaming(%q) = %v, want %v", tt.provider, got, tt.want)
			}
		})
	}
}

func TestSupportsToolCalls_StrictDefault(t *testing.T) {
	// Strict policy: unknown providers must NOT support tools
	unknowns := []string{"unknown", "custom-proxy", "new-provider", ""}
	for _, p := range unknowns {
		if SupportsToolCalls(p) {
			t.Errorf("SupportsToolCalls(%q) = true, want false (strict default)", p)
		}
	}
}

func TestProviderCapabilities_AllProvidersCovered(t *testing.T) {
	required := []string{
		"claude-max", "anthropic", "meridian",
		"codex", "copilot", "opencode",
		"openai", "gemini", "openrouter",
		"minimax", "bedrock",
	}
	for _, p := range required {
		if _, ok := ProviderCapabilities[p]; !ok {
			t.Errorf("provider %q missing from ProviderCapabilities", p)
		}
	}
}

func TestBedrockModelCapabilities_ClaudeModels(t *testing.T) {
	tests := []struct {
		alias         string
		wantToolCalls bool
		wantVision    bool
		wantThinking  bool
		wantStreaming bool
	}{
		// Claude models: full capability
		{"claude-opus-4.7", true, true, true, true},
		{"claude-sonnet-4.6", true, true, true, true},
		// Haiku 4.5: tools+vision but no thinking
		{"claude-haiku-4.5", true, true, false, true},
		// Nova models: no tools (except Nova Pro), no thinking
		{"nova-micro", false, false, false, true},
		{"nova-lite", false, false, false, true},
		{"nova-pro", true, true, false, true},
		{"nova-2-lite", false, false, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.alias, func(t *testing.T) {
			cap := BedrockModelCapabilities(tt.alias)
			if cap.ToolCalls != tt.wantToolCalls {
				t.Errorf("BedrockModelCapabilities(%q).ToolCalls = %v, want %v", tt.alias, cap.ToolCalls, tt.wantToolCalls)
			}
			if cap.Vision != tt.wantVision {
				t.Errorf("BedrockModelCapabilities(%q).Vision = %v, want %v", tt.alias, cap.Vision, tt.wantVision)
			}
			if cap.Thinking != tt.wantThinking {
				t.Errorf("BedrockModelCapabilities(%q).Thinking = %v, want %v", tt.alias, cap.Thinking, tt.wantThinking)
			}
			if cap.Streaming != tt.wantStreaming {
				t.Errorf("BedrockModelCapabilities(%q).Streaming = %v, want %v", tt.alias, cap.Streaming, tt.wantStreaming)
			}
		})
	}
}

func TestBedrockModelCapabilities_PrefixStripped(t *testing.T) {
	// "bedrock/claude-opus-4.7" and "claude-opus-4.7" must return the same result
	withPrefix := BedrockModelCapabilities("bedrock/claude-opus-4.7")
	withoutPrefix := BedrockModelCapabilities("claude-opus-4.7")
	if withPrefix != withoutPrefix {
		t.Errorf("prefix stripping mismatch: with=%+v without=%+v", withPrefix, withoutPrefix)
	}
}

func TestBedrockModelCapabilities_UnknownFallback(t *testing.T) {
	// Unknown model → conservative default (no tools, no vision, no thinking)
	cap := BedrockModelCapabilities("some-unknown-model")
	if cap.ToolCalls {
		t.Error("unknown Bedrock model should not report ToolCalls=true")
	}
	if cap.Vision {
		t.Error("unknown Bedrock model should not report Vision=true")
	}
	if cap.Thinking {
		t.Error("unknown Bedrock model should not report Thinking=true")
	}
	if !cap.Streaming {
		t.Error("unknown Bedrock model should still report Streaming=true")
	}
}

func TestBedrockModelCapabilities_AllAliasesCovered(t *testing.T) {
	// Every alias in the provider's aliasToModelID must have a capability entry
	knownAliases := []string{
		"claude-opus-4.7",
		"claude-sonnet-4.6",
		"claude-haiku-4.5",
		"nova-micro",
		"nova-lite",
		"nova-pro",
		"nova-2-lite",
	}
	for _, alias := range knownAliases {
		if _, ok := bedrockModelCapabilities[alias]; !ok {
			t.Errorf("alias %q missing from bedrockModelCapabilities", alias)
		}
	}
}

func TestSupportsToolCallsForModel_BedrockClaude(t *testing.T) {
	// Bedrock Claude models must pass tool-use routing despite provider-level default=false.
	claudeModels := []string{
		"claude-opus-4.7",
		"claude-sonnet-4.6",
		"claude-haiku-4.5",
		"bedrock/claude-opus-4.7",
		"bedrock/claude-sonnet-4.6",
	}
	for _, m := range claudeModels {
		if !SupportsToolCallsForModel("bedrock", m) {
			t.Errorf("SupportsToolCallsForModel(\"bedrock\", %q) = false, want true (Claude on Bedrock supports tools)", m)
		}
	}
}

func TestSupportsToolCallsForModel_BedrockNova(t *testing.T) {
	// Nova Micro, Lite, and 2 Lite must remain blocked for tool-use routing.
	// Nova Pro supports tool calls via Bedrock Converse API (P10.78).
	novaBlocked := []string{"nova-micro", "nova-lite", "nova-2-lite"}
	for _, m := range novaBlocked {
		if SupportsToolCallsForModel("bedrock", m) {
			t.Errorf("SupportsToolCallsForModel(\"bedrock\", %q) = true, want false (Nova Micro/Lite does not support tools)", m)
		}
	}
	// Nova Pro must be allowed.
	if !SupportsToolCallsForModel("bedrock", "nova-pro") {
		t.Errorf("SupportsToolCallsForModel(\"bedrock\", \"nova-pro\") = false, want true (Nova Pro supports tools via Converse API)")
	}
}

func TestSupportsToolCallsForModel_NonBedrockDelegates(t *testing.T) {
	// Non-bedrock providers must delegate to SupportsToolCalls unchanged.
	tests := []struct {
		provider string
		model    string
		want     bool
	}{
		{"openai", "gpt-4o", true},
		{"anthropic", "claude-3-5-sonnet", true},
		{"unknown-provider", "any-model", false},
	}
	for _, tt := range tests {
		got := SupportsToolCallsForModel(tt.provider, tt.model)
		if got != tt.want {
			t.Errorf("SupportsToolCallsForModel(%q, %q) = %v, want %v", tt.provider, tt.model, got, tt.want)
		}
	}
}

func TestSupportsToolCallsForModel_BedrockUnknownModel(t *testing.T) {
	// Unknown Bedrock model → conservative default (no tools).
	if SupportsToolCallsForModel("bedrock", "some-future-model") {
		t.Error("SupportsToolCallsForModel(\"bedrock\", \"some-future-model\") = true, want false (unknown model → conservative)")
	}
}

// ---------------------------------------------------------------------------
// EVO-11: Codex vision capability correctness
// ---------------------------------------------------------------------------

// TestCodexVision_IsFalse asserts that Codex Vision capability is false.
// Codex uses chatgpt.com/backend-api/codex/responses (internal path) and
// normalizeContent() silently drops image_url parts — vision routing is unsafe.
func TestCodexVision_IsFalse(t *testing.T) {
	cap, ok := ProviderCapabilities["codex"]
	if !ok {
		t.Fatal("codex missing from ProviderCapabilities")
	}
	if cap.Vision {
		t.Error("codex Vision = true, want false: Codex normalizeContent drops image_url parts silently")
	}
}

// TestCodexChatCapabilities_Unchanged asserts that Codex chat/stream/tool-call
// capabilities remain true after the Vision fix.
func TestCodexChatCapabilities_Unchanged(t *testing.T) {
	cap, ok := ProviderCapabilities["codex"]
	if !ok {
		t.Fatal("codex missing from ProviderCapabilities")
	}
	if !cap.ToolCalls {
		t.Error("codex ToolCalls = false, want true")
	}
	if !cap.Streaming {
		t.Error("codex Streaming = false, want true")
	}
}
