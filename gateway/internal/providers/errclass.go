package providers

import (
	"net/http"
	"strings"
)

// ErrorClass is the classification of a provider error per PROVIDER-CONTRACTS.md.
type ErrorClass string

const (
	ErrInvalidRequest ErrorClass = "invalid_request"
	ErrAuthFailed     ErrorClass = "auth_failed"
	ErrAuthExpired    ErrorClass = "auth_expired"
	ErrQuotaExhausted ErrorClass = "quota_exhausted"
	ErrRateLimited    ErrorClass = "rate_limited"
	ErrTimeout        ErrorClass = "timeout"
	ErrTransport      ErrorClass = "transport_error"
	ErrUpstream5xx    ErrorClass = "upstream_5xx"
	ErrUnsupported    ErrorClass = "unsupported_capability"
	ErrInternal       ErrorClass = "internal_provider_error"
)

// ErrorClassification holds the error class and its retry/fallback properties.
type ErrorClassification struct {
	Class            ErrorClass `json:"class"`
	Retryable        bool       `json:"retryable"`
	FallbackEligible bool       `json:"fallback_eligible"`
	StreamSafeRetry  bool       `json:"stream_safe_retry"`
}

// ClassifyHTTPStatus classifies an HTTP status code into an error classification.
func ClassifyHTTPStatus(statusCode int) ErrorClassification {
	switch {
	case statusCode == http.StatusBadRequest:
		return ErrorClassification{Class: ErrInvalidRequest}
	case statusCode == http.StatusUnauthorized:
		return ErrorClassification{Class: ErrAuthFailed, FallbackEligible: true}
	case statusCode == http.StatusForbidden:
		return ErrorClassification{Class: ErrAuthExpired, FallbackEligible: true}
	case statusCode == http.StatusTooManyRequests:
		return ErrorClassification{Class: ErrRateLimited, Retryable: true, FallbackEligible: true, StreamSafeRetry: true}
	case statusCode >= 500 && statusCode < 600:
		return ErrorClassification{Class: ErrUpstream5xx, Retryable: true, FallbackEligible: true, StreamSafeRetry: true}
	default:
		return ErrorClassification{Class: ErrInternal}
	}
}

// isCompatibilityError checks for provider compatibility errors (v1 parity: classifyProviderError).
func isCompatibilityError(msg string) bool {
	patterns := []string{
		"unsupported model",
		"model is not supported",
		"unsupported parameter",
		"unsupported param",
		"must contain the word 'json'",
		"json_object",
		"missing required parameter",
		"required parameter",
		"tool-calling conformance error",
	}
	for _, p := range patterns {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

// IsHardFailure returns true for error classes that indicate a persistent provider-level
// failure that will not self-heal within the circuit breaker recovery window.
// Hard failures bypass the threshold counter and immediately open the circuit.
//
// Auth failures (401/403) and org-access blocks are hard: they require operator
// intervention (key rotation, org provisioning) and will fail every subsequent
// request until fixed. Routing more users to a hard-failed provider wastes quota
// and degrades latency for all concurrent users.
func (ec ErrorClassification) IsHardFailure() bool {
	return ec.Class == ErrAuthFailed || ec.Class == ErrAuthExpired
}

// IsOrgAccessBlock returns true if the error message matches the Meridian/Anthropic
// "organization does not have access" pattern. This is a hard provider-level block
// that affects all users sharing the provider account, not just the current request.
func IsOrgAccessBlock(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "organization does not have access") ||
		strings.Contains(lower, "org does not have access")
}

// ClassifyError classifies an error message into an error classification.
// Used when only the error string is available (e.g. connection failures).
func ClassifyError(err error) ErrorClassification {
	if err == nil {
		return ErrorClassification{}
	}
	msg := strings.ToLower(err.Error())

	switch {
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded"):
		return ErrorClassification{Class: ErrTimeout, Retryable: true, FallbackEligible: true, StreamSafeRetry: true}
	case strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host") || strings.Contains(msg, "unreachable"):
		return ErrorClassification{Class: ErrTransport, FallbackEligible: true}
	case strings.Contains(msg, "429") || strings.Contains(msg, "rate limit") || strings.Contains(msg, "quota"):
		return ErrorClassification{Class: ErrQuotaExhausted, Retryable: true, FallbackEligible: true, StreamSafeRetry: true}
	case strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
		return ErrorClassification{Class: ErrAuthFailed, FallbackEligible: true}
	case strings.Contains(msg, "403") || strings.Contains(msg, "forbidden") || strings.Contains(msg, "token expired") || strings.Contains(msg, "token_expired"):
		return ErrorClassification{Class: ErrAuthExpired, FallbackEligible: true}
	case strings.Contains(msg, "402") || strings.Contains(msg, "payment required"):
		return ErrorClassification{Class: ErrQuotaExhausted, FallbackEligible: true}
	case strings.Contains(msg, "500") || strings.Contains(msg, "502") || strings.Contains(msg, "503") || strings.Contains(msg, "5xx"):
		return ErrorClassification{Class: ErrUpstream5xx, Retryable: true, FallbackEligible: true, StreamSafeRetry: true}
	case isCompatibilityError(msg):
		return ErrorClassification{Class: ErrUnsupported, FallbackEligible: true}
	default:
		return ErrorClassification{Class: ErrInternal}
	}
}
