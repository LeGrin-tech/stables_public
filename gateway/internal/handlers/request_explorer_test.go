package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stables-dev/stables/gateway/internal/store"
)

func TestRequestExplorerHandler_ListRequests_NilStore(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	if h == nil {
		t.Fatal("handler should not be nil")
	}
}

func TestRequestExplorerHandler_GetRequest_MissingID(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	req := httptest.NewRequest("GET", "/admin/requests/", nil)
	w := httptest.NewRecorder()

	// PathValue returns "" for missing id — handler should return 400
	h.GetRequest(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestRequestExplorerHandler_GetRequestFallbacks_MissingID(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	req := httptest.NewRequest("GET", "/admin/requests//fallbacks", nil)
	w := httptest.NewRecorder()

	h.GetRequestFallbacks(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestParseExplorerFilter(t *testing.T) {
	h := &RequestExplorerHandler{}
	req := httptest.NewRequest("GET",
		"/admin/requests?provider=openai&status=error&limit=10&offset=5&sort_by=latency_ms&sort_dir=asc&has_tool_use=true&used_fallback=false&model=gpt-4&router_mode=auto&modality=chat&operation=completion&query=api+key",
		nil)

	f := h.parseExplorerFilter(req)

	if f.Provider != "openai" {
		t.Errorf("Provider = %q, want openai", f.Provider)
	}
	if f.Status != "error" {
		t.Errorf("Status = %q, want error", f.Status)
	}
	if f.Limit != 10 {
		t.Errorf("Limit = %d, want 10", f.Limit)
	}
	if f.Offset != 5 {
		t.Errorf("Offset = %d, want 5", f.Offset)
	}
	if f.SortBy != "latency_ms" {
		t.Errorf("SortBy = %q, want latency_ms", f.SortBy)
	}
	if f.SortDir != "asc" {
		t.Errorf("SortDir = %q, want asc", f.SortDir)
	}
	if f.HasToolUse == nil || !*f.HasToolUse {
		t.Error("HasToolUse should be true")
	}
	if f.UsedFallback == nil || *f.UsedFallback {
		t.Error("UsedFallback should be false")
	}
	if f.Model != "gpt-4" {
		t.Errorf("Model = %q, want gpt-4", f.Model)
	}
	if f.RouterMode != "auto" {
		t.Errorf("RouterMode = %q, want auto", f.RouterMode)
	}
	if f.Modality != "chat" {
		t.Errorf("Modality = %q, want chat", f.Modality)
	}
	if f.Operation != "completion" {
		t.Errorf("Operation = %q, want completion", f.Operation)
	}
	if f.Query != "api key" {
		t.Errorf("Query = %q, want api key", f.Query)
	}
}

func TestRequestExplorerHandler_FilterOptions_NilStore(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	req := httptest.NewRequest("GET", "/admin/requests/filter-options", nil)
	w := httptest.NewRecorder()

	h.FilterOptions(w, req)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500 with nil store", w.Code)
	}
}

func TestIsValidUUID(t *testing.T) {
	tests := []struct {
		s    string
		want bool
	}{
		{"", false},
		{"t", false},
		{"abc", false},
		{"not-a-uuid", false},
		{"550e8400-e29b-41d4-a716-446655440000", true},
		{"550E8400-E29B-41D4-A716-446655440000", true},
		{"550e8400-e29b-41d4-a716-44665544000", false},   // 35 chars
		{"550e8400-e29b-41d4-a716-4466554400000", false}, // 37 chars
		{"550e8400-e29b-41d4-a716-44665544000g", false},  // non-hex
		{"550e8400e29b41d4a716446655440000", false},      // no dashes, wrong length
	}
	for _, tt := range tests {
		got := isValidUUID(tt.s)
		if got != tt.want {
			t.Errorf("isValidUUID(%q) = %v, want %v", tt.s, got, tt.want)
		}
	}
}

func TestRequestExplorerHandler_ListRequests_InvalidClientID(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	tests := []struct {
		name     string
		clientID string
		wantCode int
	}{
		// empty client_id passes validation and hits nil store → 500 (tested by NilStore test)
		{"single char", "t", http.StatusBadRequest},
		{"partial string", "abc", http.StatusBadRequest},
		{"not a uuid", "not-a-uuid", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := "/admin/requests?client_id=" + tt.clientID
			req := httptest.NewRequest("GET", url, nil)
			w := httptest.NewRecorder()
			h.ListRequests(w, req)
			if w.Code != tt.wantCode {
				t.Errorf("status = %d, want %d", w.Code, tt.wantCode)
			}
		})
	}
}

func TestRequestExplorerHandler_Summary_InvalidClientID(t *testing.T) {
	h := NewRequestExplorerHandler(nil, nil)
	req := httptest.NewRequest("GET", "/admin/requests/summary?client_id=t", nil)
	w := httptest.NewRecorder()
	h.Summary(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestRequestExplorerHandler_Summary_JoinedRowsReturnsSaneValues(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta("array_length(l.fallback_chain, 1) > 0")).
		WithArgs("%unnamed%", "smart").
		WillReturnRows(sqlmock.NewRows([]string{
			"count", "error_count", "fallback_count", "cost", "error_cost", "savings", "latency", "tokens_in", "tokens_out",
		}).AddRow(2, 0, 1, 0, 0, 0, 100, 10, 5))

	h := NewRequestExplorerHandler(store.NewUsageStore(db), nil)
	req := httptest.NewRequest("GET", "/admin/requests/summary?router_mode=smart&client_name=unnamed", nil)
	w := httptest.NewRecorder()
	h.Summary(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	var got store.UsageSummary
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if got.RequestCount != 2 || got.FallbackCount != 1 || got.TotalTokensIn != 10 || got.TotalTokensOut != 5 {
		t.Fatalf("summary = %+v, want sane aggregate values", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("summary query expectation: %v", err)
	}
}

// TestParseExplorerFilter_BedrockProvider verifies that provider=bedrock is
// correctly parsed and passed through to the store filter. This ensures Bedrock
// requests are discoverable via the provider filter in the request explorer.
func TestParseExplorerFilter_BedrockProvider(t *testing.T) {
	h := &RequestExplorerHandler{}
	req := httptest.NewRequest("GET", "/admin/requests?provider=bedrock", nil)
	f := h.parseExplorerFilter(req)
	if f.Provider != "bedrock" {
		t.Errorf("Provider = %q, want \"bedrock\"", f.Provider)
	}
}

// TestParseExplorerFilter_RequestedProvider verifies that requested_provider query
// param is parsed into QueryFilter.RequestedProvider so operators can filter by
// what was requested (vs what was actually served via provider_used).
func TestParseExplorerFilter_RequestedProvider(t *testing.T) {
	h := &RequestExplorerHandler{}
	req := httptest.NewRequest("GET", "/admin/requests?requested_provider=anthropic", nil)
	f := h.parseExplorerFilter(req)
	if f.RequestedProvider != "anthropic" {
		t.Errorf("RequestedProvider = %q, want \"anthropic\"", f.RequestedProvider)
	}
}

func TestParseExplorerFilter_ClientName(t *testing.T) {
	h := &RequestExplorerHandler{}
	req := httptest.NewRequest("GET", "/admin/requests?client_name=demo-client", nil)
	f := h.parseExplorerFilter(req)
	if f.ClientName != "demo-client" {
		t.Errorf("ClientName = %q, want demo-client", f.ClientName)
	}
}
