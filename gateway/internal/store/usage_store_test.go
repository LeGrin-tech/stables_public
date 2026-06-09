package store

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestUsageStoreInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	log := &models.UsageLog{
		RequestID:               "req-123",
		RootRequestID:           "root-456",
		ChainID:                 "chain-789",
		ClientID:                "client-1",
		RequestedProvider:       "openai",
		RoutedProvider:          "openai",
		ProviderUsed:            "openai",
		ModelRequested:          "gpt-4o",
		ModelRouted:             "gpt-4o",
		ModelActual:             "gpt-4o",
		Operation:               "completion",
		Modality:                "chat",
		IsPaid:                  true,
		TokensInput:             100,
		TokensOutput:            200,
		CostUSD:                 0.02,
		LatencyMs:               500,
		StatusCode:              200,
		HadThinking:             false,
		FallbackChain:           []string{},
		BillingMode:             "openai_api",
		CostTruthSource:         "local_estimate",
		ObservabilityConfidence: "reliable",
		RouterMode:              "auto",
		HasToolUse:              false,
		ToolCallCount:           0,
		AttemptSeq:              1,
		CacheReadTokens:         0,
		CacheWriteTokens:        0,
	}

	// Note: emptyIfEmpty returns "" for blank strings, not nil
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO usage_logs`)).WithArgs(
		log.RequestID, log.RootRequestID, log.ChainID, log.ClientID,
		log.RequestedProvider, log.RoutedProvider, log.ProviderUsed,
		log.ModelRequested, log.ModelRouted, log.ModelActual, log.Operation, log.Modality, nil, nil, nil,
		log.IsPaid, log.TokensInput, log.TokensOutput, log.CostUSD,
		log.LatencyMs, log.StatusCode, nil, log.HadThinking, pq.Array(log.FallbackChain),
		log.BillingMode, log.CostTruthSource, log.ObservabilityConfidence,
		0.0, "", "{}", "", 0.0, "", "", 0, log.RouterMode, "", log.HasToolUse, log.ToolCallCount, nil, log.AttemptSeq, nil, log.CacheReadTokens, log.CacheWriteTokens, nil, nil, nil, nil,
	).WillReturnResult(sqlmock.NewResult(1, 1))

	if err := store.Insert(log); err != nil {
		t.Fatalf("Insert: %v", err)
	}
}

func TestUsageStoreInsertError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	log := &models.UsageLog{
		RequestID:               "req-fail",
		ProviderUsed:            "openai",
		ModelRequested:          "gpt-4o",
		ModelActual:             "gpt-4o",
		IsPaid:                  true,
		TokensInput:             10,
		TokensOutput:            20,
		CostUSD:                 0.01,
		LatencyMs:               100,
		StatusCode:              500,
		HadThinking:             false,
		BillingMode:             "openai_api",
		CostTruthSource:         "local_estimate",
		ObservabilityConfidence: "reliable",
		RouterMode:              "auto",
		HasToolUse:              false,
		ToolCallCount:           0,
		AttemptSeq:              1,
		CacheReadTokens:         0,
		CacheWriteTokens:        0,
	}

	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO usage_logs`)).WillReturnError(errors.New("insert failed"))

	err = store.Insert(log)
	if err == nil {
		t.Fatal("Insert: expected error, got nil")
	}
}

func TestUsageStoreInsert_FKViolationMentionsClientID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	log := &models.UsageLog{
		RequestID:               "req-fk",
		RootRequestID:           "root-fk",
		ChainID:                 "chain-fk",
		ClientID:                "550e8400-e29b-41d4-a716-446655440000",
		ProviderUsed:            "openai",
		ModelRouted:             "openai/gpt-5.5",
		IsPaid:                  true,
		BillingMode:             "openai_api",
		CostTruthSource:         "local_estimate",
		ObservabilityConfidence: "reliable",
		RouterMode:              "auto",
		AttemptSeq:              1,
	}

	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO usage_logs`)).
		WillReturnError(&pq.Error{Code: "23503", Constraint: "usage_logs_client_id_fkey"})

	err = store.Insert(log)
	if err == nil {
		t.Fatal("expected FK error, got nil")
	}
	if !strings.Contains(err.Error(), "client_id") || !strings.Contains(err.Error(), log.ClientID) {
		t.Fatalf("error = %q, want client_id and real client ID", err.Error())
	}
}

func TestUsageStoreQuery(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-1", "root-1", "chain-1", "client-1",
		"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
		"", "", "", true, 100, 200, 0.02, 500, 200, "", false,
		"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
		"auto", "", false, 0, "", 1, "", 0, 0, "", "", "", "", now)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs("client-1", 50).WillReturnRows(rows)

	logs, err := store.Query("client-1", 50)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("len(logs) = %d, want 1", len(logs))
	}
	if logs[0].RequestID != "req-1" {
		t.Errorf("logs[0].RequestID = %q, want req-1", logs[0].RequestID)
	}
}

func TestUsageStoreQueryFiltered(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-1", "root-1", "chain-1", "client-1",
		"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
		"", "", "", true, 100, 200, 0.02, 500, 200, "", false,
		"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
		"auto", "", false, 0, "", 1, "", 0, 0, "", "", "", "", now)

	bTrue := true
	f := QueryFilter{
		ClientID:   "client-1",
		From:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		To:         time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC),
		Limit:      100,
		Provider:   "openai",
		Model:      "gpt-4o",
		Status:     "success",
		RouterMode: "auto",
		HasToolUse: &bTrue,
		SortBy:     "created_at",
		SortDir:    "desc",
	}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs().WillReturnRows(rows)

	logs, err := store.QueryFiltered(f)
	if err != nil {
		t.Fatalf("QueryFiltered: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("len(logs) = %d, want 1", len(logs))
	}
}

func TestUsageStoreQueryFiltered_DefaultLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)

	// Test limit > 500 gets capped to 50
	f := QueryFilter{Limit: 1000}
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs(50).WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "request_id", "root_request_id", "chain_id", "client_id",
			"requested_provider", "routed_provider", "provider_used",
			"model_requested", "model_routed", "model_actual", "operation", "modality",
			"integration_path", "auth_source", "upstream_host",
			"is_paid", "tokens_input", "tokens_output", "cost_usd",
			"latency_ms", "status_code", "error_message", "had_thinking",
			"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
			"projected_savings_usd", "strategy_confidence", "provider_observability_json",
			"router_mode", "smart_strategy",
			"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
			"cache_status", "cache_read_tokens", "cache_write_tokens",
			"copilot_initiator", "agent_name", "agent_role", "evo_context",
			"created_at",
		}))

	_, err = store.QueryFiltered(f)
	if err != nil {
		t.Fatalf("QueryFiltered: %v", err)
	}
}

func TestUsageStoreQueryFiltered_Error(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Limit: 50}

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WillReturnError(errors.New("query error"))

	_, err = store.QueryFiltered(f)
	if err == nil {
		t.Fatal("QueryFiltered: expected error, got nil")
	}
}

func TestUsageStoreQueryPaginated(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-1", "root-1", "chain-1", "client-1",
		"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
		"", "", "", true, 100, 200, 0.02, 500, 200, "", false,
		"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
		"auto", "", false, 0, "", 1, "", 0, 0, "", "", "", "", now)

	f := QueryFilter{Limit: 25, Offset: 0}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*)")).WithArgs().WillReturnRows(
		sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs().WillReturnRows(rows)

	result, err := store.QueryPaginated(f)
	if err != nil {
		t.Fatalf("QueryPaginated: %v", err)
	}
	if result.Total != 1 {
		t.Errorf("Total = %d, want 1", result.Total)
	}
	if len(result.Items) != 1 {
		t.Errorf("len(Items) = %d, want 1", len(result.Items))
	}
}

func TestUsageStoreQueryPaginated_CoalescesNullableDashboardFields(t *testing.T) {
	now := time.Now()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(expectedSQL, actualSQL string) error {
			if strings.Contains(expectedSQL, "SELECT nullable dashboard fields") {
				for _, want := range []string{
					"COALESCE(l.model_requested,'')",
					"COALESCE(l.model_actual,'')",
					"COALESCE(l.tokens_input,0)",
					"COALESCE(l.tokens_output,0)",
					"COALESCE(l.cost_usd,0)",
					"COALESCE(l.latency_ms,0)",
					"COALESCE(l.status_code,0)",
					"COALESCE(l.had_thinking,false)",
					"COALESCE(l.cache_read_tokens,0)",
					"COALESCE(l.cache_write_tokens,0)",
				} {
					if !strings.Contains(actualSQL, want) {
						return errors.New("query does not coalesce nullable dashboard field: " + want)
					}
				}
			}
			return nil
		},
	)))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	mock.ExpectQuery("SELECT COUNT(*)").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(
		1, "req-null", "root-null", "chain-null", "",
		"", "", "openai",
		"", "", "", "", "",
		"", "", "",
		true, nil, nil, nil,
		nil, nil, "", nil,
		"{}", "unknown", "none", "unknown",
		0.0, "", "{}",
		"direct", "",
		false, 0, "", 0,
		"", nil, nil,
		"", "", "", "",
		now,
	)
	mock.ExpectQuery("SELECT nullable dashboard fields").WillReturnRows(rows)

	result, err := store.QueryPaginated(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryPaginated: %v", err)
	}
	if len(result.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(result.Items))
	}
	got := result.Items[0]
	if got.TokensInput != 0 || got.TokensOutput != 0 || got.CostUSD != 0 || got.HadThinking {
		t.Fatalf("nullable usage defaults = tokens_in:%d tokens_out:%d cost:%f thinking:%t, want zero/false", got.TokensInput, got.TokensOutput, got.CostUSD, got.HadThinking)
	}
	if got.CacheReadTokens != 0 || got.CacheWriteTokens != 0 {
		t.Fatalf("nullable cache token defaults = read:%d write:%d, want zero", got.CacheReadTokens, got.CacheWriteTokens)
	}
}

func TestUsageStoreQueryFiltered_ScansAdvisoryColumns(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(requireAdvisoryAliases)))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	mock.ExpectQuery("SELECT advisory aliases").WillReturnRows(advisoryUsageRows())

	logs, err := store.QueryFiltered(QueryFilter{Limit: 10})
	if err != nil {
		t.Fatalf("QueryFiltered: %v", err)
	}
	assertAdvisoryUsageLog(t, logs[0])
}

func TestUsageStoreGetByRequestID_ScansAdvisoryColumns(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(requireAdvisoryAliases)))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	mock.ExpectQuery("SELECT advisory aliases").WithArgs("req-advisory").WillReturnRows(advisoryUsageRows())

	log, err := store.GetByRequestID("req-advisory")
	if err != nil {
		t.Fatalf("GetByRequestID: %v", err)
	}
	if log == nil {
		t.Fatal("GetByRequestID returned nil")
	}
	assertAdvisoryUsageLog(t, *log)
}

func requireAdvisoryAliases(expectedSQL, actualSQL string) error {
	if expectedSQL != "SELECT advisory aliases" {
		return nil
	}
	for _, want := range []string{
		"COALESCE(l.advisory_complexity,'') AS advisory_complexity",
		"COALESCE(l.advisory_score,0) AS advisory_score",
		"COALESCE(l.advisory_recommended_provider,'') AS advisory_recommended_provider",
		"COALESCE(l.advisory_recommended_model,'') AS advisory_recommended_model",
		"COALESCE(l.advisory_incompatible_skipped_count,0) AS advisory_incompatible_skipped_count",
	} {
		if !strings.Contains(actualSQL, want) {
			return errors.New("query missing advisory alias: " + want)
		}
	}
	return nil
}

func advisoryUsageRows() *sqlmock.Rows {
	now := time.Now().UTC()
	return sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"client_name", "requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"advisory_complexity", "advisory_score", "advisory_recommended_provider", "advisory_recommended_model", "advisory_incompatible_skipped_count",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-advisory", "root-advisory", "chain-advisory", "client-1",
		"client", "openai", "opencode", "copilot",
		"smart/advisory", "copilot/claude-sonnet-4.6", "copilot/claude-sonnet-4.6", "chat.completions", "text",
		"", "", "", false, 100, 200, 0.02,
		500, 200, "", false, "{}", "subscription", "provider", "reliable",
		0.03, "approximate", "{}", "reasoning", 0.9, "opencode", "minimax/minimax-m2.5", 2,
		"smart", "advisory", false, 0, "", 1, "", 0, 0, "", "", "", "", now)
}

func assertAdvisoryUsageLog(t *testing.T, log models.UsageLog) {
	t.Helper()
	if log.AdvisoryComplexity != "reasoning" || log.AdvisoryScore != 0.9 {
		t.Fatalf("advisory complexity/score = %q/%f", log.AdvisoryComplexity, log.AdvisoryScore)
	}
	if log.AdvisoryRecommendedProvider != "opencode" || log.AdvisoryRecommendedModel != "minimax/minimax-m2.5" {
		t.Fatalf("advisory recommendation = %q/%q", log.AdvisoryRecommendedProvider, log.AdvisoryRecommendedModel)
	}
	if log.AdvisoryIncompatibleSkippedCount != 2 {
		t.Fatalf("advisory skipped count = %d, want 2", log.AdvisoryIncompatibleSkippedCount)
	}
}

func TestUsageStoreQueryPaginated_CountError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Limit: 25, Offset: 0}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*)")).WillReturnError(errors.New("count error"))

	_, err = store.QueryPaginated(f)
	if err == nil {
		t.Fatal("QueryPaginated: expected error from count, got nil")
	}
}

func TestUsageStoreQueryPaginated_QueryError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Limit: 25, Offset: 0}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*)")).WithArgs().WillReturnRows(
		sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WillReturnError(errors.New("query error"))

	_, err = store.QueryPaginated(f)
	if err == nil {
		t.Fatal("QueryPaginated: expected error from query, got nil")
	}
}

func TestUsageStoreQueryPaginated_DefaultLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Limit: 0}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*)")).WithArgs().WillReturnRows(
		sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs(25, 0).WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "request_id", "root_request_id", "chain_id", "client_id",
			"requested_provider", "routed_provider", "provider_used",
			"model_requested", "model_routed", "model_actual", "operation", "modality",
			"integration_path", "auth_source", "upstream_host",
			"is_paid", "tokens_input", "tokens_output", "cost_usd",
			"latency_ms", "status_code", "error_message", "had_thinking",
			"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
			"projected_savings_usd", "strategy_confidence", "provider_observability_json",
			"router_mode", "smart_strategy",
			"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
			"cache_status", "cache_read_tokens", "cache_write_tokens",
			"copilot_initiator", "agent_name", "agent_role", "evo_context",
			"created_at",
		}))

	result, err := store.QueryPaginated(f)
	if err != nil {
		t.Fatalf("QueryPaginated: %v", err)
	}
	if result.Total != 0 {
		t.Errorf("Total = %d, want 0", result.Total)
	}
}

func TestUsageStoreQueryPaginated_NegativeOffset(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Limit: 25, Offset: -5}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COUNT(*)")).WithArgs().WillReturnRows(
		sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs(25, 0).WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "request_id", "root_request_id", "chain_id", "client_id",
			"requested_provider", "routed_provider", "provider_used",
			"model_requested", "model_routed", "model_actual", "operation", "modality",
			"integration_path", "auth_source", "upstream_host",
			"is_paid", "tokens_input", "tokens_output", "cost_usd",
			"latency_ms", "status_code", "error_message", "had_thinking",
			"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
			"projected_savings_usd", "strategy_confidence", "provider_observability_json",
			"router_mode", "smart_strategy",
			"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
			"cache_status", "cache_read_tokens", "cache_write_tokens",
			"copilot_initiator", "agent_name", "agent_role", "evo_context",
			"created_at",
		}))

	_, err = store.QueryPaginated(f)
	if err != nil {
		t.Fatalf("QueryPaginated with negative offset: %v", err)
	}
}

func TestUsageStoreGetByRequestID(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-123", "root-456", "chain-789", "client-1",
		"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
		"", "", "", true, 100, 200, 0.02, 500, 200, "", false,
		"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
		"auto", "", false, 0, "", 1, "", 0, 0, "", "", "", "", now)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs("req-123").WillReturnRows(rows)

	log, err := store.GetByRequestID("req-123")
	if err != nil {
		t.Fatalf("GetByRequestID: %v", err)
	}
	if log == nil {
		t.Fatal("GetByRequestID: expected log, got nil")
	}
	if log.RequestID != "req-123" {
		t.Errorf("RequestID = %q, want req-123", log.RequestID)
	}
}

func TestUsageStoreGetByRequestID_NotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs("nonexistent").WillReturnRows(
		sqlmock.NewRows([]string{
			"id", "request_id", "root_request_id", "chain_id", "client_id",
			"requested_provider", "routed_provider", "provider_used",
			"model_requested", "model_routed", "model_actual", "operation", "modality",
			"integration_path", "auth_source", "upstream_host",
			"is_paid", "tokens_input", "tokens_output", "cost_usd",
			"latency_ms", "status_code", "error_message", "had_thinking",
			"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
			"projected_savings_usd", "strategy_confidence", "provider_observability_json",
			"router_mode", "smart_strategy",
			"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
			"cache_status", "cache_read_tokens", "cache_write_tokens",
			"copilot_initiator", "agent_name", "agent_role", "evo_context",
			"created_at",
		}))

	log, err := store.GetByRequestID("nonexistent")
	if err != nil {
		t.Fatalf("GetByRequestID: unexpected error: %v", err)
	}
	if log != nil {
		t.Errorf("GetByRequestID: expected nil, got %+v", log)
	}
}

func TestUsageStoreGetByRequestID_Error(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WillReturnError(errors.New("query error"))

	_, err = store.GetByRequestID("req-123")
	if err == nil {
		t.Fatal("GetByRequestID: expected error, got nil")
	}
}

func TestUsageStoreQueryChain(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "request_id", "root_request_id", "chain_id", "client_id",
		"requested_provider", "routed_provider", "provider_used",
		"model_requested", "model_routed", "model_actual", "operation", "modality",
		"integration_path", "auth_source", "upstream_host",
		"is_paid", "tokens_input", "tokens_output", "cost_usd",
		"latency_ms", "status_code", "error_message", "had_thinking",
		"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
		"projected_savings_usd", "strategy_confidence", "provider_observability_json",
		"router_mode", "smart_strategy",
		"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
		"cache_status", "cache_read_tokens", "cache_write_tokens",
		"copilot_initiator", "agent_name", "agent_role", "evo_context",
		"created_at",
	}).AddRow(1, "req-1", "root-1", "chain-1", "client-1",
		"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
		"", "", "", true, 100, 200, 0.02, 500, 200, "", false,
		"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
		"auto", "", false, 0, "", 1, "", 0, 0, "", "", "", "", now).
		AddRow(2, "req-2", "root-1", "chain-1", "client-1",
			"openai", "", "openai", "gpt-4o", "", "gpt-4o", "", "chat",
			"", "", "", true, 150, 250, 0.03, 600, 200, "", false,
			"{}", "openai_api", "local_estimate", "reliable", 0.0, "", "{}",
			"auto", "", false, 0, "", 2, "", 0, 0, "", "", "", "", now)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WithArgs("root-1").WillReturnRows(rows)

	logs, err := store.QueryChain("root-1")
	if err != nil {
		t.Fatalf("QueryChain: %v", err)
	}
	if len(logs) != 2 {
		t.Fatalf("len(logs) = %d, want 2", len(logs))
	}
}

func TestUsageStoreQueryChain_Error(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT`)).WillReturnError(errors.New("query error"))

	_, err = store.QueryChain("root-1")
	if err == nil {
		t.Fatal("QueryChain: expected error, got nil")
	}
}

// SECTION: Helper function tests

func TestNilIfEmpty(t *testing.T) {
	tests := []struct {
		input    string
		expected interface{}
	}{
		{"", nil},
		{"  ", nil},
		{"hello", "hello"},
		{" hello ", " hello "},
	}
	for _, tt := range tests {
		got := nilIfEmpty(tt.input)
		if got != tt.expected {
			t.Errorf("nilIfEmpty(%q) = %v, want %v", tt.input, got, tt.expected)
		}
	}
}

func TestEmptyIfEmpty(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"", ""},
		{"  ", ""},
		{"hello", "hello"},
		{" hello ", " hello "},
	}
	for _, tt := range tests {
		got := emptyIfEmpty(tt.input)
		if got != tt.expected {
			t.Errorf("emptyIfEmpty(%q) = %v, want %v", tt.input, got, tt.expected)
		}
	}
}

// SECTION: Existing helper tests

func TestBuildWhere_Empty(t *testing.T) {
	where, args, idx := buildWhere(QueryFilter{})
	if where != "" {
		t.Errorf("where = %q, want empty", where)
	}
	if len(args) != 0 {
		t.Errorf("args = %v, want empty", args)
	}
	if idx != 1 {
		t.Errorf("idx = %d, want 1", idx)
	}
}

func TestBuildWhere_AllFilters(t *testing.T) {
	bTrue := true
	bFalse := false
	f := QueryFilter{
		ClientID:          "client-1",
		From:              time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		To:                time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Provider:          "openai",
		RequestedProvider: "copilot",
		Model:             "gpt-4",
		Status:            "error",
		RouterMode:        "auto",
		HasToolUse:        &bTrue,
		UsedFallback:      &bFalse,
		Modality:          "chat",
		Operation:         "completion",
	}

	where, args, _ := buildWhere(f)
	if !strings.HasPrefix(where, " WHERE ") {
		t.Errorf("where should start with WHERE, got %q", where)
	}
	// client_id, from, to, provider, requested_provider, model, router_mode, has_tool_use, modality, operation = 10 parameterized + 2 literal (status, used_fallback)
	if len(args) != 10 {
		t.Errorf("args count = %d, want 10", len(args))
	}
	if !strings.Contains(where, "error_message IS NOT NULL") {
		t.Error("status=error should add error_message condition")
	}
	if !strings.Contains(where, "fallback_chain IS NULL") {
		t.Error("used_fallback=false should add fallback_chain NULL condition")
	}
}

func TestBuildWhere_StatusSuccess(t *testing.T) {
	where, _, _ := buildWhere(QueryFilter{Status: "success"})
	if !strings.Contains(where, "l.error_message IS NULL OR l.error_message = ''") {
		t.Errorf("status=success should filter for no error, got %q", where)
	}
}

func TestBuildWhere_ClientNameUsesSafeFallback(t *testing.T) {
	where, args, _ := buildWhere(QueryFilter{ClientName: "marshal"})
	if len(args) != 1 || args[0] != "%marshal%" {
		t.Fatalf("args = %#v, want client name ILIKE pattern", args)
	}
	if !strings.Contains(where, "(unnamed client)") || !strings.Contains(where, "c.name") {
		t.Fatalf("client_name filter should include client name and unnamed fallback, got %s", where)
	}
}

func TestBuildWhere_QuerySearchesExplorerFields(t *testing.T) {
	where, args, idx := buildWhere(QueryFilter{Query: "api key"})

	if len(args) != 1 || args[0] != "%api key%" {
		t.Fatalf("args = %#v, want single ILIKE pattern", args)
	}
	if idx != 2 {
		t.Fatalf("idx = %d, want 2", idx)
	}
	for _, want := range []string{
		"error_message ILIKE $1",
		"request_id ILIKE $1",
		"root_request_id ILIKE $1",
		"chain_id ILIKE $1",
		"client_id::text ILIKE $1",
		"provider_used ILIKE $1",
		"requested_provider ILIKE $1",
		"routed_provider ILIKE $1",
		"model_requested ILIKE $1",
		"model_routed ILIKE $1",
		"model_actual ILIKE $1",
		"COALESCE(c.name, '') ILIKE $1",
	} {
		if !strings.Contains(where, want) {
			t.Errorf("where missing %q: %s", want, where)
		}
	}
}

func TestUsageStoreQueryPaginated_QueryFilter(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewUsageStore(db)
	f := QueryFilter{Query: "timeout", Limit: 25, Offset: 0}

	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FROM usage_logs l LEFT JOIN clients c ON c.id = l.client_id WHERE .*ILIKE \\$1").
		WithArgs("%timeout%").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT .* FROM usage_logs l LEFT JOIN clients c ON c.id = l.client_id WHERE .*ILIKE \\$1.*LIMIT \\$2 OFFSET \\$3").
		WithArgs("%timeout%", 25, 0).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "request_id", "root_request_id", "chain_id", "client_id",
			"requested_provider", "routed_provider", "provider_used",
			"model_requested", "model_routed", "model_actual", "operation", "modality",
			"integration_path", "auth_source", "upstream_host",
			"is_paid", "tokens_input", "tokens_output", "cost_usd",
			"latency_ms", "status_code", "error_message", "had_thinking",
			"fallback_chain", "billing_mode", "cost_truth_source", "observability_confidence",
			"projected_savings_usd", "strategy_confidence", "provider_observability_json",
			"router_mode", "smart_strategy",
			"has_tool_use", "tool_call_count", "tool_choice", "attempt_seq",
			"cache_status", "cache_read_tokens", "cache_write_tokens",
			"copilot_initiator", "agent_name", "agent_role", "evo_context",
			"created_at",
		}))

	result, err := store.QueryPaginated(f)
	if err != nil {
		t.Fatalf("QueryPaginated: %v", err)
	}
	if result.Total != 0 || len(result.Items) != 0 {
		t.Fatalf("result = %#v, want empty page", result)
	}
}

func TestOrderClause(t *testing.T) {
	tests := []struct {
		sortBy, sortDir, want string
	}{
		{"", "", "l.created_at DESC"},
		{"latency_ms", "asc", "l.latency_ms ASC"},
		{"cost_usd", "desc", "l.cost_usd DESC"},
		{"unknown_col", "asc", "l.created_at ASC"},
		{"tokens", "", "l.tokens_input + l.tokens_output DESC"},
	}
	for _, tt := range tests {
		got := orderClause(tt.sortBy, tt.sortDir)
		if got != tt.want {
			t.Errorf("orderClause(%q, %q) = %q, want %q", tt.sortBy, tt.sortDir, got, tt.want)
		}
	}
}

func TestAllowedSortColumns_CoverageGuard(t *testing.T) {
	expected := []string{"created_at", "latency_ms", "cost_usd", "tokens", "provider", "model", "status"}
	for _, col := range expected {
		if _, ok := allowedSortColumns[col]; !ok {
			t.Errorf("missing sort column %q", col)
		}
	}
}

func TestEmptyJSONIfEmpty(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"", "{}"},
		{"  ", "{}"},
		{"{}", "{}"},
		{`{"key":"value"}`, `{"key":"value"}`},
	}
	for _, tt := range tests {
		got := emptyJSONIfEmpty(tt.input)
		if got != tt.want {
			t.Errorf("emptyJSONIfEmpty(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
