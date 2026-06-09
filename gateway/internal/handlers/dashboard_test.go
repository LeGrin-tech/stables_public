package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/store"
)

type stubDashboardClientStore struct {
	clients []*models.Client
	err     error
}

func (s *stubDashboardClientStore) List(_ context.Context) ([]*models.Client, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.clients, nil
}

func (s *stubDashboardClientStore) GetByID(_ context.Context, id string) (*models.Client, error) {
	if s.err != nil {
		return nil, s.err
	}
	for _, client := range s.clients {
		if client.ID == id {
			return client, nil
		}
	}
	return nil, nil
}

type stubDashboardUsageStore struct {
	logsByClient map[string][]models.UsageLog
	filters      []store.QueryFilter
	err          error
}

func (s *stubDashboardUsageStore) QueryFiltered(f store.QueryFilter) ([]models.UsageLog, error) {
	s.filters = append(s.filters, f)
	if s.err != nil {
		return nil, s.err
	}
	return s.logsByClient[f.ClientID], nil
}

func TestDashboardListClients_RendersInlineUsageSummary(t *testing.T) {
	from := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 10, 23, 59, 59, 0, time.UTC)
	clientStore := &stubDashboardClientStore{clients: []*models.Client{
		{ID: "client-1", Name: "Alpha", APIKeyPrefix: "llmr_a", IsActive: true},
		{ID: "client-2", Name: "Beta", APIKeyPrefix: "llmr_b", IsActive: false},
	}}
	usageStore := &stubDashboardUsageStore{logsByClient: map[string][]models.UsageLog{
		"client-1": {
			{ClientID: "client-1", IsPaid: false, TokensInput: 100, TokensOutput: 50, LatencyMs: 200, ProviderUsed: "claude-max", CreatedAt: time.Date(2026, 4, 10, 10, 0, 0, 0, time.UTC)},
			{ClientID: "client-1", IsPaid: true, TokensInput: 40, TokensOutput: 20, LatencyMs: 400, ProviderUsed: "openai-api", CostUSD: 0.12, ErrorMessage: "timeout", CreatedAt: time.Date(2026, 4, 10, 11, 0, 0, 0, time.UTC)},
		},
	}}
	h := NewDashboardHandler(clientStore, usageStore)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/api/clients?from=2026-04-10T00:00:00Z&to=2026-04-10T23:59:59Z", nil)
	w := httptest.NewRecorder()

	h.ListClients(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp []DashboardClientSummary
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(resp) != 2 {
		t.Fatalf("expected 2 clients, got %d", len(resp))
	}
	if resp[0].Client.ID != "client-1" {
		t.Fatalf("expected first client to be client-1, got %s", resp[0].Client.ID)
	}
	if resp[0].Summary.TotalRequests != 2 {
		t.Errorf("expected 2 requests, got %d", resp[0].Summary.TotalRequests)
	}
	if resp[0].Summary.PaidRequests != 1 || resp[0].Summary.UnpaidRequests != 1 {
		t.Errorf("unexpected paid/unpaid split: %+v", resp[0].Summary)
	}
	if resp[0].Summary.TotalTokensIn != 140 || resp[0].Summary.TotalTokensOut != 70 {
		t.Errorf("unexpected token totals: %+v", resp[0].Summary)
	}
	if resp[1].Summary.TotalRequests != 0 {
		t.Errorf("expected zero summary for client without usage, got %+v", resp[1].Summary)
	}
	if len(usageStore.filters) != 2 {
		t.Fatalf("expected 2 usage queries, got %d", len(usageStore.filters))
	}
	if usageStore.filters[0].ClientID != "client-1" || usageStore.filters[1].ClientID != "client-2" {
		t.Errorf("unexpected client filters: %+v", usageStore.filters)
	}
	if usageStore.filters[0].Limit != 500 {
		t.Errorf("expected usage limit 500, got %d", usageStore.filters[0].Limit)
	}
	if !usageStore.filters[0].From.Equal(from) || !usageStore.filters[0].To.Equal(to) {
		t.Errorf("expected time range %v..%v, got %+v", from, to, usageStore.filters[0])
	}
}

func TestDashboardListClients_ClientStoreError(t *testing.T) {
	h := NewDashboardHandler(&stubDashboardClientStore{err: errors.New("boom")}, &stubDashboardUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/dashboard/api/clients", nil)
	w := httptest.NewRecorder()

	h.ListClients(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", w.Code)
	}
}

func TestDashboardClientUsage_ReturnsDetailPayload(t *testing.T) {
	from := time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 4, 10, 23, 59, 59, 0, time.UTC)
	clientStore := &stubDashboardClientStore{clients: []*models.Client{{ID: "client-1", Name: "Alpha", APIKeyPrefix: "llmr_a", IsActive: true}}}
	usageStore := &stubDashboardUsageStore{logsByClient: map[string][]models.UsageLog{
		"client-1": {
			{ID: 11, ClientID: "client-1", ModelActual: "claude-sonnet-4", ProviderUsed: "claude-max", TokensInput: 100, TokensOutput: 20, LatencyMs: 180, CreatedAt: time.Date(2026, 4, 10, 10, 0, 0, 0, time.UTC)},
			{ID: 12, ClientID: "client-1", ModelActual: "gpt-4o", ProviderUsed: "openai-api", IsPaid: true, TokensInput: 40, TokensOutput: 10, CostUSD: 0.03, LatencyMs: 320, ErrorMessage: "timeout", CreatedAt: time.Date(2026, 4, 10, 11, 0, 0, 0, time.UTC)},
		},
	}}
	h := NewDashboardHandler(clientStore, usageStore)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/api/clients/client-1/usage?from=2026-04-10T00:00:00Z&to=2026-04-10T23:59:59Z", nil)
	req.SetPathValue("id", "client-1")
	w := httptest.NewRecorder()

	h.ClientUsage(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp DashboardClientUsageResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Client == nil || resp.Client.ID != "client-1" {
		t.Fatalf("expected client-1 payload, got %+v", resp.Client)
	}
	if resp.Summary.TotalRequests != 2 {
		t.Fatalf("expected 2 requests, got %d", resp.Summary.TotalRequests)
	}
	if len(resp.ProviderBreakdown) != 2 {
		t.Fatalf("expected 2 provider breakdown rows, got %d", len(resp.ProviderBreakdown))
	}
	if len(resp.RecentRequests) != 2 {
		t.Fatalf("expected 2 recent requests, got %d", len(resp.RecentRequests))
	}
	if resp.RecentRequests[0].ID != 11 {
		t.Fatalf("expected first request id 11, got %d", resp.RecentRequests[0].ID)
	}
	if len(usageStore.filters) != 1 || usageStore.filters[0].ClientID != "client-1" {
		t.Fatalf("unexpected usage filters: %+v", usageStore.filters)
	}
	if !usageStore.filters[0].From.Equal(from) || !usageStore.filters[0].To.Equal(to) {
		t.Fatalf("expected time range %v..%v, got %+v", from, to, usageStore.filters[0])
	}
}

func TestDashboardClientUsage_NotFound(t *testing.T) {
	h := NewDashboardHandler(&stubDashboardClientStore{clients: []*models.Client{}}, &stubDashboardUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/dashboard/api/clients/missing/usage", nil)
	req.SetPathValue("id", "missing")
	w := httptest.NewRecorder()

	h.ClientUsage(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestDashboardIndex_ServesShell(t *testing.T) {
	h := NewDashboardHandler(&stubDashboardClientStore{}, &stubDashboardUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/dashboard/", nil)
	w := httptest.NewRecorder()

	h.Index(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("expected html content type, got %q", got)
	}
	body := w.Body.String()
	if body == "" {
		t.Fatal("expected non-empty dashboard shell")
	}
	if !contains(body, "LLM Router Dashboard") {
		t.Fatalf("expected dashboard title in body: %s", body)
	}
	if !contains(body, "/dashboard/api/clients") {
		t.Fatalf("expected clients api path in body: %s", body)
	}
	if !contains(body, "/dashboard/api/clients/' + client.id + '/usage") {
		t.Fatalf("expected client detail api path in body: %s", body)
	}
	if !contains(body, "Client detail") {
		t.Fatalf("expected client detail section in body: %s", body)
	}
	if !contains(body, "id=\"range-from\"") || !contains(body, "id=\"range-to\"") {
		t.Fatalf("expected time range inputs in body: %s", body)
	}
	if !contains(body, "searchParams.set('from'") || !contains(body, "searchParams.set('to'") {
		t.Fatalf("expected time range query wiring in body: %s", body)
	}
	if !contains(body, "id=\"overview-total-clients\"") || !contains(body, "id=\"overview-total-requests\"") {
		t.Fatalf("expected overview stats containers in body: %s", body)
	}
	if !contains(body, "id=\"overview-paid-unpaid\"") || !contains(body, "id=\"overview-total-tokens\"") {
		t.Fatalf("expected overview aggregate stat ids in body: %s", body)
	}
	if !contains(body, "clients.reduce(") || !contains(body, "overviewTotalClients.textContent") {
		t.Fatalf("expected overview aggregate calculation wiring in body: %s", body)
	}
	if !contains(body, "Provider status") || !contains(body, "id=\"provider-rows\"") {
		t.Fatalf("expected provider status panel in body: %s", body)
	}
	if !contains(body, "fetch('/admin/providers'") || !contains(body, "providerRows.innerHTML") {
		t.Fatalf("expected provider fetch wiring in body: %s", body)
	}
	if !contains(body, "Recent requests") || !contains(body, "Timestamp") || !contains(body, "Latency") {
		t.Fatalf("expected request log columns in body: %s", body)
	}
	if !contains(body, "toLocaleString()") || !contains(body, "row.latency_ms") {
		t.Fatalf("expected request log rendering wiring in body: %s", body)
	}
	if !contains(body, "function resetClientDetail") || !contains(body, "function resetProviderStatus") {
		t.Fatalf("expected reset helpers in body: %s", body)
	}
	if !contains(body, "No client detail loaded.") || !contains(body, "No providers found for current filter.") {
		t.Fatalf("expected explicit empty states in body: %s", body)
	}
	if !contains(body, "No requests found for current filter.") || !contains(body, "resetClientDetail();") {
		t.Fatalf("expected filtered empty state and reset usage in body: %s", body)
	}
	if !contains(body, "Paid vs unpaid") || !contains(body, "Token usage") {
		t.Fatalf("expected detail chart sections in body: %s", body)
	}
	if !contains(body, "id=\"detail-paid-unpaid\"") || !contains(body, "id=\"detail-token-usage\"") {
		t.Fatalf("expected detail chart containers in body: %s", body)
	}
	if !contains(body, "renderBarRow('Paid'") || !contains(body, "renderBarRow('Input'") {
		t.Fatalf("expected chart rendering helpers in body: %s", body)
	}
}

func contains(body string, want string) bool {
	return len(body) >= len(want) && (body == want || len(body) > len(want) && (stringIndex(body, want) >= 0))
}

func stringIndex(s string, sep string) int {
	for i := 0; i+len(sep) <= len(s); i++ {
		if s[i:i+len(sep)] == sep {
			return i
		}
	}
	return -1
}
