package providers

import (
	"context"
	"testing"
)

// stubProvider implements SubProvider for testing.
type stubProvider struct {
	name string
}

func (s *stubProvider) Name() string                                            { return s.name }
func (s *stubProvider) IsPaid() bool                                            { return false }
func (s *stubProvider) Health(context.Context) HealthStatus                     { return HealthStatus{Status: "healthy"} }
func (s *stubProvider) Execute(context.Context, []byte) (*ProxyResponse, error) { return nil, nil }
func (s *stubProvider) ExecuteStream(context.Context, []byte) (*ProxyStreamResponse, error) {
	return nil, nil
}

func TestRegistry_RegisterAndGet(t *testing.T) {
	r := NewRegistry()
	p := &stubProvider{name: "test-provider"}
	r.Register(p)

	got := r.Get("test-provider")
	if got == nil {
		t.Fatal("expected provider, got nil")
	}
	if got.Name() != "test-provider" {
		t.Errorf("expected name test-provider, got %s", got.Name())
	}
}

func TestRegistry_GetMissing(t *testing.T) {
	r := NewRegistry()
	if got := r.Get("nonexistent"); got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestRegistry_All(t *testing.T) {
	r := NewRegistry()
	r.Register(&stubProvider{name: "a"})
	r.Register(&stubProvider{name: "b"})

	all := r.All()
	if len(all) != 2 {
		t.Errorf("expected 2 providers, got %d", len(all))
	}
}

func TestRegistry_All_DeterministicOrder(t *testing.T) {
	r := NewRegistry()
	// Register in non-alphabetical order to detect map randomness
	r.Register(&stubProvider{name: "copilot"})
	r.Register(&stubProvider{name: "claude-max"})
	r.Register(&stubProvider{name: "anthropic"})
	r.Register(&stubProvider{name: "openai-pro-1"})

	// Call All() multiple times — order must be consistent and sorted
	for i := 0; i < 20; i++ {
		all := r.All()
		if len(all) != 4 {
			t.Fatalf("iteration %d: expected 4 providers, got %d", i, len(all))
		}
		expected := []string{"anthropic", "claude-max", "copilot", "openai-pro-1"}
		for j, p := range all {
			if p.Name() != expected[j] {
				t.Errorf("iteration %d, index %d: expected %s, got %s", i, j, expected[j], p.Name())
			}
		}
	}
}

func TestStubProvider_IsPaid(t *testing.T) {
	p := &stubProvider{name: "sub"}
	if p.IsPaid() {
		t.Error("subscription provider should not be paid")
	}
}
