package store

import (
	"fmt"
)

// UsageSummary holds aggregated request stats.
type UsageSummary struct {
	RequestCount    int     `json:"request_count"`
	ErrorCount      int     `json:"error_count"`
	FallbackCount   int     `json:"fallback_count"`
	TotalCostUSD    float64 `json:"total_cost_usd"`
	ErrorCostUSD    float64 `json:"error_cost_usd"`
	TotalSavingsUSD float64 `json:"total_savings_usd"`
	AvgLatencyMs    int     `json:"avg_latency_ms"`
	TotalTokensIn   int     `json:"total_tokens_in"`
	TotalTokensOut  int     `json:"total_tokens_out"`
}

// QuerySummary returns aggregated stats for the given filter.
func (s *UsageStore) QuerySummary(f QueryFilter) (*UsageSummary, error) {
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COUNT(*),
		       COUNT(*) FILTER (WHERE l.error_message IS NOT NULL AND l.error_message != ''),
		       COUNT(*) FILTER (WHERE array_length(l.fallback_chain, 1) > 0),
		       COALESCE(SUM(l.cost_usd), 0),
		       COALESCE(SUM(l.cost_usd) FILTER (WHERE l.error_message IS NOT NULL AND l.error_message != ''), 0),
		       COALESCE(SUM(l.projected_savings_usd), 0),
		       COALESCE(AVG(l.latency_ms)::int, 0),
		       COALESCE(SUM(l.tokens_input), 0),
		       COALESCE(SUM(l.tokens_output), 0)
		FROM %s%s`, usageFromClause, where)

	var s2 UsageSummary
	err := s.db.QueryRow(q, args...).Scan(
		&s2.RequestCount, &s2.ErrorCount, &s2.FallbackCount,
		&s2.TotalCostUSD, &s2.ErrorCostUSD, &s2.TotalSavingsUSD,
		&s2.AvgLatencyMs,
		&s2.TotalTokensIn, &s2.TotalTokensOut,
	)
	if err != nil {
		return nil, fmt.Errorf("query summary: %w", err)
	}
	return &s2, nil
}

// StrategyStats holds per-strategy aggregated Smart routing analytics.
type StrategyStats struct {
	Strategy                    string  `json:"strategy"`
	RequestCount                int     `json:"request_count"`
	ErrorCount                  int     `json:"error_count"`
	FallbackCount               int     `json:"fallback_count"`
	TotalCostUSD                float64 `json:"total_cost_usd"`
	AvgLatencyMs                int     `json:"avg_latency_ms"`
	ProjectedSavings            float64 `json:"projected_savings_usd"`
	AdvisoryRecommendationCount int     `json:"advisory_recommendation_count"`
	AdvisoryEffectiveCount      int     `json:"advisory_effective_count"`
	AdvisoryMismatchCount       int     `json:"advisory_mismatch_count"`
	AdvisoryIncompatibleSkipped int     `json:"advisory_incompatible_skipped_count"`
}

// StrategyRouteStats reports the concrete (provider, model) pairs a strategy
// dispatched to — the "routes under each strategy" surface for the dashboard.
type StrategyRouteStats struct {
	Strategy     string  `json:"strategy"`
	Provider     string  `json:"provider"`
	Model        string  `json:"model"`
	RequestCount int     `json:"request_count"`
	ErrorCount   int     `json:"error_count"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	AvgLatencyMs int     `json:"avg_latency_ms"`
}

// QuerySmartAnalytics returns strategy-level analytics for Smart routing.
func (s *UsageStore) QuerySmartAnalytics(f QueryFilter) ([]StrategyStats, error) {
	f.RouterMode = "smart"
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COALESCE(l.smart_strategy, ''),
		       COUNT(*),
		       COUNT(*) FILTER (WHERE l.error_message IS NOT NULL AND l.error_message != ''),
		       COUNT(*) FILTER (WHERE array_length(l.fallback_chain, 1) > 0),
		       COALESCE(SUM(l.cost_usd), 0),
		       COALESCE(AVG(l.latency_ms)::int, 0),
		       COALESCE(SUM(l.projected_savings_usd), 0),
		       COUNT(*) FILTER (WHERE l.smart_strategy = 'advisory' AND l.advisory_recommended_provider != ''),
		       COUNT(*) FILTER (WHERE l.smart_strategy = 'advisory' AND l.advisory_recommended_provider = l.provider_used AND l.advisory_recommended_model = COALESCE(NULLIF(l.model_actual, ''), l.model_routed, l.model_requested, '')),
		       COUNT(*) FILTER (WHERE l.smart_strategy = 'advisory' AND l.advisory_recommended_provider != '' AND NOT (l.advisory_recommended_provider = l.provider_used AND l.advisory_recommended_model = COALESCE(NULLIF(l.model_actual, ''), l.model_routed, l.model_requested, ''))),
		       COALESCE(SUM(l.advisory_incompatible_skipped_count), 0)
		FROM %s%s
		GROUP BY l.smart_strategy
		ORDER BY COUNT(*) DESC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query smart analytics: %w", err)
	}
	defer rows.Close()

	var stats []StrategyStats
	for rows.Next() {
		var s StrategyStats
		if err := rows.Scan(&s.Strategy, &s.RequestCount, &s.ErrorCount,
			&s.FallbackCount, &s.TotalCostUSD, &s.AvgLatencyMs, &s.ProjectedSavings,
			&s.AdvisoryRecommendationCount, &s.AdvisoryEffectiveCount,
			&s.AdvisoryMismatchCount, &s.AdvisoryIncompatibleSkipped); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// QueryRoutesByStrategy returns the top (provider, model) pairs per strategy,
// ranked by request count. When topPerStrategy is ≤ 0 the cap defaults to 10.
// f.SmartStrategy filters to a single strategy when set; otherwise every smart
// strategy's top-N shows up in one round-trip.
func (s *UsageStore) QueryRoutesByStrategy(f QueryFilter, topPerStrategy int) ([]StrategyRouteStats, error) {
	if topPerStrategy <= 0 {
		topPerStrategy = 10
	}
	f.RouterMode = "smart"
	where, args, next := buildWhere(f)

	q := fmt.Sprintf(`
		WITH per_route AS (
			SELECT COALESCE(l.smart_strategy, '')   AS strategy,
			       COALESCE(l.provider_used, '')    AS provider,
			       COALESCE(NULLIF(l.model_actual, ''), l.model_requested, '') AS model,
			       COUNT(*)                       AS request_count,
			       COUNT(*) FILTER (WHERE l.error_message IS NOT NULL AND l.error_message != '') AS error_count,
			       COALESCE(SUM(l.cost_usd), 0)     AS total_cost_usd,
			       COALESCE(AVG(l.latency_ms)::int, 0) AS avg_latency_ms
			FROM %s%s
			GROUP BY strategy, provider, model
		),
		ranked AS (
			SELECT *, ROW_NUMBER() OVER (PARTITION BY strategy ORDER BY request_count DESC) AS rn
			FROM per_route
		)
		SELECT strategy, provider, model, request_count, error_count, total_cost_usd, avg_latency_ms
		FROM ranked
		WHERE rn <= $%d
		ORDER BY strategy, request_count DESC`, usageFromClause, where, next)

	args = append(args, topPerStrategy)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query routes by strategy: %w", err)
	}
	defer rows.Close()

	var out []StrategyRouteStats
	for rows.Next() {
		var r StrategyRouteStats
		if err := rows.Scan(&r.Strategy, &r.Provider, &r.Model,
			&r.RequestCount, &r.ErrorCount, &r.TotalCostUSD, &r.AvgLatencyMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// RouterModeStats holds per-router-mode aggregated usage data.
type RouterModeStats struct {
	RouterMode    string  `json:"router_mode"`
	RequestCount  int     `json:"request_count"`
	ErrorCount    int     `json:"error_count"`
	FallbackCount int     `json:"fallback_count"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	AvgLatencyMs  int     `json:"avg_latency_ms"`
}

// QueryByRouterMode returns usage stats grouped by router mode.
func (s *UsageStore) QueryByRouterMode(f QueryFilter) ([]RouterModeStats, error) {
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COALESCE(l.router_mode, 'direct'),
		       COUNT(*),
		       COUNT(*) FILTER (WHERE l.error_message IS NOT NULL AND l.error_message != ''),
		       COUNT(*) FILTER (WHERE array_length(l.fallback_chain, 1) > 0),
		       COALESCE(SUM(l.cost_usd), 0),
		       COALESCE(AVG(l.latency_ms)::int, 0)
		FROM %s%s
		GROUP BY COALESCE(l.router_mode, 'direct')
		ORDER BY COUNT(*) DESC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query by router mode: %w", err)
	}
	defer rows.Close()

	var stats []RouterModeStats
	for rows.Next() {
		var s RouterModeStats
		if err := rows.Scan(&s.RouterMode, &s.RequestCount, &s.ErrorCount,
			&s.FallbackCount, &s.TotalCostUSD, &s.AvgLatencyMs); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// ProviderUsageStats holds per-provider aggregated usage data.
type ProviderUsageStats struct {
	Provider       string  `json:"provider"`
	RequestCount   int     `json:"request_count"`
	ErrorCount     int     `json:"error_count"`
	TotalCostUSD   float64 `json:"total_cost_usd"`
	AvgLatencyMs   int     `json:"avg_latency_ms"`
	TotalTokensIn  int     `json:"total_tokens_in"`
	TotalTokensOut int     `json:"total_tokens_out"`
}

// QueryByProvider returns usage stats grouped by provider.
func (s *UsageStore) QueryByProvider(f QueryFilter) ([]ProviderUsageStats, error) {
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT provider_used,
		       COUNT(*),
		       COUNT(*) FILTER (WHERE error_message IS NOT NULL AND error_message != ''),
		       COALESCE(SUM(cost_usd), 0),
		       COALESCE(AVG(latency_ms)::int, 0),
		       COALESCE(SUM(tokens_input), 0),
		       COALESCE(SUM(tokens_output), 0)
		FROM %s%s
		GROUP BY provider_used
		ORDER BY COUNT(*) DESC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query by provider: %w", err)
	}
	defer rows.Close()

	var stats []ProviderUsageStats
	for rows.Next() {
		var s ProviderUsageStats
		if err := rows.Scan(&s.Provider, &s.RequestCount, &s.ErrorCount,
			&s.TotalCostUSD, &s.AvgLatencyMs, &s.TotalTokensIn, &s.TotalTokensOut); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// SECTION: Hermes Analytics — 4 new panels

// LatencyPercentileRow holds per-provider latency percentiles for 2xx requests.
type LatencyPercentileRow struct {
	Provider    string  `json:"provider"`
	P50Ms       float64 `json:"p50_ms"`
	P75Ms       float64 `json:"p75_ms"`
	P95Ms       float64 `json:"p95_ms"`
	P99Ms       float64 `json:"p99_ms"`
	SampleCount int     `json:"sample_count"`
}

// QueryLatencyPercentiles returns p50/p75/p95/p99 latency per provider for 2xx-only requests.
func (s *UsageStore) QueryLatencyPercentiles(f QueryFilter) ([]LatencyPercentileRow, error) {
	where, args, _ := buildWhere(f)

	// Append 2xx filter: status_code between 200 and 299 inclusive
	// buildWhere already uses argIdx; we need to extend args manually
	// Since buildWhere doesn't expose argIdx cleanly, we inject the status condition inline
	// by reconstructing the WHERE clause with the 2xx filter appended.
	where = appendWhereCondition(where, "l.status_code >= 200 AND l.status_code < 300")

	q := fmt.Sprintf(`
		SELECT provider_used,
		       COALESCE(PERCENTILE_CONT(0.50) WITHIN GROUP (ORDER BY latency_ms), 0),
		       COALESCE(PERCENTILE_CONT(0.75) WITHIN GROUP (ORDER BY latency_ms), 0),
		       COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY latency_ms), 0),
		       COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY latency_ms), 0),
		       COUNT(*)
		FROM %s%s
		GROUP BY provider_used
		ORDER BY provider_used`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query latency percentiles: %w", err)
	}
	defer rows.Close()

	var stats []LatencyPercentileRow
	for rows.Next() {
		var r LatencyPercentileRow
		if err := rows.Scan(&r.Provider, &r.P50Ms, &r.P75Ms, &r.P95Ms, &r.P99Ms, &r.SampleCount); err != nil {
			return nil, err
		}
		stats = append(stats, r)
	}
	return stats, rows.Err()
}

// LatencySparklineBucket holds a single time-bucketed average latency point.
type LatencySparklineBucket struct {
	BucketTime string  `json:"bucket_time"` // RFC3339 timestamp
	AvgLatMs   float64 `json:"avg_lat_ms"`
	Count      int     `json:"count"`
}

// QueryLatencySparkline returns per-5-minute-bucket avg latency for the last hour, 2xx only.
func (s *UsageStore) QueryLatencySparkline() ([]LatencySparklineBucket, error) {
	q := `
		SELECT to_char(date_trunc('minute', created_at) - (EXTRACT(MINUTE FROM created_at)::int % 5) * interval '1 minute', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		       COALESCE(AVG(latency_ms), 0),
		       COUNT(*)
		FROM usage_logs
		WHERE created_at >= NOW() - INTERVAL '1 hour'
		  AND status_code >= 200 AND status_code < 300
		GROUP BY 1
		ORDER BY 1`

	rows, err := s.db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("query latency sparkline: %w", err)
	}
	defer rows.Close()

	var buckets []LatencySparklineBucket
	for rows.Next() {
		var b LatencySparklineBucket
		if err := rows.Scan(&b.BucketTime, &b.AvgLatMs, &b.Count); err != nil {
			return nil, err
		}
		buckets = append(buckets, b)
	}
	return buckets, rows.Err()
}

// ErrorTaxonomyRow holds one error category count for a time bucket.
type ErrorTaxonomyRow struct {
	BucketTime string `json:"bucket_time"` // RFC3339 timestamp of bucket start
	Category   string `json:"category"`    // e.g. "rate_limit", "auth_error", "timeout", "server_error", "unknown"
	ErrorCount int    `json:"error_count"`
}

// QueryErrorTaxonomy returns error counts bucketed by 5-min intervals, categorized via SQL CASE.
func (s *UsageStore) QueryErrorTaxonomy(f QueryFilter) ([]ErrorTaxonomyRow, error) {
	where, args, _ := buildWhere(f)

	// Append error filter
	where = appendWhereCondition(where, "(l.error_message IS NOT NULL AND l.error_message != '')")

	q := fmt.Sprintf(`
		SELECT to_char(date_trunc('minute', l.created_at) - (EXTRACT(MINUTE FROM l.created_at)::int %% 5) * interval '1 minute', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		       CASE
		         WHEN LOWER(l.error_message) LIKE '%%rate%%limit%%' THEN 'rate_limit'
		         WHEN LOWER(l.error_message) LIKE '%%quota%%' THEN 'quota_exhausted'
		         WHEN LOWER(l.error_message) LIKE '%%auth%%' OR LOWER(l.error_message) LIKE '%%api key%%' OR LOWER(l.error_message) LIKE '%%unauthorized%%' THEN 'auth_error'
		         WHEN LOWER(l.error_message) LIKE '%%timeout%%' THEN 'timeout'
		         WHEN LOWER(l.error_message) LIKE '%%connection%%' OR LOWER(l.error_message) LIKE '%%network%%' THEN 'network_error'
		         WHEN LOWER(l.error_message) LIKE '%%internal%%server%%error%%' OR LOWER(l.error_message) LIKE '%%500%%' THEN 'server_error'
		         WHEN LOWER(l.error_message) LIKE '%%bad%%request%%' OR LOWER(l.error_message) LIKE '%%400%%' THEN 'bad_request'
		         WHEN LOWER(l.error_message) LIKE '%%upstream%%' THEN 'upstream_error'
		         ELSE 'unknown'
		       END AS category,
		       COUNT(*)
		FROM %s%s
		GROUP BY 1, 2
		ORDER BY 1, 2`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query error taxonomy: %w", err)
	}
	defer rows.Close()

	var results []ErrorTaxonomyRow
	for rows.Next() {
		var r ErrorTaxonomyRow
		if err := rows.Scan(&r.BucketTime, &r.Category, &r.ErrorCount); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// FallbackCascadeRow holds fallback depth funnel counts.
type FallbackCascadeRow struct {
	Depth         int `json:"depth"` // 1-4 (4 means 4+)
	FallbackCount int `json:"fallback_count"`
	FailedCount   int `json:"failed_count"`
}

// QueryFallbackCascade returns request counts by fallback depth (1/2/3/4+) and failed counts.
func (s *UsageStore) QueryFallbackCascade(f QueryFilter) ([]FallbackCascadeRow, error) {
	where, args, _ := buildWhere(f)

	// Only look at rows that have a fallback chain (depth >= 1)
	where = appendWhereCondition(where, "array_length(l.fallback_chain, 1) > 0")

	q := fmt.Sprintf(`
		WITH depths AS (
			SELECT
				CASE
					WHEN array_length(fallback_chain, 1) >= 4 THEN 4
					ELSE array_length(fallback_chain, 1)
				END AS depth,
				CASE WHEN error_message IS NOT NULL AND error_message != '' THEN 1 ELSE 0 END AS failed
			FROM %s%s
		)
		SELECT depth, COUNT(*) FILTER (WHERE failed = 0), COUNT(*) FILTER (WHERE failed = 1)
		FROM depths
		GROUP BY depth
		ORDER BY depth`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query fallback cascade: %w", err)
	}
	defer rows.Close()

	var results []FallbackCascadeRow
	for rows.Next() {
		var r FallbackCascadeRow
		if err := rows.Scan(&r.Depth, &r.FallbackCount, &r.FailedCount); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// CostPerTokenCell holds cost-per-1k-tokens for a provider x model cell.
type CostPerTokenCell struct {
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	CostPer1kTokens float64 `json:"cost_per_1k_tokens"`
	RequestCount    int     `json:"request_count"`
	AvgLatencyMs    int     `json:"avg_latency_ms"`
}

// QueryCostPerToken returns avg cost-per-1k-tokens grid by provider x model for the last 24h.
func (s *UsageStore) QueryCostPerToken(f QueryFilter) ([]CostPerTokenCell, error) {
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT provider_used,
		       COALESCE(NULLIF(model_actual, ''), model_requested, 'unknown') AS model,
		       COALESCE(SUM(cost_usd) / NULLIF(SUM(tokens_input + tokens_output), 0) * 1000, 0) AS cost_per_1k,
		       COUNT(*),
		       COALESCE(AVG(latency_ms)::int, 0) AS avg_lat
		FROM %s%s
		GROUP BY provider_used, 2
		ORDER BY provider_used, cost_per_1k DESC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query cost per token: %w", err)
	}
	defer rows.Close()

	var cells []CostPerTokenCell
	for rows.Next() {
		var c CostPerTokenCell
		if err := rows.Scan(&c.Provider, &c.Model, &c.CostPer1kTokens, &c.RequestCount, &c.AvgLatencyMs); err != nil {
			return nil, err
		}
		cells = append(cells, c)
	}
	return cells, rows.Err()
}
