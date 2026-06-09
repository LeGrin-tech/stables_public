package routing

import (
	"encoding/json"
	"testing"
)

func TestCheapFirstEligibility_SimpleEligible(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if !e.Eligible {
		t.Errorf("expected eligible, got reasons: %v", e.Reasons)
	}
	if e.MessageCount != 1 {
		t.Errorf("message count = %d, want 1", e.MessageCount)
	}
}

func TestCheapFirstEligibility_StreamingBlocks(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	e := AssessCheapFirstEligibility([]byte(body), true)
	if e.Eligible {
		t.Error("streaming should block cheap-first")
	}
	if len(e.Reasons) == 0 || e.Reasons[0] != "streaming_requested" {
		t.Errorf("expected streaming_requested reason, got %v", e.Reasons)
	}
}

func TestCheapFirstEligibility_StreamFieldBlocks(t *testing.T) {
	body := `{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if e.Eligible {
		t.Error("stream:true in body should block cheap-first")
	}
}

func TestCheapFirstEligibility_ToolsBlock(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"test"}}]}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if e.Eligible {
		t.Error("tools should block cheap-first")
	}
	found := false
	for _, r := range e.Reasons {
		if r == "tools_present" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected tools_present reason, got %v", e.Reasons)
	}
}

func TestCheapFirstEligibility_ToolChoiceBlocks(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tool_choice":"auto"}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if e.Eligible {
		t.Error("tool_choice should block cheap-first")
	}
}

func TestCheapFirstEligibility_ToolChoiceNoneAllowed(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"tool_choice":"none"}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if !e.Eligible {
		t.Errorf("tool_choice=none should not block, got reasons: %v", e.Reasons)
	}
}

func TestCheapFirstEligibility_TooManyMessages(t *testing.T) {
	msgs := make([]map[string]string, 11)
	for i := range msgs {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		msgs[i] = map[string]string{"role": role, "content": "m"}
	}
	data, _ := json.Marshal(map[string]interface{}{"model": "gpt-4o", "messages": msgs})
	e := AssessCheapFirstEligibility(data, false)
	if e.Eligible {
		t.Error("11 messages should block cheap-first")
	}
}

func TestCheapFirstEligibility_TooManyUserTurns(t *testing.T) {
	msgs := []map[string]string{
		{"role": "user", "content": "a"},
		{"role": "assistant", "content": "b"},
		{"role": "user", "content": "c"},
		{"role": "assistant", "content": "d"},
		{"role": "user", "content": "e"},
		{"role": "assistant", "content": "f"},
		{"role": "user", "content": "g"},
		{"role": "assistant", "content": "h"},
		{"role": "user", "content": "i"},
		{"role": "assistant", "content": "j"},
		// This is 10 messages, 5 user turns — should be OK
	}
	data, _ := json.Marshal(map[string]interface{}{"model": "gpt-4o", "messages": msgs})
	e := AssessCheapFirstEligibility(data, false)
	if !e.Eligible {
		t.Errorf("5 user turns in 10 messages should be eligible, got reasons: %v", e.Reasons)
	}

	// Now 6 user turns — should block
	msgs = append(msgs, map[string]string{"role": "user", "content": "k"})
	data, _ = json.Marshal(map[string]interface{}{"model": "gpt-4o", "messages": msgs})
	e = AssessCheapFirstEligibility(data, false)
	// 11 messages + 6 user turns — both block
	if e.Eligible {
		t.Error("6 user turns should block cheap-first")
	}
}

func TestCheapFirstEligibility_LongPrompt(t *testing.T) {
	longText := make([]byte, 10001)
	for i := range longText {
		longText[i] = 'a'
	}
	data, _ := json.Marshal(map[string]interface{}{
		"model":    "gpt-4o",
		"messages": []map[string]string{{"role": "user", "content": string(longText)}},
	})
	e := AssessCheapFirstEligibility(data, false)
	if e.Eligible {
		t.Error("long prompt should block cheap-first")
	}
}

func TestCheapFirstEligibility_LargeMaxTokens(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"max_tokens":2500}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if e.Eligible {
		t.Error("max_tokens=2500 should block cheap-first")
	}
}

func TestCheapFirstEligibility_NonTextContent(t *testing.T) {
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:..."}}]}]}`
	e := AssessCheapFirstEligibility([]byte(body), false)
	if e.Eligible {
		t.Error("non-text content should block cheap-first")
	}
}

func TestBuildCheapFirstChain_Eligible(t *testing.T) {
	baseline := []ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
		{Provider: "codex", Models: []string{"gpt-5.4"}},
	}
	chain := BuildCheapFirstChain(true, baseline)
	if len(chain) != 3 {
		t.Fatalf("chain length = %d, want 3", len(chain))
	}
	if chain[0].Provider != CheapFirstModel.Provider || chain[0].Models[0] != CheapFirstModel.Models[0] {
		t.Errorf("first step should be cheap model, got %v", chain[0])
	}
	if chain[1].Provider != "copilot" {
		t.Errorf("second step should be baseline first, got %v", chain[1])
	}
}

func TestBuildCheapFirstChain_NotEligible(t *testing.T) {
	baseline := []ChainStep{
		{Provider: "copilot", Models: []string{"claude-sonnet-4.6"}},
	}
	chain := BuildCheapFirstChain(false, baseline)
	if len(chain) != 1 {
		t.Fatalf("chain length = %d, want 1 (baseline only)", len(chain))
	}
	if chain[0].Provider != "copilot" {
		t.Errorf("should return baseline directly, got %v", chain[0])
	}
}

func TestBuildCheapFirstChain_EmptyBaseline(t *testing.T) {
	chain := BuildCheapFirstChain(true, nil)
	if len(chain) != 0 {
		t.Errorf("empty baseline should return empty chain, got %d", len(chain))
	}
}

func TestBuildCheapFirstChain_DeduplicatesCheapModel(t *testing.T) {
	// If baseline already contains the cheap model, it should be deduped
	baseline := []ChainStep{
		{Provider: "copilot", Models: []string{"gpt-5-mini"}}, // same as CheapFirstModel
		{Provider: "codex", Models: []string{"gpt-5.4"}},
	}
	chain := BuildCheapFirstChain(true, baseline)
	// Should be [copilot/gpt-5-mini, codex/gpt-5.4] — the duplicate removed
	if len(chain) != 2 {
		t.Fatalf("chain length = %d, want 2 (deduped)", len(chain))
	}
	if chain[0].Provider != "copilot" || chain[0].Models[0] != "gpt-5-mini" {
		t.Errorf("first step should be cheap model, got %v", chain[0])
	}
	if chain[1].Provider != "codex" {
		t.Errorf("second step should be codex, got %v", chain[1])
	}
}

func TestDedupeChain_NoDuplicates(t *testing.T) {
	chain := []ChainStep{
		{Provider: "a", Models: []string{"m1"}},
		{Provider: "b", Models: []string{"m2"}},
	}
	result := DedupeChain(chain)
	if len(result) != 2 {
		t.Errorf("expected 2, got %d", len(result))
	}
}

func TestDedupeChain_RemovesDuplicates(t *testing.T) {
	chain := []ChainStep{
		{Provider: "a", Models: []string{"m1"}},
		{Provider: "b", Models: []string{"m2"}},
		{Provider: "a", Models: []string{"m1"}}, // duplicate
	}
	result := DedupeChain(chain)
	if len(result) != 2 {
		t.Errorf("expected 2 after dedup, got %d", len(result))
	}
}

func TestDedupeChain_SkipsEmptyModels(t *testing.T) {
	chain := []ChainStep{
		{Provider: "a", Models: []string{}},
		{Provider: "b", Models: []string{"m1"}},
	}
	result := DedupeChain(chain)
	if len(result) != 1 {
		t.Errorf("expected 1 (empty models skipped), got %d", len(result))
	}
}
