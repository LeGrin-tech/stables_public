package main

import (
	"testing"

	"github.com/maximhq/bifrost/core/schemas"
)

func TestGetConfigForProvider_OpenRouterHeaders(t *testing.T) {
	a := &RouterAccount{}
	cfg, err := a.GetConfigForProvider(schemas.OpenRouter)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := map[string]string{
		"HTTP-Referer": "https://example.local",
		"X-Title":      "StablesRouter",
	}

	for k, v := range want {
		got, ok := cfg.NetworkConfig.ExtraHeaders[k]
		if !ok {
			t.Errorf("missing header %q", k)
		} else if got != v {
			t.Errorf("header %q = %q, want %q", k, got, v)
		}
	}
}

func TestGetConfigForProvider_NonOpenRouterNoExtraHeaders(t *testing.T) {
	a := &RouterAccount{}
	for _, p := range []schemas.ModelProvider{schemas.OpenAI, schemas.Anthropic, schemas.Gemini} {
		cfg, err := a.GetConfigForProvider(p)
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", p, err)
		}
		if len(cfg.NetworkConfig.ExtraHeaders) > 0 {
			t.Errorf("provider %s should not have extra headers, got %v", p, cfg.NetworkConfig.ExtraHeaders)
		}
	}
}

func TestRouterAccount_OpenAIAPIAliasUsesOpenAIKey(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "test-key-001")

	a := &RouterAccount{}
	keys, err := a.GetKeysForProvider(t.Context(), schemas.ModelProvider("openai-api"))
	if err != nil {
		t.Fatalf("GetKeysForProvider(openai-api) unexpected error: %v", err)
	}
	if len(keys) != 1 {
		t.Fatalf("got %d keys, want 1", len(keys))
	}
	if keys[0].Value.Val != "test-key-001" {
		t.Fatalf("openai-api alias key = %q, want configured OPENAI_API_KEY", keys[0].Value.Val)
	}
}
