package store

import "testing"

func TestDeriveSaturation_Healthy(t *testing.T) {
	h := &FreeRouteHealth{FreeRequestCount: 100}
	status, hints := deriveSaturation(h)
	if status != "healthy" {
		t.Errorf("status = %q, want healthy", status)
	}
	if len(hints) != 0 {
		t.Errorf("hints = %v, want empty", hints)
	}
}

func TestDeriveSaturation_Degraded(t *testing.T) {
	h := &FreeRouteHealth{FreeRequestCount: 100, FreeErrorCount: 5}
	status, hints := deriveSaturation(h)
	if status != "degraded" {
		t.Errorf("status = %q, want degraded", status)
	}
	if len(hints) != 1 || hints[0] != "errors observed on free routes" {
		t.Errorf("hints = %v", hints)
	}
}

func TestDeriveSaturation_Watch(t *testing.T) {
	h := &FreeRouteHealth{FreeRequestCount: 100, FreeFallbackCount: 3}
	status, hints := deriveSaturation(h)
	if status != "watch" {
		t.Errorf("status = %q, want watch", status)
	}
	if len(hints) != 1 {
		t.Errorf("hints count = %d, want 1", len(hints))
	}
}

func TestDeriveSaturation_HighLatency(t *testing.T) {
	h := &FreeRouteHealth{FreeRequestCount: 50, FreeHighLatencyCount: 2}
	status, hints := deriveSaturation(h)
	if status != "watch" {
		t.Errorf("status = %q, want watch", status)
	}
	if len(hints) != 1 {
		t.Errorf("hints count = %d, want 1", len(hints))
	}
}

func TestDeriveSaturation_MultipleSignals(t *testing.T) {
	h := &FreeRouteHealth{
		FreeRequestCount:     200,
		FreeErrorCount:       10,
		FreeFallbackCount:    5,
		FreeHighLatencyCount: 3,
	}
	status, hints := deriveSaturation(h)
	if status != "degraded" {
		t.Errorf("status = %q, want degraded (errors take priority)", status)
	}
	if len(hints) != 3 {
		t.Errorf("hints count = %d, want 3", len(hints))
	}
}
