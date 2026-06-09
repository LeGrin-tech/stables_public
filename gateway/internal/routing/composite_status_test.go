package routing

import (
	"testing"
	"time"
)

func TestCompositeStatus_HealthyAndQuotaOk(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "healthy"})
	q := NewQuotaTracker(5 * time.Hour)
	c := NewCompositeStatus(h, q)

	if s := c.ProviderStatus("p1"); s != "healthy" {
		t.Errorf("expected healthy, got %s", s)
	}
}

func TestCompositeStatus_HealthyButQuotaExhausted(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "healthy"})
	q := NewQuotaTracker(5 * time.Hour)
	q.MarkExhausted("p1", "429")
	c := NewCompositeStatus(h, q)

	if s := c.ProviderStatus("p1"); s != "quota_exhausted" {
		t.Errorf("expected quota_exhausted, got %s", s)
	}
}

func TestCompositeStatus_HealthErrorTakesPriority(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "error"})
	q := NewQuotaTracker(5 * time.Hour)
	c := NewCompositeStatus(h, q)

	// Health error should take priority even if quota is fine
	if s := c.ProviderStatus("p1"); s != "error" {
		t.Errorf("expected error, got %s", s)
	}
}

func TestCompositeStatus_NilQuota(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "healthy"})
	c := NewCompositeStatus(h, nil)

	if s := c.ProviderStatus("p1"); s != "healthy" {
		t.Errorf("expected healthy with nil quota, got %s", s)
	}
}

func TestCompositeStatus_DisabledOverridesAll(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "healthy"})
	q := NewQuotaTracker(5 * time.Hour)
	d := NewDisabledSet()
	d.Disable("p1")
	c := NewCompositeStatus(h, q, d)

	if s := c.ProviderStatus("p1"); s != "disabled" {
		t.Errorf("expected disabled, got %s", s)
	}
}

func TestCompositeStatus_EnableRestores(t *testing.T) {
	h := newStubStatus(map[string]string{"p1": "healthy"})
	d := NewDisabledSet()
	d.Disable("p1")
	c := NewCompositeStatus(h, nil, d)

	if s := c.ProviderStatus("p1"); s != "disabled" {
		t.Errorf("expected disabled, got %s", s)
	}

	d.Enable("p1")
	if s := c.ProviderStatus("p1"); s != "healthy" {
		t.Errorf("expected healthy after enable, got %s", s)
	}
}
