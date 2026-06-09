package agency

import (
	"os"
	"path/filepath"
	"testing"
)

const testProfileYAML = `
name: test-profile
description: Test profile for unit tests
system_prompt: |
  You are a test assistant with access to a mock database.
max_steps: 5
model_preference: claude-sonnet-4-20250514
tools:
  - name: get_item
    description: Get item by ID
    endpoint: http://mock:8080/items/{id}
    method: GET
  - name: search
    description: Search items
    endpoint: http://mock:8080/search
    method: POST
`

func TestProfile_Load(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test-profile.yaml"), []byte(testProfileYAML), 0644); err != nil {
		t.Fatal(err)
	}

	p, err := LoadProfile(filepath.Join(dir, "test-profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	if p.Name != "test-profile" {
		t.Errorf("expected name test-profile, got %s", p.Name)
	}
	if p.MaxSteps != 5 {
		t.Errorf("expected max_steps 5, got %d", p.MaxSteps)
	}
	if len(p.Tools) != 2 {
		t.Fatalf("expected 2 tools, got %d", len(p.Tools))
	}
	if p.Tools[0].Name != "get_item" {
		t.Errorf("expected first tool get_item, got %s", p.Tools[0].Name)
	}
}

func TestProfile_Validate_MissingName(t *testing.T) {
	p := &Profile{SystemPrompt: "sys", Tools: []ToolDef{{Name: "t", Endpoint: "http://x"}}}
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing name")
	}
}

func TestProfile_Validate_MissingSystemPrompt(t *testing.T) {
	p := &Profile{Name: "x", Tools: []ToolDef{{Name: "t", Endpoint: "http://x"}}}
	if err := p.Validate(); err == nil {
		t.Error("expected error for missing system_prompt")
	}
}

func TestProfile_Validate_NoTools(t *testing.T) {
	p := &Profile{Name: "x", SystemPrompt: "sys"}
	if err := p.Validate(); err == nil {
		t.Error("expected error for no tools")
	}
}

func TestProfile_Validate_ToolMissingEndpoint(t *testing.T) {
	p := &Profile{Name: "x", SystemPrompt: "sys", Tools: []ToolDef{{Name: "t"}}}
	if err := p.Validate(); err == nil {
		t.Error("expected error for tool missing endpoint")
	}
}

func TestProfile_ToolNames(t *testing.T) {
	p := &Profile{Tools: []ToolDef{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	names := p.ToolNames()
	if len(names) != 3 {
		t.Fatalf("expected 3 names, got %d", len(names))
	}
	if names[0] != "a" || names[1] != "b" || names[2] != "c" {
		t.Errorf("unexpected names: %v", names)
	}
}

func TestProfileStore_LoadDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test-profile.yaml"), []byte(testProfileYAML), 0644); err != nil {
		t.Fatal(err)
	}
	// Non-yaml file should be ignored
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("ignored"), 0644); err != nil {
		t.Fatal(err)
	}

	store := NewProfileStore(dir)
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}

	names := store.List()
	if len(names) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(names))
	}

	p, ok := store.Get("test-profile")
	if !ok {
		t.Fatal("test-profile not found")
	}
	if p.MaxSteps != 5 {
		t.Errorf("expected max_steps 5, got %d", p.MaxSteps)
	}
}

func TestProfileStore_GetMissing(t *testing.T) {
	store := NewProfileStore(t.TempDir())
	_, ok := store.Get("nonexistent")
	if ok {
		t.Error("expected not found")
	}
}
