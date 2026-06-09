package main

import (
	"context"
	"fmt"
	"os"

	"github.com/maximhq/bifrost/core/schemas"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// RouterAccount implements Bifrost's schemas.Account interface.
// It provides the list of configured providers and their keys.
// Phase 0: returns only pay-as-you-go providers that have env vars set.
// Phase 3+: will add subscription providers (CLIProxyAPI, OpenCode, Copilot).
type RouterAccount struct{}

func (a *RouterAccount) GetConfiguredProviders() ([]schemas.ModelProvider, error) {
	var providers []schemas.ModelProvider

	// Pay-as-you-go providers — available if API key is set
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		providers = append(providers, schemas.Anthropic)
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		providers = append(providers, schemas.OpenAI)
	}
	if os.Getenv("GEMINI_API_KEY") != "" {
		providers = append(providers, schemas.Gemini)
	}
	if os.Getenv("OPENROUTER_API_KEY") != "" {
		providers = append(providers, schemas.OpenRouter)
	}

	// Subscription providers (Claude Max, Codex, Copilot, OpenCode) are registered
	// separately in the SubProvider registry, not through Bifrost.

	return providers, nil
}

// unrestrictedModels is the wildcard allow-list Bifrost understands. Without
// it every key starts with an empty WhiteList, which Bifrost treats as
// "no models allowed" — that's what produced
// `no keys found that support model: gpt-4o-transcribe` on multipart STT.
// We operate a single-tenant router behind a separate bearer auth layer, so
// per-key model scoping adds no value; one wildcard at registration time
// keeps chat + transcription + image + embeddings all routable without a
// hardcoded model list that rots every time OpenAI ships a new SKU.
var unrestrictedModels = schemas.WhiteList{"*"}

func (a *RouterAccount) GetKeysForProvider(ctx context.Context, provider schemas.ModelProvider) ([]schemas.Key, error) {
	provider = schemas.ModelProvider(routing.CanonicalProviderName(string(provider)))
	switch provider {
	case schemas.Anthropic:
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("ANTHROPIC_API_KEY not set")
		}
		return []schemas.Key{{
			Value:  schemas.EnvVar{Val: key},
			Models: unrestrictedModels,
			Weight: 1.0,
		}}, nil

	case schemas.OpenAI:
		key := os.Getenv("OPENAI_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("OPENAI_API_KEY not set")
		}
		return []schemas.Key{{
			Value:  schemas.EnvVar{Val: key},
			Models: unrestrictedModels,
			Weight: 1.0,
		}}, nil

	case schemas.Gemini:
		key := os.Getenv("GEMINI_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("GEMINI_API_KEY not set")
		}
		return []schemas.Key{{
			Value:  schemas.EnvVar{Val: key},
			Models: unrestrictedModels,
			Weight: 1.0,
		}}, nil

	case schemas.OpenRouter:
		key := os.Getenv("OPENROUTER_API_KEY")
		if key == "" {
			return nil, fmt.Errorf("OPENROUTER_API_KEY not set")
		}
		return []schemas.Key{{
			Value:  schemas.EnvVar{Val: key},
			Models: unrestrictedModels,
			Weight: 1.0,
		}}, nil

	default:
		return nil, fmt.Errorf("unsupported provider: %s", provider)
	}
}

func (a *RouterAccount) GetConfigForProvider(provider schemas.ModelProvider) (*schemas.ProviderConfig, error) {
	provider = schemas.ModelProvider(routing.CanonicalProviderName(string(provider)))
	cfg := &schemas.ProviderConfig{
		NetworkConfig:            schemas.DefaultNetworkConfig,
		ConcurrencyAndBufferSize: schemas.DefaultConcurrencyAndBufferSize,
	}

	if provider == schemas.OpenRouter {
		cfg.NetworkConfig.ExtraHeaders = map[string]string{
			"HTTP-Referer": "https://example.local",
			"X-Title":      "StablesRouter",
		}
	}

	return cfg, nil
}
