package store

import (
	"fmt"
	"time"
)

// ErrorTypeStats holds per-error-type aggregated counts.
type ErrorTypeStats struct {
	ErrorType  string `json:"error_type"`
	ErrorCount int    `json:"error_count"`
}

// QueryErrorTypes returns error counts grouped by error_message pattern.
func (s *UsageStore) QueryErrorTypes(f QueryFilter) ([]ErrorTypeStats, error) {
	f.Status = "error"
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COALESCE(SUBSTRING(error_message FROM 1 FOR 80), 'unknown'),
		       COUNT(*)
		FROM %s%s
		GROUP BY SUBSTRING(error_message FROM 1 FOR 80)
		ORDER BY COUNT(*) DESC
		LIMIT 20`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query error types: %w", err)
	}
	defer rows.Close()

	var stats []ErrorTypeStats
	for rows.Next() {
		var s ErrorTypeStats
		if err := rows.Scan(&s.ErrorType, &s.ErrorCount); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// FallbackRouteStats holds per-route aggregated fallback counts.
type FallbackRouteStats struct {
	Route string `json:"route"`
	Count int    `json:"count"`
}

// QueryTopFallbackRoutes returns the most common fallback chain patterns.
func (s *UsageStore) QueryTopFallbackRoutes(f QueryFilter) ([]FallbackRouteStats, error) {
	where, args, _ := buildWhere(f)

	where = appendWhereCondition(where, "array_length(l.fallback_chain, 1) > 0")
	q := fmt.Sprintf(`
		SELECT fallback_chain::text, COUNT(*)
		FROM %s%s
		GROUP BY fallback_chain::text
		ORDER BY COUNT(*) DESC
		LIMIT 10`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query fallback routes: %w", err)
	}
	defer rows.Close()

	var stats []FallbackRouteStats
	for rows.Next() {
		var s FallbackRouteStats
		if err := rows.Scan(&s.Route, &s.Count); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// ClientUsageStats holds per-client aggregated usage data.
type ClientUsageStats struct {
	ClientID       string  `json:"client_id"`
	ClientName     string  `json:"client_name"`
	RequestCount   int     `json:"request_count"`
	ErrorCount     int     `json:"error_count"`
	FallbackCount  int     `json:"fallback_count"`
	TotalTokensIn  int     `json:"total_tokens_in"`
	TotalTokensOut int     `json:"total_tokens_out"`
	TotalCostUSD   float64 `json:"total_cost_usd"`
}

// QueryByClient returns usage stats grouped by client.
func (s *UsageStore) QueryByClient(f QueryFilter) ([]ClientUsageStats, error) {
	where, args, _ := buildWhereWithAliases(f, "u", "c")

	q := fmt.Sprintf(`
		SELECT u.client_id,
		       COALESCE(c.name, u.client_id::text),
		       COUNT(*),
		       COUNT(*) FILTER (WHERE u.error_message IS NOT NULL AND u.error_message != ''),
		       COUNT(*) FILTER (WHERE array_length(u.fallback_chain, 1) > 0),
		       COALESCE(SUM(u.tokens_input), 0),
		       COALESCE(SUM(u.tokens_output), 0),
		       COALESCE(SUM(u.cost_usd), 0)
		FROM usage_logs u
		LEFT JOIN clients c ON c.id = u.client_id
		%s
		GROUP BY u.client_id, c.name
		ORDER BY COUNT(*) DESC`, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query by client: %w", err)
	}
	defer rows.Close()

	var stats []ClientUsageStats
	for rows.Next() {
		var s ClientUsageStats
		if err := rows.Scan(&s.ClientID, &s.ClientName, &s.RequestCount,
			&s.ErrorCount, &s.FallbackCount, &s.TotalTokensIn, &s.TotalTokensOut, &s.TotalCostUSD); err != nil {
			return nil, err
		}
		stats = append(stats, s)
	}
	return stats, rows.Err()
}

// ClientModelUsageStats holds per-client usage grouped by provider and model.
type ClientModelUsageStats struct {
	Provider       string  `json:"provider"`
	Model          string  `json:"model"`
	RequestCount   int     `json:"request_count"`
	ErrorCount     int     `json:"error_count"`
	TotalTokensIn  int     `json:"total_tokens_in"`
	TotalTokensOut int     `json:"total_tokens_out"`
	TotalCostUSD   float64 `json:"total_cost_usd"`
	AvgLatencyMs   int     `json:"avg_latency_ms"`
}

// QueryClientModelUsage returns one client's usage grouped by provider and model.
func (s *UsageStore) QueryClientModelUsage(f QueryFilter) ([]ClientModelUsageStats, error) {
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COALESCE(provider_used, ''),
		       COALESCE(NULLIF(model_actual, ''), NULLIF(model_routed, ''), NULLIF(model_requested, ''), 'unknown'),
		       COUNT(*),
		       COUNT(*) FILTER (WHERE error_message IS NOT NULL AND error_message != ''),
		       COALESCE(SUM(tokens_input), 0),
		       COALESCE(SUM(tokens_output), 0),
		       COALESCE(SUM(cost_usd), 0),
		       COALESCE(AVG(latency_ms)::int, 0)
		FROM %s%s
		GROUP BY provider_used, COALESCE(NULLIF(model_actual, ''), NULLIF(model_routed, ''), NULLIF(model_requested, ''), 'unknown')
		ORDER BY COUNT(*) DESC, COALESCE(SUM(tokens_input + tokens_output), 0) DESC, provider_used ASC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query client model usage: %w", err)
	}
	defer rows.Close()

	var stats []ClientModelUsageStats
	for rows.Next() {
		var row ClientModelUsageStats
		if err := rows.Scan(
			&row.Provider,
			&row.Model,
			&row.RequestCount,
			&row.ErrorCount,
			&row.TotalTokensIn,
			&row.TotalTokensOut,
			&row.TotalCostUSD,
			&row.AvgLatencyMs,
		); err != nil {
			return nil, err
		}
		stats = append(stats, row)
	}
	return stats, rows.Err()
}

// FilterOptions holds distinct values available for filtering in the request explorer.
type FilterOptions struct {
	Providers          []string `json:"providers"`
	Models             []string `json:"models"`
	RouterModes        []string `json:"router_modes"`
	Modalities         []string `json:"modalities"`
	ClientIDs          []string `json:"client_ids"`
	RequestedProviders []string `json:"requested_providers"`
}

// QueryFilterOptions returns distinct filter values from usage_logs.
func (s *UsageStore) QueryFilterOptions() (*FilterOptions, error) {
	opts := &FilterOptions{}
	scan := func(query string) ([]string, error) {
		rows, err := s.db.Query(query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var vals []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				return nil, err
			}
			vals = append(vals, v)
		}
		return vals, rows.Err()
	}

	var err error
	opts.Providers, err = scan("SELECT DISTINCT provider_used FROM usage_logs WHERE provider_used != '' ORDER BY provider_used LIMIT 50")
	if err != nil {
		return nil, fmt.Errorf("query filter providers: %w", err)
	}
	opts.Models, err = scan("SELECT DISTINCT model_requested FROM usage_logs WHERE model_requested != '' ORDER BY model_requested LIMIT 100")
	if err != nil {
		return nil, fmt.Errorf("query filter models: %w", err)
	}
	opts.RouterModes, err = scan("SELECT DISTINCT router_mode FROM usage_logs WHERE router_mode != '' ORDER BY router_mode LIMIT 20")
	if err != nil {
		return nil, fmt.Errorf("query filter router modes: %w", err)
	}
	opts.Modalities, err = scan("SELECT DISTINCT modality FROM usage_logs WHERE modality IS NOT NULL AND modality != '' ORDER BY modality LIMIT 20")
	if err != nil {
		return nil, fmt.Errorf("query filter modalities: %w", err)
	}
	opts.ClientIDs, err = scan("SELECT DISTINCT client_id::text FROM usage_logs WHERE client_id IS NOT NULL ORDER BY client_id LIMIT 100")
	if err != nil {
		return nil, fmt.Errorf("query filter clients: %w", err)
	}
	opts.RequestedProviders, err = scan("SELECT DISTINCT requested_provider FROM usage_logs WHERE requested_provider IS NOT NULL AND requested_provider != '' ORDER BY requested_provider LIMIT 50")
	if err != nil {
		return nil, fmt.Errorf("query filter requested providers: %w", err)
	}
	return opts, nil
}

// MonthlySpend returns the total cost_usd for a client in the current calendar month.
func (s *UsageStore) MonthlySpend(clientID string) (float64, error) {
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	var total float64
	err := s.db.QueryRow(
		"SELECT COALESCE(SUM(cost_usd), 0) FROM usage_logs WHERE client_id = $1 AND created_at >= $2",
		clientID, monthStart,
	).Scan(&total)
	return total, err
}

// CopilotRow holds a single grouped row from the Copilot metrics query.
type CopilotRow struct {
	ClientID         string `json:"client_id"`
	ClientName       string `json:"client_name"`
	Model            string `json:"model"`
	CopilotInitiator string `json:"copilot_initiator"`
	RequestCount     int    `json:"request_count"`
}

// QueryCopilotMetrics returns Copilot usage grouped by client, model, and initiator.
func (s *UsageStore) QueryCopilotMetrics(f QueryFilter) ([]CopilotRow, error) {
	f.Provider = "copilot"
	where, args, _ := buildWhereWithAliases(f, "u", "c")

	q := fmt.Sprintf(`
		SELECT u.client_id,
		       COALESCE(c.name, u.client_id::text),
		       COALESCE(u.model_actual, ''),
		       COALESCE(u.copilot_initiator, ''),
		       COUNT(*)
		FROM usage_logs u
		LEFT JOIN clients c ON c.id = u.client_id
		%s
		GROUP BY u.client_id, c.name, u.model_actual, u.copilot_initiator
		ORDER BY c.name ASC, u.model_actual ASC`, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query copilot metrics: %w", err)
	}
	defer rows.Close()

	var result []CopilotRow
	for rows.Next() {
		var r CopilotRow
		if err := rows.Scan(&r.ClientID, &r.ClientName, &r.Model, &r.CopilotInitiator, &r.RequestCount); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// BedrockModelRow holds per-model aggregated usage data for the Bedrock provider.
type BedrockModelRow struct {
	Model          string  `json:"model"`
	RequestCount   int     `json:"request_count"`
	ErrorCount     int     `json:"error_count"`
	TotalTokensIn  int     `json:"total_tokens_in"`
	TotalTokensOut int     `json:"total_tokens_out"`
	TotalCostUSD   float64 `json:"total_cost_usd"`
	AvgLatencyMs   int     `json:"avg_latency_ms"`
}

// QueryBedrockModelUsage returns per-model usage stats for the bedrock provider.
// It uses model_actual when available, falling back to model_routed then model_requested.
func (s *UsageStore) QueryBedrockModelUsage(f QueryFilter) ([]BedrockModelRow, error) {
	f.Provider = "bedrock"
	where, args, _ := buildWhere(f)

	q := fmt.Sprintf(`
		SELECT COALESCE(NULLIF(model_actual, ''), NULLIF(model_routed, ''), NULLIF(model_requested, ''), 'unknown') AS model,
		       COUNT(*),
		       COUNT(*) FILTER (WHERE error_message IS NOT NULL AND error_message != ''),
		       COALESCE(SUM(tokens_input), 0),
		       COALESCE(SUM(tokens_output), 0),
		       COALESCE(SUM(cost_usd), 0),
		       COALESCE(AVG(latency_ms)::int, 0)
		FROM %s%s
		GROUP BY 1
		ORDER BY COUNT(*) DESC`, usageFromClause, where)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query bedrock model usage: %w", err)
	}
	defer rows.Close()

	var result []BedrockModelRow
	for rows.Next() {
		var r BedrockModelRow
		if err := rows.Scan(&r.Model, &r.RequestCount, &r.ErrorCount,
			&r.TotalTokensIn, &r.TotalTokensOut, &r.TotalCostUSD, &r.AvgLatencyMs); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
