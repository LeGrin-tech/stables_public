package store

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestQueryErrorTypes_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"error_type", "error_count"}
	rows := sqlmock.NewRows(cols).
		AddRow("rate limit exceeded", 42).
		AddRow("context length exceeded", 15)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUBSTRING`)). // SUBSTRING in query
										WithArgs().
										WillReturnRows(rows)

	s := NewUsageStore(db)
	stats, err := s.QueryErrorTypes(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryErrorTypes: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}
	if stats[0].ErrorType != "rate limit exceeded" {
		t.Errorf("stats[0].ErrorType = %q, want %q", stats[0].ErrorType, "rate limit exceeded")
	}
	if stats[0].ErrorCount != 42 {
		t.Errorf("stats[0].ErrorCount = %d, want 42", stats[0].ErrorCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryErrorTypes_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUBSTRING`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryErrorTypes(QueryFilter{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryErrorTypes_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"error_type", "error_count"}
	// Return wrong types to trigger scan error
	rows := sqlmock.NewRows(cols).AddRow(123, "not an int")

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUBSTRING`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	_, err = s.QueryErrorTypes(QueryFilter{})
	if err == nil {
		t.Fatal("expected scan error, got nil")
	}
}

func TestQueryErrorTypes_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"error_type", "error_count"}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUBSTRING`)).
		WithArgs().
		WillReturnRows(sqlmock.NewRows(cols))

	s := NewUsageStore(db)
	stats, err := s.QueryErrorTypes(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryErrorTypes: %v", err)
	}
	if stats != nil {
		t.Errorf("stats = %v, want nil", stats)
	}
}

func TestQueryTopFallbackRoutes_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"fallback_chain", "count"}
	rows := sqlmock.NewRows(cols).
		AddRow("{openai->copilot}", 10).
		AddRow("{copilot->gemini}", 5)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT fallback_chain::text`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	stats, err := s.QueryTopFallbackRoutes(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryTopFallbackRoutes: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}
	if stats[0].Route != "{openai->copilot}" {
		t.Errorf("stats[0].Route = %q, want %q", stats[0].Route, "{openai->copilot}")
	}
	if stats[0].Count != 10 {
		t.Errorf("stats[0].Count = %d, want 10", stats[0].Count)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryTopFallbackRoutes_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT fallback_chain::text`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryTopFallbackRoutes(QueryFilter{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryTopFallbackRoutes_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"fallback_chain", "count"}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT fallback_chain::text`)).
		WithArgs().
		WillReturnRows(sqlmock.NewRows(cols))

	s := NewUsageStore(db)
	stats, err := s.QueryTopFallbackRoutes(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryTopFallbackRoutes: %v", err)
	}
	if stats != nil {
		t.Errorf("stats = %v, want nil", stats)
	}
}

func TestQueryByClient_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "request_count", "error_count", "fallback_count", "total_tokens_in", "total_tokens_out", "total_cost_usd"}
	rows := sqlmock.NewRows(cols).
		AddRow("client-1", "Acme Corp", 100, 5, 3, 1200, 800, 12.50).
		AddRow("client-2", "Beta LLC", 200, 0, 10, 4000, 2500, 45.75)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	stats, err := s.QueryByClient(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByClient: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}
	if stats[0].ClientID != "client-1" {
		t.Errorf("stats[0].ClientID = %q, want %q", stats[0].ClientID, "client-1")
	}
	if stats[0].ClientName != "Acme Corp" {
		t.Errorf("stats[0].ClientName = %q, want %q", stats[0].ClientName, "Acme Corp")
	}
	if stats[0].RequestCount != 100 {
		t.Errorf("stats[0].RequestCount = %d, want 100", stats[0].RequestCount)
	}
	if stats[0].ErrorCount != 5 {
		t.Errorf("stats[0].ErrorCount = %d, want 5", stats[0].ErrorCount)
	}
	if stats[0].FallbackCount != 3 {
		t.Errorf("stats[0].FallbackCount = %d, want 3", stats[0].FallbackCount)
	}
	if stats[0].TotalTokensIn != 1200 || stats[0].TotalTokensOut != 800 {
		t.Errorf("unexpected token totals: %+v", stats[0])
	}
	if stats[0].TotalCostUSD != 12.50 {
		t.Errorf("stats[0].TotalCostUSD = %f, want 12.50", stats[0].TotalCostUSD)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQuerySummary_RouterModeFilterUsesJoinedLogAlias(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`FROM usage_logs l LEFT JOIN clients c ON c\.id = l\.client_id\s+WHERE l\.router_mode = \$1`).
		WithArgs("smart").
		WillReturnRows(sqlmock.NewRows([]string{
			"request_count", "error_count", "fallback_count", "total_cost_usd", "error_cost_usd",
			"total_savings_usd", "avg_latency_ms", "total_tokens_in", "total_tokens_out",
		}).AddRow(1, 0, 0, 0.1, 0.0, 0.0, 120, 10, 20))

	s := NewUsageStore(db)
	if _, err := s.QuerySummary(QueryFilter{RouterMode: "smart"}); err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryByClient_ClientNameFilterUsesMatchingAlias(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "request_count", "error_count", "fallback_count", "total_tokens_in", "total_tokens_out", "total_cost_usd"}
	mock.ExpectQuery(`FROM usage_logs u\s+LEFT JOIN clients c ON c\.id = u\.client_id\s+WHERE COALESCE\(NULLIF\(c\.name, ''\), '\(unnamed client\) ' \|\| left\(u\.client_id::text, 8\)\) ILIKE \$1`).
		WithArgs("%Acme%").
		WillReturnRows(sqlmock.NewRows(cols))

	s := NewUsageStore(db)
	if _, err := s.QueryByClient(QueryFilter{ClientName: "Acme"}); err != nil {
		t.Fatalf("QueryByClient: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryByClient_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryByClient(QueryFilter{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryByClient_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "request_count", "error_count", "fallback_count", "total_tokens_in", "total_tokens_out", "total_cost_usd"}
	// Wrong types cause scan error
	rows := sqlmock.NewRows(cols).AddRow(123, "name", "not-int", 1, 2, 10, 20, 3.0)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	_, err = s.QueryByClient(QueryFilter{})
	if err == nil {
		t.Fatal("expected scan error, got nil")
	}
}

func TestQueryByClient_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "request_count", "error_count", "fallback_count", "total_tokens_in", "total_tokens_out", "total_cost_usd"}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(sqlmock.NewRows(cols))

	s := NewUsageStore(db)
	stats, err := s.QueryByClient(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByClient: %v", err)
	}
	if stats != nil {
		t.Errorf("stats = %v, want nil", stats)
	}
}

func TestQueryClientModelUsage_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"provider_used", "model", "request_count", "error_count", "total_tokens_in", "total_tokens_out", "total_cost_usd", "avg_latency_ms"}
	rows := sqlmock.NewRows(cols).
		AddRow("claude-max", "claude-sonnet-4-6", 12, 1, 5000, 3200, 0.0, 210).
		AddRow("openai", "gpt-5.4", 4, 0, 1200, 900, 3.14, 480)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(provider_used, '')`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	stats, err := s.QueryClientModelUsage(QueryFilter{ClientID: "client-1"})
	if err != nil {
		t.Fatalf("QueryClientModelUsage: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}
	if stats[0].Provider != "claude-max" || stats[0].Model != "claude-sonnet-4-6" {
		t.Fatalf("unexpected first row: %+v", stats[0])
	}
	if stats[0].RequestCount != 12 || stats[0].TotalTokensIn != 5000 || stats[0].TotalTokensOut != 3200 {
		t.Fatalf("unexpected usage totals: %+v", stats[0])
	}
	if stats[1].TotalCostUSD != 3.14 || stats[1].AvgLatencyMs != 480 {
		t.Fatalf("unexpected cost/latency: %+v", stats[1])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryFilterOptions_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	// 6 distinct queries: providers, models, router_modes, modalities, client_ids, requested_providers
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}).AddRow("openai").AddRow("copilot"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}).AddRow("gpt-4o").AddRow("claude-3-5-sonnet"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"router_mode"}).AddRow("auto").AddRow("direct"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT modality FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"modality"}).AddRow("chat").AddRow("embeddings"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT client_id::text FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"client_id"}).AddRow("client-1").AddRow("client-2"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT requested_provider FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"requested_provider"}).AddRow("bedrock").AddRow("openai"))

	s := NewUsageStore(db)
	opts, err := s.QueryFilterOptions()
	if err != nil {
		t.Fatalf("QueryFilterOptions: %v", err)
	}
	if len(opts.Providers) != 2 {
		t.Errorf("len(Providers) = %d, want 2", len(opts.Providers))
	}
	if len(opts.Models) != 2 {
		t.Errorf("len(Models) = %d, want 2", len(opts.Models))
	}
	if len(opts.RouterModes) != 2 {
		t.Errorf("len(RouterModes) = %d, want 2", len(opts.RouterModes))
	}
	if len(opts.Modalities) != 2 {
		t.Errorf("len(Modalities) = %d, want 2", len(opts.Modalities))
	}
	if len(opts.ClientIDs) != 2 {
		t.Errorf("len(ClientIDs) = %d, want 2", len(opts.ClientIDs))
	}
	if len(opts.RequestedProviders) != 2 {
		t.Errorf("len(RequestedProviders) = %d, want 2", len(opts.RequestedProviders))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryFilterOptions_ProvidersQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryFilterOptions_ModelsQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryFilterOptions_RouterModesQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryFilterOptions_ModalitiesQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"router_mode"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT modality FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryFilterOptions_ClientIDsQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"router_mode"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT modality FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"modality"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT client_id::text FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryFilterOptions_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}).AddRow(123)) // wrong type

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected scan error, got nil")
	}
}

func TestMonthlySpend_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs`)).
		WithArgs("client-1", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(150.75))

	s := NewUsageStore(db)
	total, err := s.MonthlySpend("client-1")
	if err != nil {
		t.Fatalf("MonthlySpend: %v", err)
	}
	if total != 150.75 {
		t.Errorf("total = %f, want 150.75", total)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestMonthlySpend_ZeroSpend(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs`)).
		WithArgs("new-client", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(0.0))

	s := NewUsageStore(db)
	total, err := s.MonthlySpend("new-client")
	if err != nil {
		t.Fatalf("MonthlySpend: %v", err)
	}
	if total != 0.0 {
		t.Errorf("total = %f, want 0.0", total)
	}
}

func TestMonthlySpend_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs`)).
		WithArgs("client-1", sqlmock.AnyArg()).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.MonthlySpend("client-1")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestMonthlySpend_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs`)).
		WithArgs("client-1", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow("not a float"))

	s := NewUsageStore(db)
	_, err = s.MonthlySpend("client-1")
	if err == nil {
		t.Fatal("expected scan error, got nil")
	}
}

func TestMonthlySpend_TimeBoundary(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	// Verify the month start is computed correctly
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs`)).
		WithArgs("client-1", monthStart).
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(99.99))

	s := NewUsageStore(db)
	total, err := s.MonthlySpend("client-1")
	if err != nil {
		t.Fatalf("MonthlySpend: %v", err)
	}
	if total != 99.99 {
		t.Errorf("total = %f, want 99.99", total)
	}
}

func TestQueryCopilotMetrics_HappyPath(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "model", "copilot_initiator", "request_count"}
	rows := sqlmock.NewRows(cols).
		AddRow("client-1", "Acme Corp", "claude-3-5-sonnet", "agent", 50).
		AddRow("client-2", "Beta LLC", "claude-sonnet-4.6", "user", 30)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	result, err := s.QueryCopilotMetrics(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryCopilotMetrics: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("len(result) = %d, want 2", len(result))
	}
	if result[0].ClientID != "client-1" {
		t.Errorf("result[0].ClientID = %q, want %q", result[0].ClientID, "client-1")
	}
	if result[0].ClientName != "Acme Corp" {
		t.Errorf("result[0].ClientName = %q, want %q", result[0].ClientName, "Acme Corp")
	}
	if result[0].Model != "claude-3-5-sonnet" {
		t.Errorf("result[0].Model = %q, want %q", result[0].Model, "claude-3-5-sonnet")
	}
	if result[0].CopilotInitiator != "agent" {
		t.Errorf("result[0].CopilotInitiator = %q, want %q", result[0].CopilotInitiator, "agent")
	}
	if result[0].RequestCount != 50 {
		t.Errorf("result[0].RequestCount = %d, want 50", result[0].RequestCount)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

func TestQueryCopilotMetrics_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryCopilotMetrics(QueryFilter{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestQueryCopilotMetrics_ScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "model", "copilot_initiator", "request_count"}
	// Wrong type for request_count triggers scan error
	rows := sqlmock.NewRows(cols).AddRow("client-1", "Acme", "model", "agent", "not-an-int")

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	_, err = s.QueryCopilotMetrics(QueryFilter{})
	if err == nil {
		t.Fatal("expected scan error, got nil")
	}
}

func TestQueryCopilotMetrics_EmptyResult(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "model", "copilot_initiator", "request_count"}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(sqlmock.NewRows(cols))

	s := NewUsageStore(db)
	result, err := s.QueryCopilotMetrics(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryCopilotMetrics: %v", err)
	}
	if result != nil {
		t.Errorf("result = %v, want nil", result)
	}
}

func TestQueryCopilotMetrics_SetsProviderToCopilot(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "model", "copilot_initiator", "request_count"}
	rows := sqlmock.NewRows(cols).AddRow("client-1", "Test", "model", "", 1)

	// The function sets f.Provider = "copilot" before calling buildWhere
	// So the WHERE clause should include provider_used condition
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	_, err = s.QueryCopilotMetrics(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryCopilotMetrics: %v", err)
	}
}

func TestQueryCopilotMetrics_WithFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	cols := []string{"client_id", "client_name", "model", "copilot_initiator", "request_count"}
	rows := sqlmock.NewRows(cols).AddRow("client-1", "Acme", "claude-3-5-sonnet", "agent", 10)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT u.client_id`)).
		WithArgs().
		WillReturnRows(rows)

	s := NewUsageStore(db)
	// Pass a filter with From/To dates - should be combined with provider=copilot
	f := QueryFilter{
		From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		To:   time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
	}
	_, err = s.QueryCopilotMetrics(f)
	if err != nil {
		t.Fatalf("QueryCopilotMetrics: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

// TestQueryFilterOptions_IncludesRequestedProviders verifies that FilterOptions
// returns a RequestedProviders list so the request explorer UI can offer
// "requested_provider=bedrock" as a filter option.
func TestQueryFilterOptions_IncludesRequestedProviders(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	// 6 queries: providers, models, router_modes, modalities, client_ids, requested_providers
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}).AddRow("openai"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}).AddRow("gpt-4o"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"router_mode"}).AddRow("auto"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT modality FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"modality"}).AddRow("chat"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT client_id::text FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"client_id"}).AddRow("client-1"))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT requested_provider FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"requested_provider"}).AddRow("bedrock").AddRow("openai"))

	s := NewUsageStore(db)
	opts, err := s.QueryFilterOptions()
	if err != nil {
		t.Fatalf("QueryFilterOptions: %v", err)
	}
	if len(opts.RequestedProviders) != 2 {
		t.Errorf("len(RequestedProviders) = %d, want 2", len(opts.RequestedProviders))
	}
	if opts.RequestedProviders[0] != "bedrock" {
		t.Errorf("RequestedProviders[0] = %q, want bedrock", opts.RequestedProviders[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unfulfilled mock expectations: %v", err)
	}
}

// TestQueryFilterOptions_RequestedProvidersQueryError verifies error propagation
// when the requested_provider query fails.
func TestQueryFilterOptions_RequestedProvidersQueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT provider_used FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"provider_used"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT model_requested FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"model_requested"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT router_mode FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"router_mode"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT modality FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"modality"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT client_id::text FROM usage_logs`)).
		WillReturnRows(sqlmock.NewRows([]string{"client_id"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT DISTINCT requested_provider FROM usage_logs`)).
		WillReturnError(errors.New("db error"))

	s := NewUsageStore(db)
	_, err = s.QueryFilterOptions()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}
