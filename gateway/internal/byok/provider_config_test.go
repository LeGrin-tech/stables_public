package byok

import (
	"testing"
)

func TestNewProxyProvider_OpenAI(t *testing.T) {
	p, err := NewProxyProvider("openai", "test-key-003")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-openai" {
		t.Errorf("name = %q, want byok-openai", p.Name())
	}
}

func TestNewProxyProvider_Anthropic(t *testing.T) {
	p, err := NewProxyProvider("anthropic", "test-key-004")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-anthropic" {
		t.Errorf("name = %q, want byok-anthropic", p.Name())
	}
}

func TestNewProxyProvider_Unknown(t *testing.T) {
	_, err := NewProxyProvider("unknown-provider", "key")
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestNewProxyProvider_OpenRouter(t *testing.T) {
	p, err := NewProxyProvider("openrouter", "test-key-005")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-openrouter" {
		t.Errorf("name = %q, want byok-openrouter", p.Name())
	}
}

func TestNewProxyProvider_Gemini(t *testing.T) {
	p, err := NewProxyProvider("gemini", "AIza-test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-gemini" {
		t.Errorf("name = %q, want byok-gemini", p.Name())
	}
}

func TestNewProxyProvider_Bedrock(t *testing.T) {
	p, err := NewProxyProvider("bedrock", "opencode-bedrock")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-bedrock" {
		t.Errorf("name = %q, want byok-bedrock", p.Name())
	}
}

func TestRegisterEndpoint(t *testing.T) {
	RegisterEndpoint("custom-llm", ProviderEndpoint{
		BaseURL:    "https://custom.api.com",
		ChatPath:   "/chat",
		AuthFormat: "Bearer %s",
	})
	p, err := NewProxyProvider("custom-llm", "key-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if p.Name() != "byok-custom-llm" {
		t.Errorf("name = %q, want byok-custom-llm", p.Name())
	}
	// Clean up
	unregisterEndpoint("custom-llm")
}
