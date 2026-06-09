package routing

import "testing"

func TestResolveRouterMode(t *testing.T) {
	cases := []struct {
		model    string
		wantMode RouterMode
		wantStgy SmartStrategy
	}{
		{"auto", ModeAuto, ""},
		{"mini", ModeMini, ""},
		{"free", ModeFree, ""},
		{"smart", ModeSmart, StrategyCheapFirst},
		{"smart/advisory", ModeSmart, StrategyAdvisory},
		{"smart/cheap-first", ModeSmart, StrategyCheapFirst},
		// v1-compatible router/ prefix
		{"router/auto", ModeAuto, ""},
		{"router/mini", ModeMini, ""},
		{"router/free", ModeFree, ""},
		{"router/smart", ModeSmart, StrategyCheapFirst},
		{"router/smart/advisory", ModeSmart, StrategyAdvisory},
		// Direct models
		{"claude-3-5-sonnet-20241022", ModeDirect, ""},
		{"gpt-4o", ModeDirect, ""},
		{"gemini-2.0-flash", ModeDirect, ""},
		{"anthropic/claude-3-opus", ModeDirect, ""},
		{"", ModeDirect, ""},
	}
	for _, tc := range cases {
		mode, stgy := ResolveRouterMode(tc.model)
		if mode != tc.wantMode {
			t.Errorf("ResolveRouterMode(%q) mode = %q, want %q", tc.model, mode, tc.wantMode)
		}
		if stgy != tc.wantStgy {
			t.Errorf("ResolveRouterMode(%q) strategy = %q, want %q", tc.model, stgy, tc.wantStgy)
		}
	}
}

func TestResolveChain_Auto_WithClientChain(t *testing.T) {
	clientChain := []ChainStep{
		{Provider: "meridian", Models: []string{"claude-opus-4-6"}},
		{Provider: "copilot", Models: []string{"claude-opus-4.6"}},
	}
	got := ResolveChain(ModeAuto, clientChain)
	if len(got) != 2 {
		t.Fatalf("expected 2 steps, got %d", len(got))
	}
	if got[0].Provider != "meridian" {
		t.Errorf("step[0].Provider = %q, want meridian", got[0].Provider)
	}
}

func TestResolveChain_Auto_EmptyClientChain(t *testing.T) {
	got := ResolveChain(ModeAuto, nil)
	if len(got) != len(AutoDefaultChain) {
		t.Fatalf("expected default chain length %d, got %d", len(AutoDefaultChain), len(got))
	}
	if got[0].Provider != AutoDefaultChain[0].Provider {
		t.Errorf("first step = %q, want %q", got[0].Provider, AutoDefaultChain[0].Provider)
	}
}

// TestAutoDefaultChain_CodexModelPrefix ensures the codex step uses the
// "codex/gpt-5.5" prefix so that Codex temperature-stripping middleware
// applies correctly (provider == "codex" AND model prefix == "codex/").
func TestAutoDefaultChain_CodexModelPrefix(t *testing.T) {
	for i, step := range AutoDefaultChain {
		if step.Provider != "codex" {
			continue
		}
		for _, m := range step.Models {
			if len(m) < 6 || m[:6] != "codex/" {
				t.Errorf("AutoDefaultChain[%d] provider=codex but model %q does not start with \"codex/\"", i, m)
			}
		}
	}
}

func TestAutoDefaultChain_CopilotSonnetUsesCopilotPrefix(t *testing.T) {
	if len(AutoDefaultChain) == 0 {
		t.Fatal("AutoDefaultChain is empty")
	}
	first := AutoDefaultChain[0]
	if first.Provider != "copilot" {
		t.Fatalf("first default provider = %q, want copilot", first.Provider)
	}
	if len(first.Models) == 0 || first.Models[0] != "copilot/claude-sonnet-4.6" {
		t.Fatalf("first copilot model = %v, want [copilot/claude-sonnet-4.6]", first.Models)
	}
}

func TestAutoDefaultChain_DoesNotUseCodexForSonnetFallback(t *testing.T) {
	for _, step := range AutoDefaultChain {
		if step.Provider == "codex" {
			t.Fatalf("AutoDefaultChain must not select Codex as Claude/Sonnet fallback: %+v", AutoDefaultChain)
		}
	}
}

func TestResolveChain_Mini(t *testing.T) {
	got := ResolveChain(ModeMini, nil)
	if len(got) != len(MiniChain) {
		t.Fatalf("expected %d steps, got %d", len(MiniChain), len(got))
	}
}

func TestResolveChain_Free(t *testing.T) {
	got := ResolveChain(ModeFree, nil)
	if len(got) != len(FreeChain) {
		t.Fatalf("expected %d steps, got %d", len(FreeChain), len(got))
	}
}

func TestResolveChain_Direct_ReturnsNil(t *testing.T) {
	got := ResolveChain(ModeDirect, nil)
	if got != nil {
		t.Errorf("expected nil for direct mode, got %v", got)
	}
}

func TestModelFamily_Extended(t *testing.T) {
	cases := []struct {
		model string
		want  string
	}{
		{"claude-3-5-sonnet-20241022", "claude"},
		{"gpt-4o", "openai"},
		{"gpt-4o-mini", "openai"},
		{"o1-preview", "openai"},
		{"o3-mini", "openai"},
		{"o4-mini", "openai"},
		{"gemini-2.0-flash", "gemini"},
		{"gemini-1.5-pro", "gemini"},
		{"opencode/claude-opus-4-6", "opencode"},
		// Explicit provider/model forms normalize to canonical families
		{"anthropic/claude-3-opus", "claude"},
		{"anthropic/claude-sonnet-4.6", "claude"},
		{"openai/gpt-5.4", "openai"},
		{"minimax/minimax-m2.5", "minimax"},
		{"meta-llama/llama-3-70b", "openrouter"},
		{"auto", ""},
		{"mini", ""},
		{"free", ""},
		{"smart", ""},
		// router/ prefix also resolves to non-direct
		{"router/auto", ""},
		{"router/mini", ""},
		{"router/free", ""},
		{"", ""},
		{"some-unknown-model", ""},
	}
	for _, tc := range cases {
		got := modelFamily(tc.model)
		if got != tc.want {
			t.Errorf("modelFamily(%q) = %q, want %q", tc.model, got, tc.want)
		}
	}
}
