package health

import (
	"context"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

type mockProvider struct {
	name     string
	healthFn func() providers.HealthStatus
}

func (m *mockProvider) Name() string                                  { return m.name }
func (m *mockProvider) IsPaid() bool                                  { return false }
func (m *mockProvider) Health(context.Context) providers.HealthStatus { return m.healthFn() }
func (m *mockProvider) Execute(context.Context, []byte) (*providers.ProxyResponse, error) {
	return nil, nil
}
func (m *mockProvider) ExecuteStream(context.Context, []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}

func TestMonitor_HealthyProvider(t *testing.T) {
	reg := providers.NewRegistry()
	reg.Register(&mockProvider{
		name:     "test",
		healthFn: func() providers.HealthStatus { return providers.HealthStatus{Status: "healthy"} },
	})

	m := NewMonitor(reg, time.Hour) // long interval, we'll call checkAll manually
	m.checkAll()

	s, ok := m.Status("test")
	if !ok {
		t.Fatal("expected status for test provider")
	}
	if s.Status != "healthy" {
		t.Errorf("expected healthy, got %s", s.Status)
	}
}

func TestMonitor_ErrorAfterThreshold(t *testing.T) {
	reg := providers.NewRegistry()
	reg.Register(&mockProvider{
		name:     "flaky",
		healthFn: func() providers.HealthStatus { return providers.HealthStatus{Status: "degraded", Reason: "slow"} },
	})

	m := NewMonitor(reg, time.Hour)

	// Check 3 times (errorThreshold)
	for i := 0; i < errorThreshold; i++ {
		m.checkAll()
	}

	s, _ := m.Status("flaky")
	if s.Status != "error" {
		t.Errorf("expected error after %d consecutive failures, got %s", errorThreshold, s.Status)
	}
}

func TestMonitor_RecoveryAfterSuccess(t *testing.T) {
	callCount := 0
	reg := providers.NewRegistry()
	reg.Register(&mockProvider{
		name: "recovering",
		healthFn: func() providers.HealthStatus {
			callCount++
			if callCount <= errorThreshold {
				return providers.HealthStatus{Status: "degraded"}
			}
			return providers.HealthStatus{Status: "healthy"}
		},
	})

	m := NewMonitor(reg, time.Hour)

	// Fail errorThreshold times
	for i := 0; i < errorThreshold; i++ {
		m.checkAll()
	}
	s, _ := m.Status("recovering")
	if s.Status != "error" {
		t.Fatalf("expected error, got %s", s.Status)
	}

	// One success should recover
	m.checkAll()
	s, _ = m.Status("recovering")
	if s.Status != "healthy" {
		t.Errorf("expected healthy after recovery, got %s", s.Status)
	}
}

func TestMonitor_AllStatuses(t *testing.T) {
	reg := providers.NewRegistry()
	reg.Register(&mockProvider{name: "a", healthFn: func() providers.HealthStatus { return providers.HealthStatus{Status: "healthy"} }})
	reg.Register(&mockProvider{name: "b", healthFn: func() providers.HealthStatus { return providers.HealthStatus{Status: "degraded"} }})

	m := NewMonitor(reg, time.Hour)
	m.checkAll()

	all := m.AllStatuses()
	if len(all) != 2 {
		t.Errorf("expected 2 statuses, got %d", len(all))
	}
}

func TestMonitor_CheckOne(t *testing.T) {
	reg := providers.NewRegistry()
	reg.Register(&mockProvider{name: "single", healthFn: func() providers.HealthStatus { return providers.HealthStatus{Status: "healthy"} }})

	m := NewMonitor(reg, time.Hour)
	s, ok := m.CheckOne("single")
	if !ok {
		t.Fatal("expected ok")
	}
	if s.Status != "healthy" {
		t.Errorf("expected healthy, got %s", s.Status)
	}
}

func TestMonitor_CheckOne_Missing(t *testing.T) {
	reg := providers.NewRegistry()
	m := NewMonitor(reg, time.Hour)
	_, ok := m.CheckOne("nonexistent")
	if ok {
		t.Error("expected not ok for missing provider")
	}
}
