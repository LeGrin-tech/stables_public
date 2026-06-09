package handlers

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// mockFallbackRecorder captures Insert calls for testing.
type mockFallbackRecorder struct {
	calls []models.FallbackAttempt
}

func (m *mockFallbackRecorder) Insert(a *models.FallbackAttempt) error {
	m.calls = append(m.calls, *a)
	return nil
}

func TestRecordFallbackAttempt_NilFallbacks(t *testing.T) {
	// Handler with nil fallbacks should not panic
	h := &LLMHandler{}
	h.recordFallbackAttempt("req-123", "openai", "gpt-4o", 1, time.Now(), []string{"anthropic", "openai"})
	// Nil-safe: function returns early without panic
}

func TestRecordFallbackAttempt_WithFallbacks(t *testing.T) {
	rec := &mockFallbackRecorder{}
	h := &LLMHandler{}
	h.fallbacks = rec

	start := time.Now()
	h.recordFallbackAttempt("req-456", "openai", "gpt-4o", 1, start, []string{"anthropic", "openai"})

	if len(rec.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(rec.calls))
	}
	call := rec.calls[0]
	if call.RootRequestID != "req-456" {
		t.Errorf("RootRequestID = %q, want req-456", call.RootRequestID)
	}
	if call.TargetProvider != "openai" {
		t.Errorf("TargetProvider = %q, want openai", call.TargetProvider)
	}
	if call.TargetModel != "gpt-4o" {
		t.Errorf("TargetModel = %q, want gpt-4o", call.TargetModel)
	}
	if call.DecisionReason != models.DecisionRetryableError {
		t.Errorf("DecisionReason = %q, want %q", call.DecisionReason, models.DecisionRetryableError)
	}
	if call.HopSeq != 2 { // hopIndex+1
		t.Errorf("HopSeq = %d, want 2", call.HopSeq)
	}
	if call.SourceProvider != "anthropic" {
		t.Errorf("SourceProvider = %q, want anthropic", call.SourceProvider)
	}
	if call.Succeeded != false {
		t.Errorf("Succeeded = %v, want false", call.Succeeded)
	}
	if call.LatencyMs < 0 {
		t.Errorf("LatencyMs = %d, want non-negative", call.LatencyMs)
	}
}

func TestRecordFallbackAttempt_MiniMaxAfterClaudeIsSemanticSubstitution(t *testing.T) {
	rec := &mockFallbackRecorder{}
	h := &LLMHandler{fallbacks: rec}

	h.recordFallbackAttempt("req-semantic", "minimax", "minimax/minimax-m2.5", 2, time.Now(), []string{"copilot", "codex", "minimax"})

	if len(rec.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(rec.calls))
	}
	if rec.calls[0].DecisionReason != models.DecisionSemanticSubstitution {
		t.Fatalf("DecisionReason = %q, want %q", rec.calls[0].DecisionReason, models.DecisionSemanticSubstitution)
	}
}

func TestRecordFallbackAttempt_HopIndexZero(t *testing.T) {
	rec := &mockFallbackRecorder{}
	h := &LLMHandler{}
	h.fallbacks = rec

	h.recordFallbackAttempt("req-789", "openai", "gpt-4o", 0, time.Now(), []string{"anthropic", "openai"})

	if len(rec.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(rec.calls))
	}
	if rec.calls[0].SourceProvider != "" {
		t.Errorf("SourceProvider = %q, want empty for hopIndex=0", rec.calls[0].SourceProvider)
	}
}

func TestRecordFallbackAttempt_HopIndexBeyondChain(t *testing.T) {
	rec := &mockFallbackRecorder{}
	h := &LLMHandler{}
	h.fallbacks = rec

	// hopIndex=5 but chain only has 2 elements
	h.recordFallbackAttempt("req-abc", "openai", "gpt-4o", 5, time.Now(), []string{"anthropic", "openai"})

	if len(rec.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(rec.calls))
	}
	if rec.calls[0].SourceProvider != "" {
		t.Errorf("SourceProvider = %q, want empty for hopIndex beyond chain", rec.calls[0].SourceProvider)
	}
}

func TestRecordFallbackAttempt_HopIndexAtChainLength(t *testing.T) {
	rec := &mockFallbackRecorder{}
	h := &LLMHandler{}
	h.fallbacks = rec

	// hopIndex=2, chain length=2, so hopIndex is valid (2 <= 2)
	h.recordFallbackAttempt("req-def", "openai", "gpt-4o", 2, time.Now(), []string{"anthropic", "openai"})

	if len(rec.calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(rec.calls))
	}
	// hopIndex-1 = 1, so SourceProvider = chain[1] = "openai"
	if rec.calls[0].SourceProvider != "openai" {
		t.Errorf("SourceProvider = %q, want openai", rec.calls[0].SourceProvider)
	}
}

func TestSetFallbackHeaders_ChainLengthTwo(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	h.setFallbackHeaders(w, []string{"anthropic", "openai"})

	if v := w.Header().Get("X-Fallback-Chain"); v != "anthropic,openai" {
		t.Errorf("X-Fallback-Chain = %q, want anthropic,openai", v)
	}
}

func TestSetFallbackHeaders_ChainLengthThree(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	h.setFallbackHeaders(w, []string{"anthropic", "openai", "gemini"})

	if v := w.Header().Get("X-Fallback-Chain"); v != "anthropic,openai,gemini" {
		t.Errorf("X-Fallback-Chain = %q, want anthropic,openai,gemini", v)
	}
}

func TestSetFallbackHeaders_SingleElementChain(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	h.setFallbackHeaders(w, []string{"openai"})

	if v := w.Header().Get("X-Fallback-Chain"); v != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty for single-element chain", v)
	}
}

func TestSetFallbackHeaders_EmptyChain(t *testing.T) {
	h := &LLMHandler{}
	w := httptest.NewRecorder()
	h.setFallbackHeaders(w, []string{})

	if v := w.Header().Get("X-Fallback-Chain"); v != "" {
		t.Errorf("X-Fallback-Chain = %q, want empty for empty chain", v)
	}
}
