package routing

import (
	"testing"
)

// stubStatus implements StatusChecker for testing.
type stubStatus struct {
	statuses map[string]string // provider name → status
}

func (s *stubStatus) ProviderStatus(name string) string {
	if st, ok := s.statuses[name]; ok {
		return st
	}
	return "unconfigured"
}

func newStubStatus(m map[string]string) *stubStatus {
	return &stubStatus{statuses: m}
}

func TestRouter_SelectsHighestPriority(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
		"anthropic":    "healthy",
	}))

	result, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "claude-max" {
		t.Errorf("expected claude-max, got %s", result.Provider.Name)
	}
}

func TestRouter_SkipsUnhealthy(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "error",
		"anthropic":  "healthy",
	}))

	// Without PaidFallback, should get ErrNoProviders (only subscription claude-max available, but unhealthy)
	_, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if err != ErrNoProviders {
		t.Fatalf("expected ErrNoProviders without paid fallback, got %v", err)
	}

	// With PaidFallback, should fall back to paid API provider
	result, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "anthropic" {
		t.Errorf("expected anthropic, got %s", result.Provider.Name)
	}
	if len(result.Skipped) != 1 || result.Skipped[0] != "claude-max" {
		t.Errorf("expected skipped=[claude-max], got %v", result.Skipped)
	}
}

func TestRouter_SkipsExhausted(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "quota_exhausted",
		"anthropic":  "healthy",
	}))

	// Without PaidFallback: no providers
	_, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if err != ErrNoProviders {
		t.Fatalf("expected ErrNoProviders without paid fallback, got %v", err)
	}

	// With PaidFallback: falls back to paid API
	result, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "anthropic" {
		t.Errorf("expected anthropic, got %s", result.Provider.Name)
	}
}

func TestRouter_RespectsClientAllowedProviders(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
		"anthropic":    "healthy",
	}))

	// AllowedProviders restricts to only "anthropic" (API), but needs PaidFallback too
	result, err := e.Select(RoutingRequest{
		Model:            "claude-sonnet-4-20250514",
		AllowedProviders: []string{"anthropic"},
		PaidFallback:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "anthropic" {
		t.Errorf("expected anthropic (only allowed), got %s", result.Provider.Name)
	}
}

func TestRouter_PreferredProviderOverride(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
	}))

	result, err := e.Select(RoutingRequest{
		Model:             "gpt-4o",
		PreferredProvider: "openai-pro-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "openai-pro-1" {
		t.Errorf("expected openai-pro-1 (preferred), got %s", result.Provider.Name)
	}
}

func TestRouter_GPT55SkipsIncompatibleMiniMax(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "minimax", Type: TypeAPI, ModelFamily: "minimax"},
			{Name: "openai", Type: TypeAPI, ModelFamily: "openai"},
			{Name: "copilot", Type: TypeSubscription, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"codex":   "healthy",
		"minimax": "healthy",
		"openai":  "healthy",
		"copilot": "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "gpt-5.5", PaidFallback: true})

	for _, candidate := range candidates {
		if candidate.Name == "minimax" {
			t.Fatalf("SelectAll returned incompatible MiniMax candidate for gpt-5.5: %+v", candidates)
		}
	}
}

func TestRouter_ClaudeFamilyDoesNotSelectCodexFallback(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "minimax", Type: TypeAPI, ModelFamily: "minimax"},
		},
	}, newStubStatus(map[string]string{
		"codex":   "healthy",
		"minimax": "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "anthropic/claude-sonnet-4.6", PaidFallback: true})

	for _, candidate := range candidates {
		if candidate.Name == "codex" {
			t.Fatalf("SelectAll returned Codex for Claude/Sonnet family: %+v", candidates)
		}
	}
}

func TestProviderModelCompatible_CodexRejectsProviderPrefixedClaude(t *testing.T) {
	if IsProviderModelCompatible("codex", "copilot/claude-sonnet-4.6") {
		t.Fatal("codex must reject provider-prefixed Claude/Sonnet models")
	}
}

func TestProviderModelCompatible_CopilotRejectsAnthropicPrefixedClaude(t *testing.T) {
	if IsProviderModelCompatible("copilot", "anthropic/claude-sonnet-4.6") {
		t.Fatal("copilot must reject anthropic-prefixed Claude/Sonnet models")
	}
}

func TestProviderModelCompatible_CopilotAcceptsCopilotAndBareSonnet(t *testing.T) {
	for _, model := range []string{"copilot/claude-sonnet-4.6", "claude-sonnet-4.6"} {
		if !IsProviderModelCompatible("copilot", model) {
			t.Fatalf("copilot should accept %q", model)
		}
	}
}

func TestHasMismatchedProviderPrefix(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		model    string
		want     bool
	}{
		{name: "bare model", provider: "copilot", model: "claude-sonnet-4.6", want: false},
		{name: "matching provider prefix", provider: "copilot", model: "copilot/claude-sonnet-4.6", want: false},
		{name: "mismatched provider prefix", provider: "copilot", model: "anthropic/claude-sonnet-4.6", want: true},
		{name: "non-provider prefix", provider: "copilot", model: "meta-llama/llama-3-70b", want: false},
		{name: "router mode", provider: "copilot", model: "smart", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := hasMismatchedProviderPrefix(tc.provider, tc.model)
			if got != tc.want {
				t.Fatalf("hasMismatchedProviderPrefix(%q, %q) = %v, want %v", tc.provider, tc.model, got, tc.want)
			}
		})
	}
}

func TestProviderModelCompatible_ProviderPrefixMatrix(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		model    string
		want     bool
	}{
		{name: "codex rejects claude", provider: "codex", model: "claude-sonnet-4.6", want: false},
		{name: "codex rejects provider-prefixed claude", provider: "codex", model: "anthropic/claude-sonnet-4.6", want: false},
		{name: "copilot rejects anthropic-prefixed claude", provider: "copilot", model: "anthropic/claude-sonnet-4.6", want: false},
		{name: "copilot allows copilot-prefixed claude", provider: "copilot", model: "copilot/claude-sonnet-4.6", want: true},
		{name: "copilot allows bare claude", provider: "copilot", model: "claude-sonnet-4.6", want: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := IsProviderModelCompatible(tc.provider, tc.model)
			if got != tc.want {
				t.Fatalf("IsProviderModelCompatible(%q, %q) = %v, want %v", tc.provider, tc.model, got, tc.want)
			}
		})
	}
}

func TestRouter_GPT55PreferredMiniMaxIsSkipped(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeAPI, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "gpt-5.5", PreferredProvider: "minimax", PaidFallback: true})

	if len(candidates) == 0 || candidates[0].Name != "codex" {
		t.Fatalf("preferred incompatible MiniMax should be skipped in favor of compatible provider, got %+v", candidates)
	}
}

func TestRouter_PublicMiniMaxGPT55HasNoCompatibleDirectProvider(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeAPI, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{
		Model:            "gpt-5.5",
		AllowedProviders: []string{"minimax"},
		PaidFallback:     true,
	})

	if len(candidates) != 0 {
		t.Fatalf("minimax/gpt-5.5 direct stickiness should leave no compatible providers, got %+v", candidates)
	}
}

func TestRouter_DirectGPT55ProviderStickinessExcludesMiniMax(t *testing.T) {
	providers := []string{"codex", "openai", "copilot"}
	for _, directProvider := range providers {
		t.Run(directProvider, func(t *testing.T) {
			e := NewEngine(Config{
				PriorityChain: []ProviderEntry{
					{Name: directProvider, Type: TypeSubscription, ModelFamily: "openai"},
					{Name: "minimax", Type: TypeAPI, ModelFamily: "minimax"},
				},
			}, newStubStatus(map[string]string{
				directProvider: "healthy",
				"minimax":      "healthy",
			}))

			candidates := e.SelectAll(RoutingRequest{
				Model:            "gpt-5.5",
				AllowedProviders: []string{directProvider},
				PaidFallback:     true,
			})

			if len(candidates) != 1 || candidates[0].Name != directProvider {
				t.Fatalf("direct %s/gpt-5.5 candidates = %+v, want only %s", directProvider, candidates, directProvider)
			}
		})
	}
}

func TestRouter_PreferredButExhausted_NoPaidFallback(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "openai", Type: TypeAPI, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"openai-pro-1": "quota_exhausted",
		"openai":       "healthy",
	}))

	// Without PaidFallback: only paid OpenAI API available, but not allowed → error
	_, err := e.Select(RoutingRequest{
		Model:             "gpt-4o",
		PreferredProvider: "openai-pro-1",
	})
	if err != ErrNoProviders {
		t.Fatalf("expected ErrNoProviders without paid fallback, got %v", err)
	}
}

func TestRouter_PreferredButExhausted_WithPaidFallback(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "openai", Type: TypeAPI, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "quota_exhausted",
		"openai":       "healthy",
	}))

	// With PaidFallback: falls back to paid OpenAI API
	result, err := e.Select(RoutingRequest{
		Model:             "gpt-4o",
		PreferredProvider: "openai-pro-1",
		PaidFallback:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "openai" {
		t.Errorf("expected openai (paid fallback), got %s", result.Provider.Name)
	}
}

func TestRouter_AllExhausted(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "error",
		"anthropic":  "quota_exhausted",
	}))

	_, err := e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if err == nil {
		t.Fatal("expected error when all providers exhausted")
	}
	if err != ErrNoProviders {
		t.Errorf("expected ErrNoProviders, got %v", err)
	}
}

func TestRouter_ModelFamilyRouting(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
			{Name: "openai", Type: TypeAPI, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
		"anthropic":    "healthy",
		"openai":       "healthy",
	}))

	// GPT model should prefer OpenAI family
	result, err := e.Select(RoutingRequest{Model: "gpt-4o"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "openai-pro-1" {
		t.Errorf("gpt-4o: expected openai-pro-1, got %s", result.Provider.Name)
	}

	// Claude model should prefer Claude family
	result, err = e.Select(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "claude-max" {
		t.Errorf("claude: expected claude-max, got %s", result.Provider.Name)
	}
}

func TestRouter_AutoModel(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
	}))

	// "auto" should pick the first healthy provider regardless of family
	result, err := e.Select(RoutingRequest{Model: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "claude-max" {
		t.Errorf("auto: expected claude-max (first in chain), got %s", result.Provider.Name)
	}
}

func TestSelectAll_ReturnsOrderedCandidates(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "copilot", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "healthy",
		"copilot":    "healthy",
		"anthropic":  "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514", PaidFallback: true})
	if len(candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %d", len(candidates))
	}
	if candidates[0].Name != "claude-max" {
		t.Errorf("[0] expected claude-max, got %s", candidates[0].Name)
	}
	if candidates[1].Name != "copilot" {
		t.Errorf("[1] expected copilot, got %s", candidates[1].Name)
	}
	if candidates[2].Name != "anthropic" {
		t.Errorf("[2] expected anthropic, got %s", candidates[2].Name)
	}
}

func TestSelectAll_SkipsUnavailable(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "copilot", Type: TypeSubscription, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "error",
		"copilot":    "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate (copilot only), got %d", len(candidates))
	}
	if candidates[0].Name != "copilot" {
		t.Errorf("expected copilot, got %s", candidates[0].Name)
	}
}

func TestSelectAll_RespectsMaxCandidates(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "a", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "b", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "c", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "d", Type: TypeSubscription, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"a": "healthy", "b": "healthy", "c": "healthy", "d": "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) > MaxRetryAttempts {
		t.Errorf("expected at most %d candidates, got %d", MaxRetryAttempts, len(candidates))
	}
}

func TestRouter_GeminiModelRouting(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openai-pro-1", Type: TypeSubscription, ModelFamily: "openai"},
			{Name: "gemini", Type: TypeAPI, ModelFamily: "gemini"},
		},
	}, newStubStatus(map[string]string{
		"claude-max":   "healthy",
		"openai-pro-1": "healthy",
		"gemini":       "healthy",
	}))

	// Gemini model should match gemini family even though it's paid API
	result, err := e.Select(RoutingRequest{Model: "gemini-2.0-flash", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "gemini" {
		t.Errorf("gemini-2.0-flash: expected gemini, got %s", result.Provider.Name)
	}
}

func TestRouter_MinimaxModelRouting(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "opencode", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "openrouter", Type: TypeAPI, ModelFamily: "openrouter"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "healthy",
		"opencode":   "healthy",
		"openrouter": "healthy",
	}))

	// Minimax direct model should route to minimax family
	result, err := e.Select(RoutingRequest{Model: "minimax-m2.5", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "opencode" {
		t.Errorf("minimax-m2.5: expected opencode, got %s", result.Provider.Name)
	}

	// Minimax free model should route to minimax family
	result, err = e.Select(RoutingRequest{Model: "minimax-m2.5-free", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "opencode" {
		t.Errorf("minimax-m2.5-free: expected opencode, got %s", result.Provider.Name)
	}
}

func TestRouter_MinimaxProviderModelRouting(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openrouter", Type: TypeAPI, ModelFamily: "openrouter"},
			{Name: "opencode", Type: TypeAPI, ModelFamily: "minimax"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "healthy",
		"openrouter": "healthy",
		"opencode":   "healthy",
	}))

	// Minimax provider/model format should route to minimax family
	result, err := e.Select(RoutingRequest{Model: "minimax/minimax-m2.5:free", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "opencode" {
		t.Errorf("minimax/minimax-m2.5:free: expected opencode, got %s", result.Provider.Name)
	}
}

func TestRouter_OpenRouterModelRouting(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "openrouter", Type: TypeAPI, ModelFamily: "openrouter"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "healthy",
		"openrouter": "healthy",
	}))

	// Slash-separated models should match openrouter family
	result, err := e.Select(RoutingRequest{Model: "meta-llama/llama-3-70b", PaidFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Provider.Name != "openrouter" {
		t.Errorf("meta-llama/llama-3-70b: expected openrouter, got %s", result.Provider.Name)
	}
}

func TestModelFamily_MinimaxModels(t *testing.T) {
	cases := []struct {
		model    string
		expected string
	}{
		// Minimax direct naming (M2 family)
		{"minimax-m2.5", "minimax"},
		{"minimax-m2.5-free", "minimax"},
		{"minimax-m2", "minimax"},
		// Minimax provider/model format with minimax- prefix
		{"minimax/minimax-m2.5:free", "minimax"},
		{"minimax/minimax-m2.5", "minimax"},
		// Minimax provider/model format with bare M2 variants (case-insensitive prefix detection)
		{"minimax/M2.5", "minimax"},
		{"minimax/M2.7-highspeed", "minimax"},
		{"minimax/MiniMax-M2.5", "minimax"},
	}
	for _, tc := range cases {
		got := modelFamily(tc.model)
		if got != tc.expected {
			t.Errorf("modelFamily(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestModelFamily_AllProviders(t *testing.T) {
	cases := []struct {
		model    string
		expected string
	}{
		{"claude-sonnet-4-20250514", "claude"},
		{"gpt-4o", "openai"},
		{"o3-mini", "openai"},
		{"o4-mini", "openai"},
		{"gemini-2.0-flash", "gemini"},
		{"opencode/gpt-4o", "opencode"},
		{"meta-llama/llama-3-70b", "openrouter"},
		{"anthropic/claude-3-opus", "claude"},
		{"unknown-model", ""},
	}
	for _, tc := range cases {
		got := modelFamily(tc.model)
		if got != tc.expected {
			t.Errorf("modelFamily(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestSelectAll_NoPaidWithoutFlag(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "claude-max", Type: TypeSubscription, ModelFamily: "claude"},
			{Name: "anthropic", Type: TypeAPI, ModelFamily: "claude"},
		},
	}, newStubStatus(map[string]string{
		"claude-max": "healthy",
		"anthropic":  "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{Model: "claude-sonnet-4-20250514"})
	if len(candidates) != 1 {
		t.Fatalf("expected 1 (no paid), got %d", len(candidates))
	}
	if candidates[0].Name != "claude-max" {
		t.Errorf("expected claude-max, got %s", candidates[0].Name)
	}
}

// TestSelectAll_MinimaxDemotionForLargeBody verifies that minimax is demoted
// to the last position when the estimated token count (bodySize/4) exceeds
// minimaxTokenLimit (240000). A ~1.1MB body (~281600 tokens) should trigger demotion.
func TestSelectAll_MinimaxDemotionForLargeBody(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	// ~1.1MB body = 1126400 bytes → 281600 estimated tokens > 240000 limit
	bodySize := 1100 * 1024 // 1126400 bytes

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: bodySize,
	})

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	// Minimax should be demoted to last position since body is too large.
	if candidates[0].Name != "codex" {
		t.Errorf("[0] expected codex (demoted from minimax), got %s", candidates[0].Name)
	}
	if candidates[1].Name != "minimax" {
		t.Errorf("[1] expected minimax (demoted to end), got %s", candidates[1].Name)
	}
}

// TestSelectAll_MinimaxSkippedIfOnlyOption verifies minimax is not included
// if it's the only candidate and body is too large (would be skipped anyway).
func TestSelectAll_MinimaxNoDemoteIfSingleCandidate(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
	}))

	bodySize := 1100 * 1024 // 1126400 bytes, > 960000 threshold

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: bodySize,
	})

	// Only one candidate, can't demote (no other options).
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if candidates[0].Name != "minimax" {
		t.Errorf("expected minimax (only option), got %s", candidates[0].Name)
	}
}

// TestSelectAll_MinimaxNotDemotedSmallBody verifies minimax is NOT demoted
// when body size is below the threshold (bodySize/4 <= 240000).
func TestSelectAll_MinimaxNotDemotedSmallBody(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	// 500KB body = 512000 bytes → 128000 estimated tokens < 240000 limit
	bodySize := 500 * 1024

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: bodySize,
	})

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	// Minimax should remain first since body is small enough.
	if candidates[0].Name != "minimax" {
		t.Errorf("[0] expected minimax (no demotion for small body), got %s", candidates[0].Name)
	}
	if candidates[1].Name != "codex" {
		t.Errorf("[1] expected codex, got %s", candidates[1].Name)
	}
}

// TestSelectAll_MinimaxNoopWithZeroBodySize verifies zero body size doesn't trigger demotion.
func TestSelectAll_MinimaxNoopWithZeroBodySize(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: 0, // no body size info
	})

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	// Normal order preserved when body size is unknown.
	if candidates[0].Name != "minimax" {
		t.Errorf("[0] expected minimax, got %s", candidates[0].Name)
	}
	if candidates[1].Name != "codex" {
		t.Errorf("[1] expected codex, got %s", candidates[1].Name)
	}
}

// TestSelectAll_MinimaxDemotionForToolHeavyRequest verifies that minimax is demoted
// when a request has high token density due to large tools, even if total body size
// is moderate. This is a regression test for the production issue where requests with
// large tools/context were not being demoted, causing provider 400 errors.
//
// The problem: bodySize/4 heuristic underestimates tokens for tool-heavy requests.
// A ~700KB body with extensive tools can easily exceed 240K actual tokens, but
// 700*1024/4 = 179200 < 240000, so no demotion would occur with the standard heuristic.
// With the fix, tool-heavy requests use a 640KB threshold for demotion.
func TestSelectAll_MinimaxDemotionForToolHeavyRequest(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	// 700KB body: bodySize/4 = 179200 tokens (would NOT demote with standard heuristic)
	// But with large tools, actual token content can exceed 240K
	// Tool-heavy threshold is 640KB, so 700KB triggers demotion
	bodySize := 700 * 1024 // 716800 bytes

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: bodySize,
		HasTools: true, // tool-heavy request
	})

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	// With tool-heavy requests at this body size, minimax should be demoted
	// because actual token count likely exceeds the 240K limit.
	if candidates[0].Name != "codex" {
		t.Errorf("[0] expected codex (minimax demoted for tool-heavy %d byte body), got %s", bodySize, candidates[0].Name)
	}
	if candidates[1].Name != "minimax" {
		t.Errorf("[1] expected minimax (demoted to end), got %s", candidates[1].Name)
	}
}

// TestSelectAll_MinimaxNotDemotedForSmallToolRequest verifies that minimax is NOT demoted
// for small requests even with tools present.
func TestSelectAll_MinimaxNotDemotedForSmallToolRequest(t *testing.T) {
	e := NewEngine(Config{
		PriorityChain: []ProviderEntry{
			{Name: "minimax", Type: TypeSubscription, ModelFamily: "minimax"},
			{Name: "codex", Type: TypeSubscription, ModelFamily: "openai"},
		},
	}, newStubStatus(map[string]string{
		"minimax": "healthy",
		"codex":   "healthy",
	}))

	// 150KB body with tools - should NOT trigger demotion
	// 150*1024/4 = 38400 tokens, well under 240K limit
	bodySize := 150 * 1024

	candidates := e.SelectAll(RoutingRequest{
		Model:    "auto",
		BodySize: bodySize,
		HasTools: true,
	})

	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}

	// Small tool request should not demote minimax
	if candidates[0].Name != "minimax" {
		t.Errorf("[0] expected minimax (small tool request, no demotion), got %s", candidates[0].Name)
	}
	if candidates[1].Name != "codex" {
		t.Errorf("[1] expected codex, got %s", candidates[1].Name)
	}
}
