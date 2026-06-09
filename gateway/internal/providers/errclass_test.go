package providers

import (
	"errors"
	"testing"
)

func TestClassifyHTTPStatus_400(t *testing.T) {
	c := ClassifyHTTPStatus(400)
	if c.Class != ErrInvalidRequest {
		t.Errorf("expected invalid_request, got %s", c.Class)
	}
	if c.Retryable || c.FallbackEligible {
		t.Error("400 should not be retryable or fallback eligible")
	}
}

func TestClassifyHTTPStatus_401(t *testing.T) {
	c := ClassifyHTTPStatus(401)
	if c.Class != ErrAuthFailed {
		t.Errorf("expected auth_failed, got %s", c.Class)
	}
	if !c.FallbackEligible {
		t.Error("401 should be fallback eligible")
	}
}

func TestClassifyHTTPStatus_429(t *testing.T) {
	c := ClassifyHTTPStatus(429)
	if c.Class != ErrRateLimited {
		t.Errorf("expected rate_limited, got %s", c.Class)
	}
	if !c.Retryable || !c.FallbackEligible || !c.StreamSafeRetry {
		t.Error("429 should be retryable, fallback eligible, and stream safe retry")
	}
}

func TestClassifyHTTPStatus_500(t *testing.T) {
	c := ClassifyHTTPStatus(500)
	if c.Class != ErrUpstream5xx {
		t.Errorf("expected upstream_5xx, got %s", c.Class)
	}
	if !c.Retryable || !c.FallbackEligible {
		t.Error("500 should be retryable and fallback eligible")
	}
}

func TestClassifyHTTPStatus_502(t *testing.T) {
	c := ClassifyHTTPStatus(502)
	if c.Class != ErrUpstream5xx {
		t.Errorf("expected upstream_5xx, got %s", c.Class)
	}
}

func TestClassifyError_Timeout(t *testing.T) {
	c := ClassifyError(errors.New("context deadline exceeded"))
	if c.Class != ErrTimeout {
		t.Errorf("expected timeout, got %s", c.Class)
	}
	if !c.Retryable || !c.FallbackEligible {
		t.Error("timeout should be retryable and fallback eligible")
	}
}

func TestClassifyError_ConnectionRefused(t *testing.T) {
	c := ClassifyError(errors.New("dial tcp: connection refused"))
	if c.Class != ErrTransport {
		t.Errorf("expected transport_error, got %s", c.Class)
	}
	if !c.FallbackEligible {
		t.Error("transport errors should be fallback eligible")
	}
}

func TestClassifyError_RateLimit(t *testing.T) {
	c := ClassifyError(errors.New("upstream returned 429: rate limit exceeded"))
	if c.Class != ErrQuotaExhausted {
		t.Errorf("expected quota_exhausted, got %s", c.Class)
	}
}

// V1-derived patterns: token expiry and payment required
func TestClassifyError_TokenExpired(t *testing.T) {
	c := ClassifyError(errors.New("token expired for claude-max"))
	if c.Class != ErrAuthExpired {
		t.Errorf("expected auth_expired, got %s", c.Class)
	}
	if !c.FallbackEligible {
		t.Error("token_expired should be fallback eligible")
	}
}

func TestClassifyError_TokenExpiredUnderscore(t *testing.T) {
	c := ClassifyError(errors.New("error: token_expired"))
	if c.Class != ErrAuthExpired {
		t.Errorf("expected auth_expired, got %s", c.Class)
	}
}

func TestClassifyError_PaymentRequired(t *testing.T) {
	c := ClassifyError(errors.New("upstream error 402: payment required"))
	if c.Class != ErrQuotaExhausted {
		t.Errorf("expected quota_exhausted, got %s", c.Class)
	}
	if !c.FallbackEligible {
		t.Error("402 should be fallback eligible")
	}
}

func TestClassifyError_Nil(t *testing.T) {
	c := ClassifyError(nil)
	if c.Class != "" {
		t.Errorf("expected empty class for nil error, got %s", c.Class)
	}
}

func TestClassifyError_Unknown(t *testing.T) {
	c := ClassifyError(errors.New("something weird happened"))
	if c.Class != ErrInternal {
		t.Errorf("expected internal_provider_error, got %s", c.Class)
	}
}

func TestClassifyError_Compatibility(t *testing.T) {
	cases := []struct {
		msg string
	}{
		{"unsupported model: gpt-5"},
		{"model is not supported for this endpoint"},
		{"unsupported parameter: response_format"},
		{"missing required parameter: tools"},
		{"tool-calling conformance error: expected function"},
		{"must contain the word 'json' in prompt"},
	}
	for _, tc := range cases {
		c := ClassifyError(errors.New(tc.msg))
		if c.Class != ErrUnsupported {
			t.Errorf("msg=%q: expected unsupported_capability, got %s", tc.msg, c.Class)
		}
		if !c.FallbackEligible {
			t.Errorf("msg=%q: compatibility errors should be fallback eligible", tc.msg)
		}
	}
}

func TestIsCompatibilityError(t *testing.T) {
	if isCompatibilityError("something normal") {
		t.Error("normal error should not be compatibility")
	}
	if !isCompatibilityError("unsupported param: stream_options") {
		t.Error("unsupported param should be compatibility")
	}
}

// TestIsHardFailure verifies that auth and org-access errors are classified as hard.
func TestIsHardFailure(t *testing.T) {
	cases := []struct {
		class ErrorClass
		want  bool
	}{
		{ErrAuthFailed, true},
		{ErrAuthExpired, true},
		{ErrUpstream5xx, false},
		{ErrRateLimited, false},
		{ErrTimeout, false},
		{ErrInternal, false},
	}
	for _, tc := range cases {
		ec := ErrorClassification{Class: tc.class}
		if got := ec.IsHardFailure(); got != tc.want {
			t.Errorf("IsHardFailure(%s) = %v, want %v", tc.class, got, tc.want)
		}
	}
}

// TestIsOrgAccessBlock verifies Meridian "organization does not have access" pattern.
func TestIsOrgAccessBlock(t *testing.T) {
	cases := []struct {
		msg  string
		want bool
	}{
		{"organization does not have access to Claude", true},
		{"Your organization does not have access to this model", true},
		{"upstream error 500: {\"error\":{\"message\":\"organization does not have access to Claude\"}}", true},
		{"rate limit exceeded", false},
		{"internal server error", false},
	}
	for _, tc := range cases {
		if got := IsOrgAccessBlock(tc.msg); got != tc.want {
			t.Errorf("IsOrgAccessBlock(%q) = %v, want %v", tc.msg, got, tc.want)
		}
	}
}
