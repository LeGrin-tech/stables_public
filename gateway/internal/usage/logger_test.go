package usage

import (
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestIsPaidProvider_API(t *testing.T) {
	cases := []struct {
		provider string
		expected bool
	}{
		{"openai", true},
		{"openai-api", true},
		{"anthropic", true},
	}
	for _, tc := range cases {
		if got := IsPaidProvider(tc.provider); got != tc.expected {
			t.Errorf("IsPaidProvider(%q) = %v, want %v", tc.provider, got, tc.expected)
		}
	}
}

func TestIsPaidProvider_Subscription(t *testing.T) {
	cases := []string{"claude-max", "openai-pro", "copilot", "custom-sub"}
	for _, p := range cases {
		if IsPaidProvider(p) {
			t.Errorf("IsPaidProvider(%q) = true, want false (subscription)", p)
		}
	}
}

func TestLoggerNilStore_DoesNotPanic(t *testing.T) {
	// Logger with nil store should not panic on construction or Log call
	// (it will panic on drain when trying to insert, but Log itself should be safe)
	l := &Logger{
		ch: make(chan *models.UsageLog, 8),
	}
	entry := &models.UsageLog{ModelRequested: "gpt-4o"}
	l.Log(entry)
	// Verify entry was buffered
	select {
	case got := <-l.ch:
		if got.ModelRequested != "gpt-4o" {
			t.Errorf("expected model gpt-4o, got %s", got.ModelRequested)
		}
	default:
		t.Error("expected entry in channel")
	}
}

func TestLoggerDropsWhenFull(t *testing.T) {
	l := &Logger{
		ch: make(chan *models.UsageLog, 1), // tiny buffer
	}
	// First log should succeed
	l.Log(&models.UsageLog{ModelRequested: "first"})
	// Second log should be silently dropped (buffer full)
	l.Log(&models.UsageLog{ModelRequested: "second"})

	got := <-l.ch
	if got.ModelRequested != "first" {
		t.Errorf("expected first entry, got %s", got.ModelRequested)
	}

	// Channel should be empty now (second was dropped)
	select {
	case extra := <-l.ch:
		t.Errorf("expected empty channel, got %s", extra.ModelRequested)
	default:
		// correct — dropped
	}
}
