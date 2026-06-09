package models

import "testing"

func TestDeriveBillingMode(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"claude-max", BillingModeMeridianSubscription},
		{"anthropic", BillingModeMeridianSubscription},
		{"meridian", BillingModeMeridianSubscription},
		{"codex", BillingModeCodexSubscription},
		{"copilot", BillingModeCopilotSubscription},
		{"openai", BillingModeOpenAIAPI},
		{"google", BillingModeGoogleAPI},
		{"gemini", BillingModeGoogleAPI},
		{"openrouter", BillingModeOpenRouterAPI},
		{"bedrock", BillingModeBedrockAPI},
		{"opencode", BillingModeOpenCodeSubscription},
		{"openai-api", BillingModeOpenAIAPI},
		{"unknown-provider", BillingModeUnknown},
		{"", BillingModeUnknown},
	}
	for _, tc := range cases {
		got := DeriveBillingMode(tc.provider)
		if got != tc.want {
			t.Errorf("DeriveBillingMode(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestDeriveObservabilityConfidence(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"openai", ObsConfidenceReliable},
		{"google", ObsConfidenceReliable},
		{"gemini", ObsConfidenceReliable},
		{"openrouter", ObsConfidenceReliable},
		{"bedrock", ObsConfidenceReliable},
		{"copilot", ObsConfidenceApproximate},
		{"claude-max", ObsConfidenceApproximate},
		{"anthropic", ObsConfidenceApproximate},
		{"meridian", ObsConfidenceApproximate},
		{"codex", ObsConfidenceUnsupported},
		{"opencode", ObsConfidenceApproximate},
		{"openai-api", ObsConfidenceReliable},
		{"unknown", ObsConfidenceUnknown},
		{"", ObsConfidenceUnknown},
	}
	for _, tc := range cases {
		got := DeriveObservabilityConfidence(tc.provider)
		if got != tc.want {
			t.Errorf("DeriveObservabilityConfidence(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestDeriveCostTruthSource(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"openai", CostTruthLocalEstimate},
		{"google", CostTruthLocalEstimate},
		{"gemini", CostTruthLocalEstimate},
		{"openrouter", CostTruthLocalEstimate},
		{"bedrock", CostTruthLocalEstimate},
		{"copilot", CostTruthPolicy},
		{"claude-max", CostTruthPolicy},
		{"anthropic", CostTruthPolicy},
		{"meridian", CostTruthPolicy},
		{"codex", CostTruthNone},
		{"opencode", CostTruthPolicy},
		{"openai-api", CostTruthLocalEstimate},
		{"unknown", CostTruthNone},
		{"", CostTruthNone},
	}
	for _, tc := range cases {
		got := DeriveCostTruthSource(tc.provider)
		if got != tc.want {
			t.Errorf("DeriveCostTruthSource(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestDeriveAuthSource(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"claude-max", AuthSourceSubscriptionToken},
		{"copilot", AuthSourceSubscriptionToken},
		{"codex", AuthSourceSubscriptionToken},
		{"opencode", AuthSourceSubscriptionToken},
		{"openai", AuthSourceAPIKey},
		{"openai-api", AuthSourceAPIKey},
		{"anthropic", AuthSourceAPIKey},
		{"google", AuthSourceAPIKey},
		{"gemini", AuthSourceAPIKey},
		{"openrouter", AuthSourceAPIKey},
		{"bedrock", AuthSourceAWSCredentials},
		{"unknown", AuthSourceUnknown},
		{"", AuthSourceUnknown},
	}
	for _, tc := range cases {
		got := DeriveAuthSource(tc.provider)
		if got != tc.want {
			t.Errorf("DeriveAuthSource(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}

func TestDetectCopilotInitiator(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		body     string
		want     string
	}{
		{"non-copilot returns empty", "openai", `{"messages":[{"role":"user","content":"hi"}]}`, ""},
		{"user message = premium", "copilot", `{"messages":[{"role":"system","content":"sys"},{"role":"user","content":"hi"}]}`, CopilotInitiatorUser},
		{"assistant message = free", "copilot", `{"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"ok"}]}`, CopilotInitiatorAgent},
		{"tool message = free", "copilot", `{"messages":[{"role":"user","content":"hi"},{"role":"tool","content":"result"}]}`, CopilotInitiatorAgent},
		{"empty messages = premium default", "copilot", `{"messages":[]}`, CopilotInitiatorUser},
		{"invalid json = premium default", "copilot", `not json`, CopilotInitiatorUser},
		{"system only = premium", "copilot", `{"messages":[{"role":"system","content":"sys"}]}`, CopilotInitiatorUser},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectCopilotInitiator(tc.provider, []byte(tc.body))
			if got != tc.want {
				t.Errorf("DetectCopilotInitiator(%q, ...) = %q, want %q", tc.provider, got, tc.want)
			}
		})
	}
}

func TestDeriveUpstreamHost(t *testing.T) {
	cases := []struct {
		provider string
		want     string
	}{
		{"claude-max", "api.anthropic.com"},
		{"copilot", "api.individual.githubcopilot.com"},
		{"codex", "codex-backend"},
		{"opencode", "opencode.ai"},
		{"openai", "api.openai.com"},
		{"openai-api", "api.openai.com"},
		{"anthropic", "api.anthropic.com"},
		{"google", "generativelanguage.googleapis.com"},
		{"gemini", "generativelanguage.googleapis.com"},
		{"openrouter", "openrouter.ai"},
		{"bedrock", "bedrock-runtime.us-east-1.amazonaws.com"},
		{"unknown", ""},
		{"", ""},
	}
	for _, tc := range cases {
		got := DeriveUpstreamHost(tc.provider)
		if got != tc.want {
			t.Errorf("DeriveUpstreamHost(%q) = %q, want %q", tc.provider, got, tc.want)
		}
	}
}
