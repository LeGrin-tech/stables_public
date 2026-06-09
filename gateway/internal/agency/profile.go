package agency

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Profile defines an agency profile — a named set of tools and configuration.
type Profile struct {
	Name            string    `yaml:"name"`
	Description     string    `yaml:"description"`
	SystemPrompt    string    `yaml:"system_prompt"`
	MaxSteps        int       `yaml:"max_steps"`
	ModelPreference string    `yaml:"model_preference,omitempty"`
	Tools           []ToolDef `yaml:"tools"`
}

// Validate checks that required fields are present.
func (p *Profile) Validate() error {
	if p.Name == "" {
		return fmt.Errorf("profile: name is required")
	}
	if p.SystemPrompt == "" {
		return fmt.Errorf("profile %q: system_prompt is required", p.Name)
	}
	if len(p.Tools) == 0 {
		return fmt.Errorf("profile %q: at least one tool is required", p.Name)
	}
	for i, t := range p.Tools {
		if t.Name == "" {
			return fmt.Errorf("profile %q: tool[%d] name is required", p.Name, i)
		}
		if t.Endpoint == "" {
			return fmt.Errorf("profile %q: tool %q endpoint is required", p.Name, t.Name)
		}
	}
	return nil
}

// ToolNames returns the list of tool names in this profile.
func (p *Profile) ToolNames() []string {
	names := make([]string, len(p.Tools))
	for i, t := range p.Tools {
		names[i] = t.Name
	}
	return names
}

// LoadProfile reads a profile from a YAML file.
func LoadProfile(path string) (*Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	var p Profile
	if err := yaml.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("parse profile: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

// ProfileStore loads and caches profiles from a directory.
type ProfileStore struct {
	dir      string
	profiles map[string]*Profile
}

// NewProfileStore creates a store that loads profiles from the given directory.
func NewProfileStore(dir string) *ProfileStore {
	return &ProfileStore{dir: dir, profiles: make(map[string]*Profile)}
}

// Load reads all .yaml/.yml files from the profile directory.
func (s *ProfileStore) Load() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read profile dir: %w", err)
	}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := filepath.Ext(e.Name())
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		p, err := LoadProfile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			return fmt.Errorf("load %s: %w", e.Name(), err)
		}
		s.profiles[p.Name] = p
	}
	return nil
}

// Get returns a profile by name.
func (s *ProfileStore) Get(name string) (*Profile, bool) {
	p, ok := s.profiles[name]
	return p, ok
}

// List returns all profile names.
func (s *ProfileStore) List() []string {
	names := make([]string, 0, len(s.profiles))
	for n := range s.profiles {
		names = append(names, n)
	}
	return names
}
