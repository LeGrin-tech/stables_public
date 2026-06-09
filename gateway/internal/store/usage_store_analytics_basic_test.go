package store

import (
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func insertTestLog(t *testing.T, conn *sql.DB, log *models.UsageLog) {
	t.Helper()
	log.ClientID = "analytics-basic-test"
	if err := NewUsageStore(conn).Insert(log); err != nil {
		t.Fatalf("insert: %v", err)
	}
}

// SECTION: QuerySummary tests

func TestQuerySummary_Empty(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	summary, err := s.QuerySummary(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}
	if summary.RequestCount != 0 {
		t.Errorf("RequestCount = %d, want 0", summary.RequestCount)
	}
}

func TestQuerySummary_WithData(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	insertTestLog(t, conn, &models.UsageLog{
		RequestID:      "summary-req-1",
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4",
		CostUSD:        0.05,
		LatencyMs:      200,
		TokensInput:    100,
		TokensOutput:   50,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:      "summary-req-2",
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4",
		CostUSD:        0.03,
		LatencyMs:      150,
		TokensInput:    80,
		TokensOutput:   40,
		ErrorMessage:   "rate limited",
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:           "summary-req-3",
		ProviderUsed:        "anthropic",
		ModelRequested:      "claude-3",
		CostUSD:             0.10,
		LatencyMs:           300,
		TokensInput:         200,
		TokensOutput:        100,
		FallbackChain:       []string{"openai"},
		ProjectedSavingsUSD: 0.02,
	})

	summary, err := s.QuerySummary(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}
	if summary.RequestCount != 3 {
		t.Errorf("RequestCount = %d, want 3", summary.RequestCount)
	}
	if summary.ErrorCount != 1 {
		t.Errorf("ErrorCount = %d, want 1", summary.ErrorCount)
	}
	if summary.FallbackCount != 1 {
		t.Errorf("FallbackCount = %d, want 1", summary.FallbackCount)
	}
	if summary.TotalCostUSD != 0.18 {
		t.Errorf("TotalCostUSD = %v, want 0.18", summary.TotalCostUSD)
	}
	if summary.ErrorCostUSD != 0.03 {
		t.Errorf("ErrorCostUSD = %v, want 0.03", summary.ErrorCostUSD)
	}
	if summary.TotalSavingsUSD != 0.02 {
		t.Errorf("TotalSavingsUSD = %v, want 0.02", summary.TotalSavingsUSD)
	}
	if summary.AvgLatencyMs != 216 { // (200+150+300)/3 = 216
		t.Errorf("AvgLatencyMs = %d, want 216", summary.AvgLatencyMs)
	}
	if summary.TotalTokensIn != 380 {
		t.Errorf("TotalTokensIn = %d, want 380", summary.TotalTokensIn)
	}
	if summary.TotalTokensOut != 190 {
		t.Errorf("TotalTokensOut = %d, want 190", summary.TotalTokensOut)
	}
}

func TestQuerySummary_FilteredByClient(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	insertTestLog(t, conn, &models.UsageLog{
		RequestID:      "summary-client-a",
		ClientID:       "client-a",
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4",
		CostUSD:        0.05,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:      "summary-client-b",
		ClientID:       "client-b",
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4",
		CostUSD:        0.10,
	})

	summary, err := s.QuerySummary(QueryFilter{ClientID: "client-a"})
	if err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}
	if summary.RequestCount != 1 {
		t.Errorf("RequestCount = %d, want 1", summary.RequestCount)
	}
	if summary.TotalCostUSD != 0.05 {
		t.Errorf("TotalCostUSD = %v, want 0.05", summary.TotalCostUSD)
	}
}

func TestQuerySummary_QualifiesUsageColumnsWhenClientsJoined(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	clientID := "550e8400-e29b-41d4-a716-446655440000"
	_, err := conn.Exec(`
		INSERT INTO clients (id, name, api_key_hash, api_key_prefix, fallback_chain)
		VALUES ($1, '', 'summary-join-hash', 'sumjoin', '["openai"]')
		ON CONFLICT (id) DO UPDATE SET name = '', fallback_chain = '["openai"]'`, clientID)
	if err != nil {
		t.Fatalf("insert client: %v", err)
	}
	t.Cleanup(func() {
		conn.Exec("DELETE FROM usage_logs WHERE request_id LIKE 'summary-join-%'")
		conn.Exec("DELETE FROM clients WHERE id = $1", clientID)
	})

	insertedAt := time.Now().UTC()
	if err := s.Insert(&models.UsageLog{
		RequestID:      "summary-join-tool-zero-tokens",
		RootRequestID:  "summary-join-tool-zero-tokens",
		ChainID:        "summary-join-tool-zero-tokens",
		ClientID:       clientID,
		ProviderUsed:   "copilot",
		ModelRequested: "claude-sonnet-4.6",
		RouterMode:     "smart",
		HasToolUse:     true,
		ToolCallCount:  63,
		TokensInput:    0,
		TokensOutput:   0,
		LatencyMs:      120,
	}); err != nil {
		t.Fatalf("insert tool log: %v", err)
	}
	if err := s.Insert(&models.UsageLog{
		RequestID:      "summary-join-fallback",
		RootRequestID:  "summary-join-fallback",
		ChainID:        "summary-join-fallback",
		ClientID:       clientID,
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4o",
		RouterMode:     "smart",
		FallbackChain:  []string{"copilot"},
		TokensInput:    10,
		TokensOutput:   5,
		LatencyMs:      80,
	}); err != nil {
		t.Fatalf("insert fallback log: %v", err)
	}

	summary, err := s.QuerySummary(QueryFilter{
		ClientName: "unnamed client",
		RouterMode: "smart",
		From:       insertedAt.Add(-time.Minute),
		To:         insertedAt.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("QuerySummary should tolerate clients fallback_chain join ambiguity: %v", err)
	}
	if summary.RequestCount != 2 {
		t.Fatalf("RequestCount = %d, want 2", summary.RequestCount)
	}
	if summary.FallbackCount != 1 {
		t.Fatalf("FallbackCount = %d, want 1 from usage_logs fallback_chain only", summary.FallbackCount)
	}
	if summary.TotalTokensIn != 10 || summary.TotalTokensOut != 5 {
		t.Fatalf("tokens = %d/%d, want 10/5", summary.TotalTokensIn, summary.TotalTokensOut)
	}
}

func TestQuerySummary_SQLQualifiesJoinedColumns(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta("array_length(l.fallback_chain, 1) > 0")).
		WillReturnRows(sqlmock.NewRows([]string{
			"count", "error_count", "fallback_count", "cost", "error_cost", "savings", "latency", "tokens_in", "tokens_out",
		}).AddRow(0, 0, 0, 0, 0, 0, 0, 0, 0))

	_, err = NewUsageStore(db).QuerySummary(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySummary: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("summary query should qualify ambiguous usage_logs columns: %v", err)
	}
}

// SECTION: QuerySmartAnalytics tests

func TestQuerySmartAnalytics_Empty(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	stats, err := s.QuerySmartAnalytics(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySmartAnalytics: %v", err)
	}
	if len(stats) != 0 {
		t.Errorf("len(stats) = %d, want 0", len(stats))
	}
}

func TestQuerySmartAnalytics_WithData(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	insertTestLog(t, conn, &models.UsageLog{
		RequestID:           "smart-req-1",
		ProviderUsed:        "openai",
		ModelRequested:      "gpt-4",
		RouterMode:          "smart",
		SmartStrategy:       "cheap-first",
		CostUSD:             0.05,
		LatencyMs:           200,
		ProjectedSavingsUSD: 0.01,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:           "smart-req-2",
		ProviderUsed:        "anthropic",
		ModelRequested:      "claude-3",
		RouterMode:          "smart",
		SmartStrategy:       "cheap-first",
		CostUSD:             0.03,
		LatencyMs:           150,
		ProjectedSavingsUSD: 0.02,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:           "smart-req-3",
		ProviderUsed:        "openai",
		ModelRequested:      "gpt-4",
		RouterMode:          "smart",
		SmartStrategy:       "advisory",
		CostUSD:             0.08,
		LatencyMs:           300,
		ErrorMessage:        "timeout",
		ProjectedSavingsUSD: 0.01,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:      "smart-req-4",
		ProviderUsed:   "openai",
		ModelRequested: "gpt-4",
		RouterMode:     "direct",
		CostUSD:        0.05,
	})

	stats, err := s.QuerySmartAnalytics(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySmartAnalytics: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}

	// cheap-first: 2 requests, 0 errors, 0 fallbacks, cost=0.08, avg latency=(200+150)/2=175
	// advisory: 1 request, 1 error, 0 fallbacks, cost=0.08, avg latency=300
	// Results ordered by count DESC so cheap-first first
	foundCheapFirst := false
	foundAdvisory := false
	for _, st := range stats {
		if st.Strategy == "cheap-first" {
			foundCheapFirst = true
			if st.RequestCount != 2 {
				t.Errorf("cheap-first RequestCount = %d, want 2", st.RequestCount)
			}
			if st.ErrorCount != 0 {
				t.Errorf("cheap-first ErrorCount = %d, want 0", st.ErrorCount)
			}
			if st.TotalCostUSD != 0.08 {
				t.Errorf("cheap-first TotalCostUSD = %v, want 0.08", st.TotalCostUSD)
			}
			if st.AvgLatencyMs != 175 {
				t.Errorf("cheap-first AvgLatencyMs = %d, want 175", st.AvgLatencyMs)
			}
			if st.ProjectedSavings != 0.03 {
				t.Errorf("cheap-first ProjectedSavings = %v, want 0.03", st.ProjectedSavings)
			}
		}
		if st.Strategy == "advisory" {
			foundAdvisory = true
			if st.RequestCount != 1 {
				t.Errorf("advisory RequestCount = %d, want 1", st.RequestCount)
			}
			if st.ErrorCount != 1 {
				t.Errorf("advisory ErrorCount = %d, want 1", st.ErrorCount)
			}
		}
	}
	if !foundCheapFirst {
		t.Error("cheap-first strategy not found")
	}
	if !foundAdvisory {
		t.Error("advisory strategy not found")
	}
}

func TestQuerySmartAnalytics_SQLQualifiesJoinedColumns(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta("SELECT COALESCE(l.smart_strategy, '')")).
		WillReturnRows(sqlmock.NewRows([]string{
			"strategy", "request_count", "error_count", "fallback_count", "total_cost_usd", "avg_latency_ms", "projected_savings_usd",
			"advisory_recommendation_count", "advisory_effective_count", "advisory_mismatch_count", "advisory_incompatible_skipped_count",
		}).AddRow("cheap-first", 1, 0, 0, 0.01, 100, 0.02, 0, 0, 0, 0))

	_, err = NewUsageStore(db).QuerySmartAnalytics(QueryFilter{})
	if err != nil {
		t.Fatalf("QuerySmartAnalytics: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("smart analytics query should qualify selected usage columns: %v", err)
	}

	db, mock, err = sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock routes: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta("COALESCE(NULLIF(l.model_actual, ''), l.model_requested, '') AS model")).
		WillReturnRows(sqlmock.NewRows([]string{
			"strategy", "provider", "model", "request_count", "error_count", "total_cost_usd", "avg_latency_ms",
		}).AddRow("cheap-first", "openai", "gpt-4o", 1, 0, 0.01, 100))

	_, err = NewUsageStore(db).QueryRoutesByStrategy(QueryFilter{}, 1)
	if err != nil {
		t.Fatalf("QueryRoutesByStrategy: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("routes by strategy query should qualify selected usage columns: %v", err)
	}
}

func TestQuerySmartAnalytics_EffectiveRecommendationRequiresProviderAndModel(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(
		func(expectedSQL, actualSQL string) error {
			if expectedSQL != "SELECT advisory effective provider and model" {
				return nil
			}
			want := "l.advisory_recommended_provider = l.provider_used AND l.advisory_recommended_model = COALESCE(NULLIF(l.model_actual, ''), l.model_routed, l.model_requested, '')"
			if !regexp.MustCompile(regexp.QuoteMeta(want)).MatchString(actualSQL) {
				t.Fatalf("advisory effective SQL missing provider+model comparison; query: %s", actualSQL)
			}
			return nil
		},
	)))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery("SELECT advisory effective provider and model").WillReturnRows(sqlmock.NewRows([]string{
		"strategy", "request_count", "error_count", "fallback_count", "total_cost_usd", "avg_latency_ms", "projected_savings_usd",
		"advisory_recommendation_count", "advisory_effective_count", "advisory_mismatch_count", "advisory_incompatible_skipped_count",
	}).AddRow("advisory", 1, 0, 0, 0.01, 100, 0.02, 1, 1, 0, 0))

	if _, err := NewUsageStore(db).QuerySmartAnalytics(QueryFilter{}); err != nil {
		t.Fatalf("QuerySmartAnalytics: %v", err)
	}
}

func TestSmartAnalyticsQueries_QualifyUsageColumnsWhenClientsJoined(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	clientName := seedSmartAnalyticsJoinedClient(t, conn, s)
	filter := smartAnalyticsJoinedClientFilter(clientName)

	t.Run("QuerySmartAnalytics", func(t *testing.T) {
		assertSmartAnalyticsJoinedClientStats(t, s, filter)
	})
	t.Run("QueryRoutesByStrategy", func(t *testing.T) {
		assertSmartAnalyticsJoinedClientRoutes(t, s, filter)
	})
	t.Run("QueryByRouterMode", func(t *testing.T) {
		assertSmartAnalyticsJoinedClientRouterMode(t, s, filter)
	})
}

func seedSmartAnalyticsJoinedClient(t *testing.T, conn *sql.DB, s *UsageStore) string {
	t.Helper()
	clientID := "550e8400-e29b-41d4-a716-446655440101"
	clientName := "Smart Analytics Ambiguous Client"
	_, err := conn.Exec(`
		INSERT INTO clients (id, name, api_key_hash, api_key_prefix, fallback_chain)
		VALUES ($1, $2, 'smart-analytics-join-hash', 'smajoin', '["client-level"]')
		ON CONFLICT (id) DO UPDATE SET name = $2, fallback_chain = '["client-level"]'`, clientID, clientName)
	if err != nil {
		t.Fatalf("insert client: %v", err)
	}
	t.Cleanup(func() {
		conn.Exec("DELETE FROM usage_logs WHERE request_id LIKE 'smart-join-%'")
		conn.Exec("DELETE FROM clients WHERE id = $1", clientID)
	})
	insertSmartAnalyticsJoinedLogs(t, s, clientID)
	return clientName
}

func insertSmartAnalyticsJoinedLogs(t *testing.T, s *UsageStore, clientID string) {
	t.Helper()
	for _, log := range smartAnalyticsJoinedLogs(clientID) {
		if err := s.Insert(log); err != nil {
			t.Fatalf("insert %s: %v", log.RequestID, err)
		}
	}
}

func smartAnalyticsJoinedClientFilter(clientName string) QueryFilter {
	insertedAt := time.Now().UTC()
	return QueryFilter{ClientName: clientName, From: insertedAt.Add(-time.Minute), To: insertedAt.Add(time.Minute)}
}

func smartAnalyticsJoinedLogs(clientID string) []*models.UsageLog {
	return []*models.UsageLog{
		{
			RequestID:           "smart-join-cheap-openai",
			RootRequestID:       "smart-join-cheap-openai",
			ChainID:             "smart-join-cheap-openai",
			ClientID:            clientID,
			ProviderUsed:        "openai",
			ModelRequested:      "gpt-4o",
			ModelActual:         "gpt-4o-mini",
			RouterMode:          "smart",
			SmartStrategy:       "cheap-first",
			CostUSD:             0.04,
			LatencyMs:           100,
			ProjectedSavingsUSD: 0.01,
		},
		{
			RequestID:           "smart-join-cheap-anthropic",
			RootRequestID:       "smart-join-cheap-anthropic",
			ChainID:             "smart-join-cheap-anthropic",
			ClientID:            clientID,
			ProviderUsed:        "anthropic",
			ModelRequested:      "claude-3",
			RouterMode:          "smart",
			SmartStrategy:       "cheap-first",
			CostUSD:             0.06,
			LatencyMs:           200,
			ErrorMessage:        "rate limited",
			ProjectedSavingsUSD: 0.02,
		},
		{
			RequestID:           "smart-join-advisory-fallback",
			RootRequestID:       "smart-join-advisory-fallback",
			ChainID:             "smart-join-advisory-fallback",
			ClientID:            clientID,
			ProviderUsed:        "openai",
			ModelRequested:      "gpt-4",
			RouterMode:          "smart",
			SmartStrategy:       "advisory",
			FallbackChain:       []string{"copilot"},
			CostUSD:             0.08,
			LatencyMs:           300,
			ProjectedSavingsUSD: 0.03,
		},
		{
			RequestID:      "smart-join-direct",
			RootRequestID:  "smart-join-direct",
			ChainID:        "smart-join-direct",
			ClientID:       clientID,
			ProviderUsed:   "openai",
			ModelRequested: "gpt-4o",
			RouterMode:     "direct",
			CostUSD:        0.02,
			LatencyMs:      50,
		},
	}
}

func assertSmartAnalyticsJoinedClientStats(t *testing.T, s *UsageStore, filter QueryFilter) {
	t.Helper()
	strategyStats, err := s.QuerySmartAnalytics(filter)
	if err != nil {
		t.Fatalf("QuerySmartAnalytics should tolerate joined clients fallback_chain: %v", err)
	}
	if len(strategyStats) != 2 {
		t.Fatalf("len(strategyStats) = %d, want 2", len(strategyStats))
	}
	assertSmartAnalyticsCheapFirstStats(t, findStrategyStats(t, strategyStats, "cheap-first"))
	assertSmartAnalyticsAdvisoryStats(t, findStrategyStats(t, strategyStats, "advisory"))
}

func findStrategyStats(t *testing.T, stats []StrategyStats, strategy string) StrategyStats {
	t.Helper()
	for _, st := range stats {
		if st.Strategy == strategy {
			return st
		}
	}
	t.Fatalf("strategyStats = %+v, want %s strategy", stats, strategy)
	return StrategyStats{}
}

func assertSmartAnalyticsCheapFirstStats(t *testing.T, st StrategyStats) {
	t.Helper()
	if st.RequestCount != 2 || st.ErrorCount != 1 || st.FallbackCount != 0 || st.AvgLatencyMs != 150 {
		t.Fatalf("cheap-first stats = %+v, want 2 requests, 1 error, 0 fallbacks, 150ms avg", st)
	}
}

func assertSmartAnalyticsAdvisoryStats(t *testing.T, st StrategyStats) {
	t.Helper()
	if st.RequestCount != 1 || st.ErrorCount != 0 || st.FallbackCount != 1 || st.ProjectedSavings != 0.03 {
		t.Fatalf("advisory stats = %+v, want 1 request, 0 errors, 1 usage-log fallback, 0.03 savings", st)
	}
}

func assertSmartAnalyticsJoinedClientRoutes(t *testing.T, s *UsageStore, filter QueryFilter) {
	t.Helper()
	routes, err := s.QueryRoutesByStrategy(filter, 10)
	if err != nil {
		t.Fatalf("QueryRoutesByStrategy should tolerate joined clients: %v", err)
	}
	assertSmartAnalyticsActualModelRoute(t, routes)
	assertSmartAnalyticsRequestedModelRoute(t, routes)
}

func assertSmartAnalyticsActualModelRoute(t *testing.T, routes []StrategyRouteStats) {
	t.Helper()
	for _, route := range routes {
		if route.Strategy == "cheap-first" && route.Provider == "openai" && route.Model == "gpt-4o-mini" {
			return
		}
	}
	t.Fatalf("routes = %+v, want actual-model strategy route", routes)
}

func assertSmartAnalyticsRequestedModelRoute(t *testing.T, routes []StrategyRouteStats) {
	t.Helper()
	for _, route := range routes {
		if route.Strategy == "cheap-first" && route.Provider == "anthropic" && route.Model == "claude-3" && route.ErrorCount == 1 {
			return
		}
	}
	t.Fatalf("routes = %+v, want requested-model strategy route", routes)
}

func assertSmartAnalyticsJoinedClientRouterMode(t *testing.T, s *UsageStore, filter QueryFilter) {
	t.Helper()
	modeStats, err := s.QueryByRouterMode(filter)
	if err != nil {
		t.Fatalf("QueryByRouterMode should tolerate joined clients fallback_chain: %v", err)
	}
	assertSmartAnalyticsSmartModeStats(t, findSmartRouterModeStats(t, modeStats))
}

func findSmartRouterModeStats(t *testing.T, stats []RouterModeStats) RouterModeStats {
	t.Helper()
	for _, st := range stats {
		if st.RouterMode == "smart" {
			return st
		}
	}
	t.Fatalf("modeStats = %+v, want smart router mode", stats)
	return RouterModeStats{}
}

func assertSmartAnalyticsSmartModeStats(t *testing.T, st RouterModeStats) {
	t.Helper()
	if st.RequestCount != 3 || st.ErrorCount != 1 || st.FallbackCount != 1 || st.AvgLatencyMs != 200 {
		t.Fatalf("smart mode stats = %+v, want 3 requests, 1 error, 1 usage-log fallback, 200ms avg", st)
	}
}

// SECTION: QueryByRouterMode tests

func TestQueryByRouterMode_Empty(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	stats, err := s.QueryByRouterMode(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByRouterMode: %v", err)
	}
	if len(stats) != 0 {
		t.Errorf("len(stats) = %d, want 0", len(stats))
	}
}

func TestQueryByRouterMode_WithData(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "mode-req-1",
		ProviderUsed: "openai",
		RouterMode:   "direct",
		CostUSD:      0.05,
		LatencyMs:    200,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "mode-req-2",
		ProviderUsed: "openai",
		RouterMode:   "smart",
		CostUSD:      0.03,
		LatencyMs:    150,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "mode-req-3",
		ProviderUsed: "anthropic",
		RouterMode:   "smart",
		CostUSD:      0.07,
		LatencyMs:    300,
		ErrorMessage: "rate limited",
	})

	stats, err := s.QueryByRouterMode(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByRouterMode: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}

	// smart: 2 requests, 1 error, cost=0.10, avg latency=(150+300)/2=225
	// direct: 1 request, 0 errors, cost=0.05, avg latency=200
	// Ordered by count DESC so smart first
	foundSmart := false
	foundDirect := false
	for _, st := range stats {
		if st.RouterMode == "smart" {
			foundSmart = true
			if st.RequestCount != 2 {
				t.Errorf("smart RequestCount = %d, want 2", st.RequestCount)
			}
			if st.ErrorCount != 1 {
				t.Errorf("smart ErrorCount = %d, want 1", st.ErrorCount)
			}
			if st.TotalCostUSD != 0.10 {
				t.Errorf("smart TotalCostUSD = %v, want 0.10", st.TotalCostUSD)
			}
			if st.AvgLatencyMs != 225 {
				t.Errorf("smart AvgLatencyMs = %d, want 225", st.AvgLatencyMs)
			}
		}
		if st.RouterMode == "direct" {
			foundDirect = true
			if st.RequestCount != 1 {
				t.Errorf("direct RequestCount = %d, want 1", st.RequestCount)
			}
			if st.ErrorCount != 0 {
				t.Errorf("direct ErrorCount = %d, want 0", st.ErrorCount)
			}
		}
	}
	if !foundSmart {
		t.Error("smart router mode not found")
	}
	if !foundDirect {
		t.Error("direct router mode not found")
	}
}

func TestQueryByRouterMode_SQLQualifiesJoinedColumns(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(regexp.QuoteMeta("array_length(l.fallback_chain, 1) > 0")).
		WillReturnRows(sqlmock.NewRows([]string{
			"router_mode", "request_count", "error_count", "fallback_count", "total_cost_usd", "avg_latency_ms",
		}).AddRow("smart", 1, 0, 0, 0.01, 100))

	_, err = NewUsageStore(db).QueryByRouterMode(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByRouterMode: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("router mode query should qualify usage_logs fallback_chain: %v", err)
	}
}

// SECTION: QueryByProvider tests

func TestQueryByProvider_Empty(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	stats, err := s.QueryByProvider(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByProvider: %v", err)
	}
	if len(stats) != 0 {
		t.Errorf("len(stats) = %d, want 0", len(stats))
	}
}

func TestQueryByProvider_WithData(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "prov-req-1",
		ProviderUsed: "openai",
		CostUSD:      0.05,
		LatencyMs:    200,
		TokensInput:  100,
		TokensOutput: 50,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "prov-req-2",
		ProviderUsed: "openai",
		CostUSD:      0.03,
		LatencyMs:    150,
		TokensInput:  60,
		TokensOutput: 30,
	})
	insertTestLog(t, conn, &models.UsageLog{
		RequestID:    "prov-req-3",
		ProviderUsed: "anthropic",
		CostUSD:      0.10,
		LatencyMs:    300,
		TokensInput:  200,
		TokensOutput: 100,
		ErrorMessage: "timeout",
	})

	stats, err := s.QueryByProvider(QueryFilter{})
	if err != nil {
		t.Fatalf("QueryByProvider: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("len(stats) = %d, want 2", len(stats))
	}

	// openai: 2 requests, 0 errors, cost=0.08, avg latency=(200+150)/2=175, tokens=240
	// anthropic: 1 request, 1 error, cost=0.10, avg latency=300, tokens=300
	// Ordered by count DESC so openai first
	foundOpenAI := false
	foundAnthropic := false
	for _, st := range stats {
		if st.Provider == "openai" {
			foundOpenAI = true
			if st.RequestCount != 2 {
				t.Errorf("openai RequestCount = %d, want 2", st.RequestCount)
			}
			if st.ErrorCount != 0 {
				t.Errorf("openai ErrorCount = %d, want 0", st.ErrorCount)
			}
			if st.TotalCostUSD != 0.08 {
				t.Errorf("openai TotalCostUSD = %v, want 0.08", st.TotalCostUSD)
			}
			if st.AvgLatencyMs != 175 {
				t.Errorf("openai AvgLatencyMs = %d, want 175", st.AvgLatencyMs)
			}
			if st.TotalTokensIn != 160 {
				t.Errorf("openai TotalTokensIn = %d, want 160", st.TotalTokensIn)
			}
			if st.TotalTokensOut != 80 {
				t.Errorf("openai TotalTokensOut = %d, want 80", st.TotalTokensOut)
			}
		}
		if st.Provider == "anthropic" {
			foundAnthropic = true
			if st.RequestCount != 1 {
				t.Errorf("anthropic RequestCount = %d, want 1", st.RequestCount)
			}
			if st.ErrorCount != 1 {
				t.Errorf("anthropic ErrorCount = %d, want 1", st.ErrorCount)
			}
		}
	}
	if !foundOpenAI {
		t.Error("openai provider not found")
	}
	if !foundAnthropic {
		t.Error("anthropic provider not found")
	}
}
