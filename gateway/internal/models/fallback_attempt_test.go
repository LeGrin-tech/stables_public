package models

import "testing"

func TestFallbackAttempt_DecisionConstants(t *testing.T) {
	constants := []string{
		DecisionRetryableError,
		DecisionCompatibilityError,
		DecisionQuotaExhausted,
		DecisionRateLimited,
		DecisionTimeout,
	}
	for _, c := range constants {
		if c == "" {
			t.Errorf("decision constant should not be empty")
		}
	}
}

func TestFallbackAttempt_Struct(t *testing.T) {
	a := FallbackAttempt{
		RootRequestID:  "req_root",
		RequestID:      "req_001",
		HopSeq:         1,
		SourceProvider: "copilot",
		SourceModel:    "gpt-4o",
		TargetProvider: "openai",
		TargetModel:    "gpt-4o",
		DecisionReason: DecisionRetryableError,
		TriggerStatus:  429,
		Succeeded:      true,
	}
	if a.HopSeq != 1 {
		t.Errorf("HopSeq = %d, want 1", a.HopSeq)
	}
	if !a.Succeeded {
		t.Error("Succeeded should be true")
	}
	if a.DecisionReason != "retryable_error" {
		t.Errorf("DecisionReason = %q, want retryable_error", a.DecisionReason)
	}
}
