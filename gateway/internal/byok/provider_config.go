package byok

import (
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/bedrock"
	"github.com/stables-dev/stables/gateway/internal/providers/httpproxy"
)

// ProviderEndpoint defines the upstream API endpoint for a BYOK provider.
type ProviderEndpoint struct {
	BaseURL      string
	ChatPath     string
	AuthFormat   string            // "Bearer %s" — applied to Authorization header
	ExtraHeaders map[string]string // static extra headers (e.g. anthropic-version)
	// AuthHeaderName, if non-empty, places the raw API key into this header
	// instead of the Authorization header.
	AuthHeaderName string
}

// SECTION: endpoint registry

var _endpointRegistry = struct {
	mu   sync.RWMutex
	data map[string]ProviderEndpoint
}{
	data: map[string]ProviderEndpoint{
		"openai": {
			BaseURL:    "https://api.openai.com",
			ChatPath:   "/v1/chat/completions",
			AuthFormat: "Bearer %s",
		},
		"anthropic": {
			BaseURL:        "https://api.anthropic.com",
			ChatPath:       "/v1/messages",
			AuthHeaderName: "x-api-key",
			ExtraHeaders: map[string]string{
				"anthropic-version": "2023-06-01",
			},
		},
		"openrouter": {
			BaseURL:    "https://openrouter.ai/api",
			ChatPath:   "/v1/chat/completions",
			AuthFormat: "Bearer %s",
		},
		"gemini": {
			BaseURL:    "https://generativelanguage.googleapis.com",
			ChatPath:   "/v1beta/openai/chat/completions",
			AuthFormat: "Bearer %s",
		},
		"bedrock": {
			BaseURL:  "aws-bedrock",
			ChatPath: "/converse",
		},
	},
}

func lookupEndpoint(name string) (ProviderEndpoint, bool) {
	_endpointRegistry.mu.RLock()
	defer _endpointRegistry.mu.RUnlock()
	ep, ok := _endpointRegistry.data[name]
	return ep, ok
}

// RegisterEndpoint adds or overrides a provider endpoint for BYOK routing.
// Safe for concurrent use. Intended for testing or custom provider URLs.
func RegisterEndpoint(name string, ep ProviderEndpoint) {
	_endpointRegistry.mu.Lock()
	defer _endpointRegistry.mu.Unlock()
	_endpointRegistry.data[name] = ep
}

// unregisterEndpoint removes a provider endpoint from the registry.
// Exists only for test cleanup; not exported.
func unregisterEndpoint(name string) {
	_endpointRegistry.mu.Lock()
	defer _endpointRegistry.mu.Unlock()
	delete(_endpointRegistry.data, name)
}

// SECTION: provider factory

// NewProxyProvider creates a provider for BYOK routing.
// Returns an error if the provider is not registered.
func NewProxyProvider(providerName, apiKey string) (providers.SubProvider, error) {
	if providerName == "bedrock" {
		return bedrock.New(bedrock.Config{
			Name:    "byok-bedrock",
			Profile: apiKey,
		}), nil
	}

	ep, ok := lookupEndpoint(providerName)
	if !ok {
		return nil, fmt.Errorf("byok: no known endpoint for provider %q", providerName)
	}

	cfg := httpproxy.Config{
		Name:     "byok-" + providerName,
		BaseURL:  ep.BaseURL,
		ChatPath: ep.ChatPath,
		Timeout:  90 * time.Second,
	}

	if len(ep.ExtraHeaders) > 0 {
		cfg.ExtraHeaders = maps.Clone(ep.ExtraHeaders)
	}

	if ep.AuthHeaderName != "" {
		if cfg.ExtraHeaders == nil {
			cfg.ExtraHeaders = make(map[string]string)
		}
		cfg.ExtraHeaders[ep.AuthHeaderName] = apiKey
	} else if ep.AuthFormat != "" {
		cfg.AuthHeader = fmt.Sprintf(ep.AuthFormat, apiKey)
	}

	return httpproxy.New(cfg), nil
}
