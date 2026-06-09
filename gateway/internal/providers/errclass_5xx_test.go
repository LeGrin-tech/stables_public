package providers

import (
	"testing"
)

func TestClassifyError_5xx(t *testing.T) {
	err500 := &errorString{"upstream error 500: {\"error\": \"internal error\"}"}
	ec := ClassifyError(err500)
	if ec.Class != ErrUpstream5xx {
		t.Errorf("expected ErrUpstream5xx, got %v", ec.Class)
	}
	if !ec.FallbackEligible {
		t.Error("expected FallbackEligible to be true")
	}
	if !ec.Retryable {
		t.Error("expected Retryable to be true")
	}
}

type errorString struct {
	s string
}

func (e *errorString) Error() string {
	return e.s
}
