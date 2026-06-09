package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/anthropic"
	"github.com/stables-dev/stables/gateway/internal/providers/bedrock"
	"github.com/stables-dev/stables/gateway/internal/providers/codex"
	"github.com/stables-dev/stables/gateway/internal/providers/copilot"
	"github.com/stables-dev/stables/gateway/internal/providers/minimax"
	"github.com/stables-dev/stables/gateway/internal/providers/opencode"
	"github.com/stables-dev/stables/gateway/internal/routing"
)

// registerSubProviders reads subscription proxy URLs from env vars and registers them.
// Each provider is optional — only registered if its env var is set.
func registerSubProviders(registry *providers.Registry) {
	// Claude Max via Anthropic-native sidecar
	if url := os.Getenv("CLAUDE_MAX_URL"); url != "" {
		registry.Register(anthropic.New(anthropic.Config{
			Name:             "claude-max",
			SidecarURL:       url,
			AnthropicVersion: "2023-06-01",
		}))
		log.Printf("registered subscription provider: claude-max -> %s", url)
	}

	// OpenAI Pro via Codex provider (token file + cache TTL)
	if url := os.Getenv("OPENAI_PRO_URL"); url != "" {
		registry.Register(codex.New(codex.Config{
			Name:      "openai-pro-1",
			BaseURL:   url,
			APIKey:    os.Getenv("OPENAI_PRO_AUTH"),
			TokenFile: os.Getenv("OPENAI_PRO_TOKEN_FILE"),
		}))
		log.Printf("registered subscription provider: openai-pro-1 -> %s", url)
	}

	// OpenAI Codex subscription (ChatGPT Codex backend via JWT token)
	registerCodexSubscription(registry)

	// MiniMax.io subscription
	registerMinimaxProvider(registry)

	// Amazon Bedrock via local AWS profile / credentials
	registerBedrockProvider(registry)

	// OpenCode via OpenAI-compatible endpoint
	registerOpenCodeProvider(registry)

	// Copilot via provider-specific plugin
	registerCopilotProvider(registry)

	// Ensure Copilot has at least memory initiator store if not already set by Redis
	if sub := registry.Get("copilot"); sub != nil {
		if cp, ok := sub.(*copilot.Provider); ok {
			cp.SetInitiatorStore(copilot.NewInMemoryInitiatorStore())
		}
	}
}

// registerCodexSubscription handles Codex provider registration.
func registerCodexSubscription(registry *providers.Registry) {
	codexBase := os.Getenv("CODEX_URL")
	codexKey := os.Getenv("CODEX_API_KEY")
	codexTokenFile := os.Getenv("CODEX_TOKEN_FILE")
	codexCredsFile := os.Getenv("CODEX_CREDENTIALS_FILE")

	if codexKey == "" && codexTokenFile == "" && codexCredsFile == "" {
		return
	}

	cfg := codex.Config{
		Name:            "codex",
		APIKey:          codexKey,
		TokenFile:       codexTokenFile,
		CredentialsFile: codexCredsFile,
	}
	if codexBase != "" {
		cfg.BaseURL = codexBase
	}
	prov := codex.New(cfg)
	registry.Register(prov)
	prov.StartRefreshLoop(context.Background())

	effectiveBase := codexBase
	if effectiveBase == "" {
		effectiveBase = "https://chatgpt.com"
	}
	log.Printf("registered subscription provider: codex -> %s", effectiveBase)
}

// registerMinimaxProvider handles MiniMax provider registration.
func registerMinimaxProvider(registry *providers.Registry) {
	key := os.Getenv("MINIMAX_API_KEY")
	if key == "" {
		return
	}

	baseURL := os.Getenv("MINIMAX_URL")
	if baseURL == "" {
		baseURL = "https://api.minimax.io"
	}
	registry.Register(minimax.New(minimax.Config{
		Name:    "minimax",
		BaseURL: baseURL,
		APIKey:  key,
	}))
	log.Printf("registered subscription provider: minimax -> %s", baseURL)
}

// registerBedrockProvider handles Amazon Bedrock provider registration.
func registerBedrockProvider(registry *providers.Registry) {
	if !bedrock.IsConfigured() {
		return
	}

	profile := os.Getenv("BEDROCK_AWS_PROFILE")
	if profile == "" {
		profile = os.Getenv("AWS_PROFILE")
	}
	region := os.Getenv("BEDROCK_AWS_REGION")
	if region == "" {
		region = os.Getenv("AWS_REGION")
	}
	if region == "" {
		region = os.Getenv("AWS_DEFAULT_REGION")
	}

	registry.Register(bedrock.New(bedrock.Config{
		Name:    "bedrock",
		Profile: profile,
		Region:  region,
	}))
	log.Printf("registered provider: bedrock (profile=%q region=%q)", profile, region)
}

// registerOpenCodeProvider handles OpenCode provider registration.
func registerOpenCodeProvider(registry *providers.Registry) {
	key := os.Getenv("OPENCODE_API_KEY")
	if key == "" {
		return
	}

	cfg := opencode.Config{
		Name:   "opencode",
		APIKey: key,
	}
	if url := os.Getenv("OPENCODE_URL"); url != "" {
		cfg.BaseURL = url
	}
	registry.Register(opencode.New(cfg))
	log.Printf("registered subscription provider: opencode")
}

// registerCopilotProvider handles Copilot provider registration.
func registerCopilotProvider(registry *providers.Registry) {
	url := os.Getenv("COPILOT_URL")
	if url == "" {
		return
	}

	registry.Register(copilot.New(copilot.Config{
		Name:            "copilot",
		BaseURL:         url,
		GitHubModelsURL: os.Getenv("GITHUB_MODELS_URL"),
		Token:           os.Getenv("COPILOT_AUTH"),
		TokenFile:       os.Getenv("COPILOT_TOKEN_FILE"),
	}))

	ghModelsURL := os.Getenv("GITHUB_MODELS_URL")
	if ghModelsURL != "" {
		log.Printf("registered subscription provider: copilot -> %s (github-models: %s)", url, ghModelsURL)
	} else {
		log.Printf("registered subscription provider: copilot -> %s", url)
	}
}

// buildRoutingConfig creates the priority chain from registered subscription providers + API providers.
// Subscription providers come first (they're free), API providers are paid fallback.
func buildRoutingConfig(registry *providers.Registry) routing.Config {
	var chain []routing.ProviderEntry
	var paidPlugins []routing.ProviderEntry

	// Free subscription providers first; paid plugin providers after them.
	for _, sub := range registry.All() {
		family := modelFamily(sub.Name())
		entry := routing.ProviderEntry{
			Name:        sub.Name(),
			Type:        routing.TypeSubscription,
			ModelFamily: family,
		}
		if sub.IsPaid() {
			entry.Type = routing.TypeAPI
			paidPlugins = append(paidPlugins, entry)
			continue
		}
		chain = append(chain, entry)
	}
	chain = append(chain, paidPlugins...)

	// API providers as paid fallback
	addAPIProviderIfKeySet(&chain, "anthropic", "ANTHROPIC_API_KEY", "claude")
	addAPIProviderIfKeySet(&chain, "openai", "OPENAI_API_KEY", "openai")
	addAPIProviderIfKeySet(&chain, "gemini", "GEMINI_API_KEY", "gemini")
	addAPIProviderIfKeySet(&chain, "openrouter", "OPENROUTER_API_KEY", "openrouter")

	logProviders(chain)

	return routing.Config{PriorityChain: chain}
}

// modelFamily determines the model family based on provider name.
func modelFamily(name string) string {
	switch {
	case strings.Contains(name, "claude") || strings.Contains(name, "copilot"):
		return "claude"
	case strings.Contains(name, "opencode"):
		return "opencode"
	case strings.Contains(name, "openai") || strings.Contains(name, "codex"):
		return "openai"
	case strings.Contains(name, "minimax"):
		return "minimax"
	case strings.Contains(name, "bedrock"):
		return ""
	}
	return ""
}

// addAPIProviderIfKeySet adds an API provider if its key env var is set.
func addAPIProviderIfKeySet(chain *[]routing.ProviderEntry, name, envKey, family string) {
	if os.Getenv(envKey) == "" {
		return
	}
	*chain = append(*chain, routing.ProviderEntry{
		Name:        name,
		Type:        routing.TypeAPI,
		ModelFamily: family,
	})
}

// logProviders logs the configured routing chain.
func logProviders(chain []routing.ProviderEntry) {
	log.Printf("routing chain: %d providers", len(chain))
	for i, p := range chain {
		log.Printf("  [%d] %s (%s, family=%s)", i, p.Name, p.Type, p.ModelFamily)
	}
}
