package models

import "time"

// FallbackAttempt records a single hop in a fallback chain.
type FallbackAttempt struct {
	ID               int64     `json:"id"`
	RootRequestID    string    `json:"root_request_id"`
	RequestID        string    `json:"request_id"`
	HopSeq           int       `json:"hop_seq"`
	SourceProvider   string    `json:"source_provider,omitempty"`
	SourceModel      string    `json:"source_model,omitempty"`
	TargetProvider   string    `json:"target_provider"`
	TargetModel      string    `json:"target_model"`
	DecisionReason   string    `json:"decision_reason,omitempty"`
	TriggerErrorType string    `json:"trigger_error_type,omitempty"`
	TriggerStatus    int       `json:"trigger_status,omitempty"`
	LatencyMs        int       `json:"latency_ms"`
	Succeeded        bool      `json:"succeeded"`
	CreatedAt        time.Time `json:"created_at"`
}

// Decision reason constants — why a fallback was triggered.
const (
	DecisionRetryableError       = "retryable_error"
	DecisionCompatibilityError   = "compatibility_error"
	DecisionSemanticSubstitution = "semantic_substitution"
	DecisionQuotaExhausted       = "quota_exhausted"
	DecisionRateLimited          = "rate_limited"
	DecisionTimeout              = "timeout"
)
