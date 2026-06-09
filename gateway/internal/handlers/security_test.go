package handlers

import (
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/auth"
)

// Test: API keys are masked in log output
func TestSecurity_APIKeyMasked(t *testing.T) {
	key := "llmr_abc123def456ghi789"
	masked := auth.MaskAPIKey(key)

	if strings.Contains(masked, "abc123def456") {
		t.Errorf("masked key still contains sensitive data: %s", masked)
	}
	if !strings.HasPrefix(masked, "llmr_") {
		t.Errorf("masked key should start with llmr_, got %s", masked)
	}
	if !strings.Contains(masked, "***") {
		t.Errorf("masked key should contain ***, got %s", masked)
	}
}

func TestSecurity_APIKeyMasked_Short(t *testing.T) {
	key := "llmr_ab"
	masked := auth.MaskAPIKey(key)
	// Short keys should still be masked
	if masked == key {
		t.Error("short key should still be masked")
	}
}

func TestSecurity_APIKeyMasked_Empty(t *testing.T) {
	masked := auth.MaskAPIKey("")
	if masked != "" {
		t.Errorf("empty key should return empty, got %s", masked)
	}
}
