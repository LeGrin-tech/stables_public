package handlers

import (
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// TestClientIDFromRequest_AdminSentinel verifies that admin sentinel UUIDs
// (which have no row in clients table) produce "" so usage_logs.client_id
// receives NULL instead of a UUID that would cause an FK violation (23503).
func TestClientIDFromRequest_AdminSentinel(t *testing.T) {
	adminClient := &models.Client{
		ID:       auth.AdminClientID,
		Name:     "Admin",
		IsActive: true,
	}
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req = req.WithContext(auth.WithClient(req.Context(), adminClient))

	got := clientIDFromRequest(req)
	if got != "" {
		t.Errorf("clientIDFromRequest with AdminClientID = %q, want empty string (must not insert sentinel UUID into usage_logs)", got)
	}
}

// TestClientIDFromRequest_DefaultSentinel verifies that the fail-open default
// sentinel UUID also produces "" for the same FK-safety reason.
func TestClientIDFromRequest_DefaultSentinel(t *testing.T) {
	defaultClient := &models.Client{
		ID:       auth.DefaultClientID,
		Name:     "DEFAULT_CLIENT",
		IsActive: true,
	}
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req = req.WithContext(auth.WithClient(req.Context(), defaultClient))

	got := clientIDFromRequest(req)
	if got != "" {
		t.Errorf("clientIDFromRequest with DefaultClientID = %q, want empty string (must not insert sentinel UUID into usage_logs)", got)
	}
}

// TestClientIDFromRequest_RealClient verifies that a real client UUID passes through unchanged.
func TestClientIDFromRequest_RealClient(t *testing.T) {
	realUUID := "550e8400-e29b-41d4-a716-446655440000"
	realClient := &models.Client{
		ID:       realUUID,
		Name:     "RealClient",
		IsActive: true,
	}
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req = req.WithContext(auth.WithClient(req.Context(), realClient))

	got := clientIDFromRequest(req)
	if got != realUUID {
		t.Errorf("clientIDFromRequest with real UUID = %q, want %q", got, realUUID)
	}
}

// TestClientIDFromRequest_NoContext verifies that missing client context returns "".
func TestClientIDFromRequest_NoContext(t *testing.T) {
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	got := clientIDFromRequest(req)
	if got != "" {
		t.Errorf("clientIDFromRequest with no context = %q, want empty string", got)
	}
}

// TestClientIDFromRequest_NonUUIDString verifies that a legacy non-UUID string
// (e.g. "admin") is rejected and returns "".
func TestClientIDFromRequest_NonUUIDString(t *testing.T) {
	legacyClient := &models.Client{
		ID:       "admin",
		Name:     "LegacyAdmin",
		IsActive: true,
	}
	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req = req.WithContext(auth.WithClient(req.Context(), legacyClient))

	got := clientIDFromRequest(req)
	if got != "" {
		t.Errorf("clientIDFromRequest with non-UUID string = %q, want empty string", got)
	}
}
