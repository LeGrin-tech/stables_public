package trace

import (
	"testing"
)

func TestBuildPromptShape_BasicChat(t *testing.T) {
	body := []byte(`{"messages":[
		{"role":"system","content":"You are helpful."},
		{"role":"user","content":"Hello"},
		{"role":"assistant","content":"Hi!"},
		{"role":"user","content":"How are you?"}
	]}`)

	shape := BuildPromptShape(body)
	if shape == nil {
		t.Fatal("expected non-nil shape")
	}
	if shape.MessageCount != 4 {
		t.Errorf("MessageCount = %d, want 4", shape.MessageCount)
	}
	if shape.RoleCounts["system"] != 1 {
		t.Errorf("system count = %d, want 1", shape.RoleCounts["system"])
	}
	if shape.RoleCounts["user"] != 2 {
		t.Errorf("user count = %d, want 2", shape.RoleCounts["user"])
	}
	if !shape.HasSystem {
		t.Error("HasSystem should be true")
	}
	if shape.LastUserHash == "" {
		t.Error("LastUserHash should not be empty")
	}
}

func TestBuildPromptShape_WithToolCalls(t *testing.T) {
	body := []byte(`{"messages":[
		{"role":"user","content":"Search for X"},
		{"role":"assistant","content":"","tool_calls":[{"id":"1","type":"function","function":{"name":"search"}}]}
	]}`)

	shape := BuildPromptShape(body)
	if shape == nil {
		t.Fatal("expected non-nil shape")
	}
	if shape.ToolCallCount != 1 {
		t.Errorf("ToolCallCount = %d, want 1", shape.ToolCallCount)
	}
}

func TestBuildPromptShape_ContentParts(t *testing.T) {
	body := []byte(`{"messages":[
		{"role":"user","content":[{"type":"text","text":"Hello"},{"type":"image_url","image_url":{"url":"data:..."}}]}
	]}`)

	shape := BuildPromptShape(body)
	if shape == nil {
		t.Fatal("expected non-nil shape")
	}
	if shape.TextCharCount != 5 {
		t.Errorf("TextCharCount = %d, want 5", shape.TextCharCount)
	}
}

func TestBuildPromptShape_InvalidBody(t *testing.T) {
	shape := BuildPromptShape([]byte(`not json`))
	if shape != nil {
		t.Error("expected nil for invalid body")
	}
}

func TestBuildPromptShape_NoMessages(t *testing.T) {
	shape := BuildPromptShape([]byte(`{"model":"gpt-4"}`))
	if shape != nil {
		t.Error("expected nil for no messages")
	}
}

func TestEnabled_Default(t *testing.T) {
	// Without env var set, should be false
	if Enabled() {
		t.Error("expected Enabled() = false by default")
	}
}
