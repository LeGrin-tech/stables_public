package routing

import (
	"testing"
)

// TestOpenAIProviderCapabilities_GPT55_Audit tests that OpenAI provider supports all expected capabilities.
// These are AUDIT-ONLY tests per EVO-1 planning - verifying OpenAI capabilities are true.
// If any fail, STOP and ask Sage before expanding architecture (per planning warnings).
func TestOpenAIProviderCapabilities_GPT55_Audit(t *testing.T) {
	// OpenAI provider must have full capabilities for gpt-5.5
	cap, ok := ProviderCapabilities["openai"]
	if !ok {
		t.Fatal("openai provider not found in ProviderCapabilities (RED: capabilities missing)")
	}

	if !cap.ToolCalls {
		t.Error("openai provider should support ToolCalls=true for gpt-5.5 (RED: capability false)")
	}
	if !cap.Streaming {
		t.Error("openai provider should support Streaming=true for gpt-5.5 (RED: capability false)")
	}
	if !cap.Vision {
		t.Error("openai provider should support Vision=true for gpt-5.5 (RED: capability false)")
	}
	if !cap.Thinking {
		t.Error("openai provider should support Thinking=true for gpt-5.5 (RED: capability false)")
	}
}

// TestSupportsToolCalls_OpenAI_GPT55 tests that OpenAI supports tool calls for gpt-5.5.
// RED: This test FAILS if openai provider capabilities are not configured.
func TestSupportsToolCalls_OpenAI_GPT55(t *testing.T) {
	if !SupportsToolCalls("openai") {
		t.Error("SupportsToolCalls(\"openai\") = false, want true for gpt-5.5 (RED: capability not set)")
	}
}

// TestSupportsStreaming_OpenAI_GPT55 tests that OpenAI supports streaming for gpt-5.5.
func TestSupportsStreaming_OpenAI_GPT55(t *testing.T) {
	if !SupportsStreaming("openai") {
		t.Error("SupportsStreaming(\"openai\") = false, want true for gpt-5.5")
	}
}

// TestGPT55_ToolCallsRouting verifies gpt-5.5 can be used for tool/function calling.
// RED: This test FAILS if OpenAI tool calls capability is not enabled.
func TestGPT55_ToolCallsRouting(t *testing.T) {
	// gpt-5.5 is an OpenAI model, so it should support tool calls
	if !SupportsToolCallsForModel("openai", "gpt-5.5") {
		t.Error("SupportsToolCallsForModel(\"openai\", \"gpt-5.5\") = false, want true (RED: tool routing blocked)")
	}
}

// TestGPT55_StreamingRouting verifies gpt-5.5 can be used for streaming.
// This is a provider-level check since streaming is provider-wide.
func TestGPT55_StreamingRouting(t *testing.T) {
	if !SupportsStreaming("openai") {
		t.Error("SupportsStreaming(\"openai\") = false for gpt-5.5 streaming")
	}
}
