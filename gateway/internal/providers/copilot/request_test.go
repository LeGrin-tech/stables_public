package copilot

import (
	"encoding/json"
	"testing"
)

func TestRewriteCopilotModel(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantBody string
		wantName string
	}{
		{
			// Hotfix 2026-05-10: claude-sonnet-4.6 is now native in upstream catalog.
			// The stale alias claude-sonnet-4.6 -> claude-sonnet-4 has been removed.
			// copilot/claude-sonnet-4.6 must pass through as claude-sonnet-4.6 unchanged.
			name:     "claude-sonnet-4.6 passes through unchanged (no stale alias)",
			in:       `{"model":"copilot/claude-sonnet-4.6","messages":[]}`,
			wantName: "claude-sonnet-4.6",
		},
		{
			// claude-opus-4.5 is native in upstream catalog (verified 2026-05-10); pass through verbatim.
			name:     "claude-opus-4.5 passes through unchanged (native in catalog)",
			in:       `{"model":"copilot/claude-opus-4.5","messages":[]}`,
			wantName: "claude-opus-4.5",
		},
		{
			// claude-haiku-4.5 is native in upstream catalog (verified 2026-05-10); pass through verbatim.
			name:     "claude-haiku-4.5 passes through unchanged (native in catalog)",
			in:       `{"model":"copilot/claude-haiku-4.5","messages":[]}`,
			wantName: "claude-haiku-4.5",
		},
		{
			name:     "passes through already-valid copilot name",
			in:       `{"model":"gpt-4o","messages":[]}`,
			wantName: "gpt-4o",
		},
		{
			// gpt-5-mini is native on Copilot (verified 2026-05-07); pass through verbatim.
			name:     "passes through gpt-5-mini natively",
			in:       `{"model":"gpt-5-mini","messages":[]}`,
			wantName: "gpt-5-mini",
		},
		{
			// gpt-5.4 is native on Copilot (verified 2026-05-07); pass through verbatim.
			name:     "passes through gpt-5.4 natively",
			in:       `{"model":"gpt-5.4","messages":[]}`,
			wantName: "gpt-5.4",
		},
		{
			// copilot/ prefix stripped, gpt-5.4 passed through natively.
			name:     "strips copilot prefix and passes through gpt-5.4",
			in:       `{"model":"copilot/gpt-5.4","messages":[]}`,
			wantName: "gpt-5.4",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, got := rewriteCopilotModel([]byte(tc.in))
			if got != tc.wantName {
				t.Errorf("returned name = %q, want %q", got, tc.wantName)
			}
			var m map[string]interface{}
			if err := json.Unmarshal(out, &m); err != nil {
				t.Fatalf("output body not valid JSON: %v", err)
			}
			if m["model"] != tc.wantName {
				t.Errorf("body model = %v, want %q", m["model"], tc.wantName)
			}
		})
	}
}

func TestRewriteCopilotModel_InvalidJSON(t *testing.T) {
	out, name := rewriteCopilotModel([]byte("not json"))
	if name != "" {
		t.Errorf("expected empty name on bad JSON, got %q", name)
	}
	if string(out) != "not json" {
		t.Errorf("body should pass through unchanged on bad JSON")
	}
}

func TestRewriteMaxTokens_RemovesParallelToolCalls(t *testing.T) {
	input := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"parallel_tool_calls":true,"service_tier":"auto","store":true,"metadata":{"key":"val"}}`)
	out := rewriteMaxTokens(input)

	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}

	for _, rejected := range []string{"parallel_tool_calls", "service_tier", "store", "metadata"} {
		if _, ok := m[rejected]; ok {
			t.Errorf("field %q should have been removed but is still present", rejected)
		}
	}

	if _, ok := m["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present after rewrite but is missing")
	}
}

// TestNoStaleAliasSonnet46 verifies that the alias table does NOT contain
// the stale claude-sonnet-4.6 -> claude-sonnet-4 mapping (hotfix 2026-05-10).
func TestNoStaleAliasSonnet46(t *testing.T) {
	if alias, ok := copilotModelAliases["claude-sonnet-4.6"]; ok {
		t.Errorf("stale alias found: claude-sonnet-4.6 -> %q; must be removed so upstream receives claude-sonnet-4.6 verbatim", alias)
	}
}

// TestNoStaleAliasOpus45 verifies that the alias table does NOT contain
// the stale claude-opus-4.5 -> claude-opus-4.1 mapping (removed 2026-05-10;
// upstream catalog now includes claude-opus-4.5 natively).
func TestNoStaleAliasOpus45(t *testing.T) {
	if alias, ok := copilotModelAliases["claude-opus-4.5"]; ok {
		t.Errorf("stale alias found: claude-opus-4.5 -> %q; must be removed so upstream receives claude-opus-4.5 verbatim", alias)
	}
}

// TestNoStaleAliasHaiku45 verifies that the alias table does NOT contain
// the stale claude-haiku-4.5 -> claude-3.5-haiku mapping (removed 2026-05-10;
// upstream catalog now includes claude-haiku-4.5 natively).
func TestNoStaleAliasHaiku45(t *testing.T) {
	if alias, ok := copilotModelAliases["claude-haiku-4.5"]; ok {
		t.Errorf("stale alias found: claude-haiku-4.5 -> %q; must be removed so upstream receives claude-haiku-4.5 verbatim", alias)
	}
}

// TestNoAliasOpus46 verifies that the alias table does NOT contain
// claude-opus-4.6 -> claude-opus-4.7. Hidden model substitution is not desired;
// production/seed fallback chains must be fixed explicitly after deploy.
func TestNoAliasOpus46(t *testing.T) {
	if alias, ok := copilotModelAliases["claude-opus-4.6"]; ok {
		t.Errorf("unexpected alias: claude-opus-4.6 -> %q; hidden substitution removed — fix fallback chains explicitly", alias)
	}
}

// TestSonnet46PassthroughVerbatim verifies the full rewrite pipeline sends
// claude-sonnet-4.6 unchanged to upstream (no alias rewrite).
func TestSonnet46PassthroughVerbatim(t *testing.T) {
	body := []byte(`{"model":"copilot/claude-sonnet-4.6","messages":[{"role":"user","content":"hi"}]}`)
	out, name := rewriteCopilotModel(body)
	if name != "claude-sonnet-4.6" {
		t.Errorf("rewriteCopilotModel returned name=%q, want claude-sonnet-4.6", name)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if m["model"] != "claude-sonnet-4.6" {
		t.Errorf("body model=%v, want claude-sonnet-4.6", m["model"])
	}
}

// TestGpt54PassthroughVerbatim verifies gpt-5.4 passes through unchanged.
func TestGpt54PassthroughVerbatim(t *testing.T) {
	body := []byte(`{"model":"copilot/gpt-5.4","messages":[{"role":"user","content":"hi"}]}`)
	out, name := rewriteCopilotModel(body)
	if name != "gpt-5.4" {
		t.Errorf("rewriteCopilotModel returned name=%q, want gpt-5.4", name)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if m["model"] != "gpt-5.4" {
		t.Errorf("body model=%v, want gpt-5.4", m["model"])
	}
}

// TestOpus45PassthroughVerbatim verifies claude-opus-4.5 passes through unchanged
// (native in upstream catalog as of 2026-05-10; stale alias removed).
func TestOpus45PassthroughVerbatim(t *testing.T) {
	body := []byte(`{"model":"copilot/claude-opus-4.5","messages":[{"role":"user","content":"hi"}]}`)
	out, name := rewriteCopilotModel(body)
	if name != "claude-opus-4.5" {
		t.Errorf("rewriteCopilotModel returned name=%q, want claude-opus-4.5", name)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if m["model"] != "claude-opus-4.5" {
		t.Errorf("body model=%v, want claude-opus-4.5", m["model"])
	}
}

// TestHaiku45PassthroughVerbatim verifies claude-haiku-4.5 passes through unchanged
// (native in upstream catalog as of 2026-05-10; stale alias removed).
func TestHaiku45PassthroughVerbatim(t *testing.T) {
	body := []byte(`{"model":"copilot/claude-haiku-4.5","messages":[{"role":"user","content":"hi"}]}`)
	out, name := rewriteCopilotModel(body)
	if name != "claude-haiku-4.5" {
		t.Errorf("rewriteCopilotModel returned name=%q, want claude-haiku-4.5", name)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if m["model"] != "claude-haiku-4.5" {
		t.Errorf("body model=%v, want claude-haiku-4.5", m["model"])
	}
}

// TestGpt5NotInAliasTable verifies gpt-5 has no alias entry — it is absent from
// the upstream catalog and should not be routed or aliased.
func TestGpt5NotInAliasTable(t *testing.T) {
	if alias, ok := copilotModelAliases["gpt-5"]; ok {
		t.Errorf("unexpected alias found: gpt-5 -> %q; gpt-5 is not in upstream catalog and must not be aliased", alias)
	}
}

func TestRewriteMaxTokens_RemovesOtherRejectedFields(t *testing.T) {
	input := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"service_tier":"auto","store":true,"metadata":{"k":"v"},"reasoning_effort":"high","logit_bias":{"50256":-100},"logprobs":true,"top_logprobs":3,"user":"user-abc"}`)
	out := rewriteMaxTokens(input)

	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}

	rejected := []string{
		"service_tier", "store", "metadata",
	}
	for _, field := range rejected {
		if _, ok := m[field]; ok {
			t.Errorf("field %q should have been removed but is still present", field)
		}
	}

	// logit_bias, user, reasoning_effort, etc should be KEPT now
	kept := []string{"reasoning_effort", "logit_bias", "logprobs", "top_logprobs", "user"}
	for _, field := range kept {
		if _, ok := m[field]; !ok {
			t.Errorf("field %q should be KEPT but is missing", field)
		}
	}

	if _, ok := m["max_completion_tokens"]; !ok {
		t.Error("max_completion_tokens should be present after rewrite but is missing")
	}
}
