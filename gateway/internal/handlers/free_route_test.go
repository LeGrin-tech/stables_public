package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFreeRouteHandler_ProviderHealth_MissingProvider(t *testing.T) {
	h := NewFreeRouteHandler(nil)
	req := httptest.NewRequest("GET", "/admin/free-routes/", nil)
	w := httptest.NewRecorder()

	h.ProviderHealth(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestParseSince(t *testing.T) {
	tests := []struct {
		period  string
		wantHrs float64
	}{
		{"24h", 24},
		{"7d", 168},
		{"30d", 720},
		{"", 24}, // default
	}
	for _, tt := range tests {
		req := httptest.NewRequest("GET", "/test?period="+tt.period, nil)
		since := parseSince(req)
		diff := time.Since(since).Hours()
		if diff < tt.wantHrs-1 || diff > tt.wantHrs+1 {
			t.Errorf("period=%q: diff=%.1fh, want ~%.0fh", tt.period, diff, tt.wantHrs)
		}
	}
}

func TestLocalSignalCaveat(t *testing.T) {
	if localSignalCaveat == "" {
		t.Error("caveat should not be empty")
	}
}
