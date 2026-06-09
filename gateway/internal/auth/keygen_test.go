package auth

import (
	"strings"
	"testing"
)

func TestGenerateAPIKey(t *testing.T) {
	key, err := GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey() error: %v", err)
	}
	if len(key) < 48 {
		t.Errorf("key length = %d, want >= 48", len(key))
	}
	if !strings.HasPrefix(key, "llmr_") {
		t.Errorf("key %q does not start with llmr_", key)
	}
}

func TestHashAPIKey(t *testing.T) {
	key := "llmr_testkey1234567890123456789012345678901234"
	h1 := HashAPIKey(key)
	h2 := HashAPIKey(key)

	if h1 != h2 {
		t.Errorf("hash not deterministic: %q != %q", h1, h2)
	}
	if len(h1) != 64 {
		t.Errorf("hash length = %d, want 64", len(h1))
	}
	// Verify hex encoding
	for _, c := range h1 {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("hash contains non-hex char: %c", c)
		}
	}
}

func TestExtractPrefix(t *testing.T) {
	key := "llmr_abcdefghijklmnop"
	prefix := ExtractPrefix(key)
	if prefix != "llmr_abc" {
		t.Errorf("prefix = %q, want %q", prefix, "llmr_abc")
	}
}

func TestKeyUniqueness(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		key, err := GenerateAPIKey()
		if err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		if seen[key] {
			t.Fatalf("duplicate key at iteration %d: %s", i, key)
		}
		seen[key] = true
	}
}
