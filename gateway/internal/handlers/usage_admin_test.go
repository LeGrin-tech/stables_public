package handlers

import (
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/store"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

func TestWriteCSV_Format(t *testing.T) {
	logs := []models.UsageLog{
		{
			CreatedAt:    time.Date(2026, 4, 9, 10, 0, 0, 0, time.UTC),
			ModelActual:  "claude-sonnet-4-20250514",
			ProviderUsed: "claude-max",
			TokensInput:  100,
			TokensOutput: 50,
			IsPaid:       false,
			CostUSD:      0,
			LatencyMs:    250,
		},
		{
			CreatedAt:    time.Date(2026, 4, 9, 11, 0, 0, 0, time.UTC),
			ModelActual:  "gpt-4o",
			ProviderUsed: "openai-pro-1",
			TokensInput:  200,
			TokensOutput: 100,
			IsPaid:       true,
			CostUSD:      0.05,
			LatencyMs:    300,
			ErrorMessage: "timeout",
		},
	}

	w := httptest.NewRecorder()
	writeCSV(w, logs)

	body := w.Body.String()
	reader := csv.NewReader(strings.NewReader(body))
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	// Header + 2 data rows
	if len(records) != 3 {
		t.Fatalf("expected 3 rows (header + 2 data), got %d", len(records))
	}

	// Verify header
	expectedHeader := []string{"timestamp", "model", "provider", "tokens_in", "tokens_out", "is_paid", "cost_usd", "latency_ms", "error"}
	for i, h := range expectedHeader {
		if records[0][i] != h {
			t.Errorf("header[%d]: expected %s, got %s", i, h, records[0][i])
		}
	}

	// Verify first row
	if records[1][1] != "claude-sonnet-4-20250514" {
		t.Errorf("row1 model: expected claude-sonnet-4-20250514, got %s", records[1][1])
	}
	if records[1][5] != "false" {
		t.Errorf("row1 is_paid: expected false, got %s", records[1][5])
	}

	// Verify second row has error
	if records[2][8] != "timeout" {
		t.Errorf("row2 error: expected timeout, got %s", records[2][8])
	}
	if records[2][5] != "true" {
		t.Errorf("row2 is_paid: expected true, got %s", records[2][5])
	}
}

func TestWriteCSV_Empty(t *testing.T) {
	w := httptest.NewRecorder()
	writeCSV(w, nil)

	body := w.Body.String()
	reader := csv.NewReader(strings.NewReader(body))
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	// Header only
	if len(records) != 1 {
		t.Fatalf("expected 1 row (header only), got %d", len(records))
	}
}

func TestParseTimeRange(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?from=2026-04-01T00:00:00Z&to=2026-04-09T23:59:59Z", nil)
	f := parseTimeRange(req)

	if f.From.IsZero() {
		t.Error("expected From to be set")
	}
	if f.From.Year() != 2026 || f.From.Month() != 4 || f.From.Day() != 1 {
		t.Errorf("unexpected From: %v", f.From)
	}
	if f.To.IsZero() {
		t.Error("expected To to be set")
	}
	if f.To.Day() != 9 {
		t.Errorf("unexpected To: %v", f.To)
	}
}

func TestParseTimeRange_Empty(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	f := parseTimeRange(req)

	if !f.From.IsZero() {
		t.Errorf("expected zero From, got %v", f.From)
	}
	if !f.To.IsZero() {
		t.Errorf("expected zero To, got %v", f.To)
	}
}

func TestParseTimeRange_InvalidIgnored(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test?from=notadate&to=also-bad", nil)
	f := parseTimeRange(req)

	if !f.From.IsZero() {
		t.Errorf("expected zero From for invalid input, got %v", f.From)
	}
	if !f.To.IsZero() {
		t.Errorf("expected zero To for invalid input, got %v", f.To)
	}
}

func TestParseExploreFilter_AllParams(t *testing.T) {
	r := httptest.NewRequest("GET", "/admin/usage/explore?provider=openai&model=gpt-4o&status=error&router_mode=smart&smart_strategy=advisory&has_tool_use=true&used_fallback=false&modality=text&operation=chat.completions&limit=10&offset=5&sort_by=latency_ms&sort_dir=desc&from=2026-01-01T00:00:00Z&to=2026-12-31T23:59:59Z", nil)
	f := parseExploreFilter(r)

	if f.Provider != "openai" {
		t.Errorf("provider = %q, want openai", f.Provider)
	}
	if f.Model != "gpt-4o" {
		t.Errorf("model = %q, want gpt-4o", f.Model)
	}
	if f.Status != "error" {
		t.Errorf("status = %q, want error", f.Status)
	}
	if f.RouterMode != "smart" {
		t.Errorf("router_mode = %q, want smart", f.RouterMode)
	}
	if f.SmartStrategy != "advisory" {
		t.Errorf("smart_strategy = %q, want advisory", f.SmartStrategy)
	}
	if f.HasToolUse == nil || !*f.HasToolUse {
		t.Error("has_tool_use should be true")
	}
	if f.UsedFallback == nil || *f.UsedFallback {
		t.Error("used_fallback should be false")
	}
	if f.Modality != "text" {
		t.Errorf("modality = %q, want text", f.Modality)
	}
	if f.Operation != "chat.completions" {
		t.Errorf("operation = %q, want chat.completions", f.Operation)
	}
	if f.Limit != 10 {
		t.Errorf("limit = %d, want 10", f.Limit)
	}
	if f.Offset != 5 {
		t.Errorf("offset = %d, want 5", f.Offset)
	}
	if f.SortBy != "latency_ms" {
		t.Errorf("sort_by = %q, want latency_ms", f.SortBy)
	}
	if f.SortDir != "desc" {
		t.Errorf("sort_dir = %q, want desc", f.SortDir)
	}
	if f.From.IsZero() || f.To.IsZero() {
		t.Error("from/to should be parsed")
	}
}

func TestParseExploreFilter_Defaults(t *testing.T) {
	r := httptest.NewRequest("GET", "/admin/usage/explore", nil)
	f := parseExploreFilter(r)

	if f.Provider != "" {
		t.Errorf("provider = %q, want empty", f.Provider)
	}
	if f.Limit != 0 {
		t.Errorf("limit = %d, want 0 (store applies default)", f.Limit)
	}
	if f.HasToolUse != nil {
		t.Error("has_tool_use should be nil")
	}
	if f.UsedFallback != nil {
		t.Error("used_fallback should be nil")
	}
}

// ---------------------------------------------------------------------------
// Handler tests
// ---------------------------------------------------------------------------

type mockUsageStore struct {
	queryFn                 func(clientID string, limit int) ([]models.UsageLog, error)
	queryFilteredFn         func(f store.QueryFilter) ([]models.UsageLog, error)
	queryPaginatedFn        func(f store.QueryFilter) (*store.PaginatedResult, error)
	querySummaryFn          func(f store.QueryFilter) (*store.UsageSummary, error)
	queryClientModelUsageFn func(f store.QueryFilter) ([]store.ClientModelUsageStats, error)
	getByRequestIDFn        func(id string) (*models.UsageLog, error)
	queryChainFn            func(rootRequestID string) ([]models.UsageLog, error)
}

func (m *mockUsageStore) Query(clientID string, limit int) ([]models.UsageLog, error) {
	if m.queryFn != nil {
		return m.queryFn(clientID, limit)
	}
	return nil, nil
}
func (m *mockUsageStore) QueryFiltered(f store.QueryFilter) ([]models.UsageLog, error) {
	if m.queryFilteredFn != nil {
		return m.queryFilteredFn(f)
	}
	return nil, nil
}
func (m *mockUsageStore) QueryPaginated(f store.QueryFilter) (*store.PaginatedResult, error) {
	if m.queryPaginatedFn != nil {
		return m.queryPaginatedFn(f)
	}
	return nil, nil
}
func (m *mockUsageStore) QuerySummary(f store.QueryFilter) (*store.UsageSummary, error) {
	if m.querySummaryFn != nil {
		return m.querySummaryFn(f)
	}
	return nil, nil
}
func (m *mockUsageStore) QueryClientModelUsage(f store.QueryFilter) ([]store.ClientModelUsageStats, error) {
	if m.queryClientModelUsageFn != nil {
		return m.queryClientModelUsageFn(f)
	}
	return nil, nil
}
func (m *mockUsageStore) GetByRequestID(id string) (*models.UsageLog, error) {
	if m.getByRequestIDFn != nil {
		return m.getByRequestIDFn(id)
	}
	return nil, nil
}
func (m *mockUsageStore) QueryChain(rootRequestID string) ([]models.UsageLog, error) {
	if m.queryChainFn != nil {
		return m.queryChainFn(rootRequestID)
	}
	return nil, nil
}

func someLog(createdAt time.Time) models.UsageLog {
	return models.UsageLog{
		RequestID:    "req-1",
		ClientID:     "client-1",
		ModelActual:  "gpt-4o",
		ProviderUsed: "openai",
		IsPaid:       true,
		TokensInput:  100,
		TokensOutput: 50,
		CostUSD:      0.02,
		LatencyMs:    200,
		StatusCode:   200,
		CreatedAt:    createdAt,
	}
}

// SECTION: ListUsage

func TestListUsage_DefaultLimit(t *testing.T) {
	var capturedClientID string
	var capturedLimit int
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFn: func(clientID string, limit int) ([]models.UsageLog, error) {
			capturedClientID = clientID
			capturedLimit = limit
			return []models.UsageLog{someLog(time.Now())}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage", nil)
	w := httptest.NewRecorder()
	h.ListUsage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if capturedClientID != "" {
		t.Errorf("clientID = %q, want empty", capturedClientID)
	}
	if capturedLimit != 50 {
		t.Errorf("limit = %d, want 50", capturedLimit)
	}
}

func TestListUsage_CustomLimit(t *testing.T) {
	var capturedLimit int
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFn: func(clientID string, limit int) ([]models.UsageLog, error) {
			capturedLimit = limit
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage?client_id=cli-1&limit=25", nil)
	w := httptest.NewRecorder()
	h.ListUsage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if capturedLimit != 25 {
		t.Errorf("limit = %d, want 25", capturedLimit)
	}
}

func TestListUsage_InvalidLimitIgnored(t *testing.T) {
	var capturedLimit int
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFn: func(_ string, limit int) ([]models.UsageLog, error) {
			capturedLimit = limit
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage?limit=-5", nil)
	w := httptest.NewRecorder()
	h.ListUsage(w, req)

	if capturedLimit != 50 {
		t.Errorf("limit = %d, want 50 (default, negative ignored)", capturedLimit)
	}
}

func TestClientUsageAnalytics_ReturnsSummaryAndBreakdown(t *testing.T) {
	var summaryFilter store.QueryFilter
	var breakdownFilter store.QueryFilter
	h := NewUsageAdminHandler(&mockUsageStore{
		querySummaryFn: func(f store.QueryFilter) (*store.UsageSummary, error) {
			summaryFilter = f
			return &store.UsageSummary{RequestCount: 7, TotalCostUSD: 1.25, TotalTokensIn: 700, TotalTokensOut: 300}, nil
		},
		queryClientModelUsageFn: func(f store.QueryFilter) ([]store.ClientModelUsageStats, error) {
			breakdownFilter = f
			return []store.ClientModelUsageStats{{Provider: "openai", Model: "gpt-5.4", RequestCount: 4, TotalTokensIn: 400, TotalTokensOut: 120, TotalCostUSD: 1.25, AvgLatencyMs: 250}}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients/client-1/usage/analytics?from=2026-04-01T00:00:00Z&to=2026-04-30T23:59:59Z", nil)
	req.SetPathValue("id", "client-1")
	w := httptest.NewRecorder()

	h.ClientUsageAnalytics(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", w.Code, http.StatusOK, w.Body.String())
	}
	if summaryFilter.ClientID != "client-1" || breakdownFilter.ClientID != "client-1" {
		t.Fatalf("expected client id filters, got summary=%+v breakdown=%+v", summaryFilter, breakdownFilter)
	}
	if summaryFilter.From.IsZero() || summaryFilter.To.IsZero() {
		t.Fatalf("expected parsed time range, got %+v", summaryFilter)
	}
	if breakdownFilter.From.IsZero() || breakdownFilter.To.IsZero() {
		t.Fatalf("expected parsed time range, got %+v", breakdownFilter)
	}
	if !strings.Contains(w.Body.String(), `"breakdown":[`) || !strings.Contains(w.Body.String(), `"summary":`) {
		t.Fatalf("expected summary + breakdown payload, got %s", w.Body.String())
	}
}

func TestListUsage_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFn: func(_ string, _ int) ([]models.UsageLog, error) {
			return nil, errors.New("boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage", nil)
	w := httptest.NewRecorder()
	h.ListUsage(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestListUsage_NilLogsBecomesEmptySlice(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFn: func(_ string, _ int) ([]models.UsageLog, error) {
			return nil, nil // store returns nil slice
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage", nil)
	w := httptest.NewRecorder()
	h.ListUsage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	// Response body should be "[]", not null
	if !strings.Contains(w.Body.String(), "[]") {
		t.Errorf("body = %s, want [] array", w.Body.String())
	}
}

// SECTION: ClientUsageSummary

func TestClientUsageSummary_OK(t *testing.T) {
	wantClientID := "cli-99"
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(f store.QueryFilter) ([]models.UsageLog, error) {
			if f.ClientID != wantClientID {
				t.Errorf("ClientID = %q, want %q", f.ClientID, wantClientID)
			}
			if f.Limit != 500 {
				t.Errorf("Limit = %d, want 500", f.Limit)
			}
			return []models.UsageLog{someLog(time.Now())}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients/"+wantClientID+"/usage/summary", nil)
	req.SetPathValue("id", wantClientID)
	w := httptest.NewRecorder()
	h.ClientUsageSummary(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestClientUsageSummary_MissingID(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients//usage/summary", nil)
	// No path value set — simulates malformed URL
	w := httptest.NewRecorder()
	h.ClientUsageSummary(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestClientUsageSummary_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(_ store.QueryFilter) ([]models.UsageLog, error) {
			return nil, errors.New("db fail")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients/cli-1/usage/summary", nil)
	req.SetPathValue("id", "cli-1")
	w := httptest.NewRecorder()
	h.ClientUsageSummary(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// SECTION: MyUsage

func TestMyUsage_Authenticated(t *testing.T) {
	wantClientID := "authed-client"
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(f store.QueryFilter) ([]models.UsageLog, error) {
			if f.ClientID != wantClientID {
				t.Errorf("ClientID = %q, want %q", f.ClientID, wantClientID)
			}
			return []models.UsageLog{someLog(time.Now())}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me", nil)
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: wantClientID}))
	w := httptest.NewRecorder()
	h.MyUsage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestMyUsage_Unauthenticated(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me", nil)
	// No auth context injected
	w := httptest.NewRecorder()
	h.MyUsage(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestMyUsage_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(_ store.QueryFilter) ([]models.UsageLog, error) {
			return nil, errors.New("store boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me", nil)
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: "c1"}))
	w := httptest.NewRecorder()
	h.MyUsage(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// SECTION: ExportUsageCSV

func TestExportUsageCSV_OK(t *testing.T) {
	wantClientID := "export-cli"
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(f store.QueryFilter) ([]models.UsageLog, error) {
			if f.ClientID != wantClientID {
				t.Errorf("ClientID = %q, want %q", f.ClientID, wantClientID)
			}
			return []models.UsageLog{someLog(time.Date(2026, 4, 9, 10, 0, 0, 0, time.UTC))}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients/"+wantClientID+"/usage/export?format=csv", nil)
	req.SetPathValue("id", wantClientID)
	w := httptest.NewRecorder()
	h.ExportUsageCSV(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, wantClientID) {
		t.Errorf("Content-Disposition = %q, want containing %q", cd, wantClientID)
	}
}

func TestExportUsageCSV_MissingID(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients//usage/export", nil)
	w := httptest.NewRecorder()
	h.ExportUsageCSV(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestExportUsageCSV_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(_ store.QueryFilter) ([]models.UsageLog, error) {
			return nil, errors.New("export boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/clients/cli-1/usage/export", nil)
	req.SetPathValue("id", "cli-1")
	w := httptest.NewRecorder()
	h.ExportUsageCSV(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// SECTION: MyUsageExportCSV

func TestMyUsageExportCSV_Authenticated(t *testing.T) {
	wantClientID := "my-export-cli"
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(f store.QueryFilter) ([]models.UsageLog, error) {
			if f.ClientID != wantClientID {
				t.Errorf("ClientID = %q, want %q", f.ClientID, wantClientID)
			}
			return []models.UsageLog{someLog(time.Date(2026, 4, 9, 10, 0, 0, 0, time.UTC))}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me/export?format=csv", nil)
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: wantClientID}))
	w := httptest.NewRecorder()
	h.MyUsageExportCSV(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}
}

func TestMyUsageExportCSV_Unauthenticated(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me/export", nil)
	w := httptest.NewRecorder()
	h.MyUsageExportCSV(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestMyUsageExportCSV_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryFilteredFn: func(_ store.QueryFilter) ([]models.UsageLog, error) {
			return nil, errors.New("my export boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/usage/me/export", nil)
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: "c1"}))
	w := httptest.NewRecorder()
	h.MyUsageExportCSV(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// SECTION: ExploreUsage

func TestExploreUsage_OK(t *testing.T) {
	wantResult := &store.PaginatedResult{Items: []models.UsageLog{someLog(time.Now())}, Total: 1}
	h := NewUsageAdminHandler(&mockUsageStore{
		queryPaginatedFn: func(f store.QueryFilter) (*store.PaginatedResult, error) {
			return wantResult, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/explore?provider=openai", nil)
	w := httptest.NewRecorder()
	h.ExploreUsage(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestExploreUsage_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryPaginatedFn: func(_ store.QueryFilter) (*store.PaginatedResult, error) {
			return nil, errors.New("explore boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/explore", nil)
	w := httptest.NewRecorder()
	h.ExploreUsage(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

// SECTION: RequestDetail

func TestRequestDetail_OK(t *testing.T) {
	wantID := "req-detail-123"
	wantLog := &models.UsageLog{RequestID: wantID, ModelActual: "gpt-4o"}
	h := NewUsageAdminHandler(&mockUsageStore{
		getByRequestIDFn: func(id string) (*models.UsageLog, error) {
			if id != wantID {
				t.Errorf("id = %q, want %q", id, wantID)
			}
			return wantLog, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/request/"+wantID, nil)
	req.SetPathValue("id", wantID)
	w := httptest.NewRecorder()
	h.RequestDetail(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestRequestDetail_MissingID(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/request/", nil)
	// No path value
	w := httptest.NewRecorder()
	h.RequestDetail(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestRequestDetail_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		getByRequestIDFn: func(_ string) (*models.UsageLog, error) {
			return nil, errors.New("detail boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/request/req-1", nil)
	req.SetPathValue("id", "req-1")
	w := httptest.NewRecorder()
	h.RequestDetail(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestRequestDetail_NotFound(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		getByRequestIDFn: func(_ string) (*models.UsageLog, error) {
			return nil, nil // no error, but no log either
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/request/req-notexist", nil)
	req.SetPathValue("id", "req-notexist")
	w := httptest.NewRecorder()
	h.RequestDetail(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

// SECTION: RequestChain

func TestRequestChain_OK(t *testing.T) {
	wantRootID := "root-chain-abc"
	wantLogs := []models.UsageLog{someLog(time.Now()), someLog(time.Now())}
	h := NewUsageAdminHandler(&mockUsageStore{
		queryChainFn: func(rootID string) ([]models.UsageLog, error) {
			if rootID != wantRootID {
				t.Errorf("rootID = %q, want %q", rootID, wantRootID)
			}
			return wantLogs, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/chain/"+wantRootID, nil)
	req.SetPathValue("root_id", wantRootID)
	w := httptest.NewRecorder()
	h.RequestChain(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
}

func TestRequestChain_MissingRootID(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/chain/", nil)
	w := httptest.NewRecorder()
	h.RequestChain(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestRequestChain_StoreError(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryChainFn: func(_ string) ([]models.UsageLog, error) {
			return nil, errors.New("chain boom")
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/chain/root-1", nil)
	req.SetPathValue("root_id", "root-1")
	w := httptest.NewRecorder()
	h.RequestChain(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestRequestChain_NilLogsBecomesEmptySlice(t *testing.T) {
	h := NewUsageAdminHandler(&mockUsageStore{
		queryChainFn: func(_ string) ([]models.UsageLog, error) {
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/usage/chain/root-1", nil)
	req.SetPathValue("root_id", "root-1")
	w := httptest.NewRecorder()
	h.RequestChain(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if !strings.Contains(w.Body.String(), "[]") {
		t.Errorf("body = %s, want [] array", w.Body.String())
	}
}
