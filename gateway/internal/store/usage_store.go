package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/lib/pq"
	"github.com/stables-dev/stables/gateway/internal/models"
)

// QueryFilter defines optional filters for usage log queries.
type QueryFilter struct {
	ClientID          string
	ClientName        string
	From              time.Time
	To                time.Time
	Limit             int
	Offset            int
	Provider          string
	RequestedProvider string
	Model             string
	Status            string // "error" or "success"
	RouterMode        string
	SmartStrategy     string
	HasToolUse        *bool
	UsedFallback      *bool
	Modality          string
	Operation         string
	Query             string
	SortBy            string // column name
	SortDir           string // "asc" or "desc"
}

// PaginatedResult wraps query results with total count for pagination.
type PaginatedResult struct {
	Items []models.UsageLog `json:"items"`
	Total int               `json:"total"`
}

// UsageStore handles persistence for usage logs.
type UsageStore struct {
	db *sql.DB
}

// NewUsageStore creates a UsageStore backed by the given connection.
func NewUsageStore(db *sql.DB) *UsageStore {
	return &UsageStore{db: db}
}

// Insert writes a usage log row to the database.
func (s *UsageStore) Insert(log *models.UsageLog) error {
	_, err := s.db.Exec(`
		INSERT INTO usage_logs (
			request_id, root_request_id, chain_id, client_id,
			requested_provider, routed_provider, provider_used,
			model_requested, model_routed, model_actual, operation, modality, integration_path,
			auth_source, upstream_host,
			is_paid, tokens_input, tokens_output, cost_usd,
			latency_ms, status_code, error_message, had_thinking, fallback_chain,
			billing_mode, cost_truth_source, observability_confidence,
			projected_savings_usd, strategy_confidence, provider_observability_json,
			advisory_complexity, advisory_score, advisory_recommended_provider,
			advisory_recommended_model, advisory_incompatible_skipped_count,
			router_mode, smart_strategy, has_tool_use, tool_call_count, tool_choice, attempt_seq,
			cache_status, cache_read_tokens, cache_write_tokens, copilot_initiator,
			agent_name, agent_role, evo_context
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43,$44,$45,$46,$47,$48)`,
		log.RequestID,
		log.RootRequestID,
		log.ChainID,
		nilIfEmpty(log.ClientID),
		nilIfEmpty(log.RequestedProvider),
		nilIfEmpty(log.RoutedProvider),
		log.ProviderUsed,
		log.ModelRequested,
		log.ModelRouted,
		log.ModelActual,
		nilIfEmpty(log.Operation),
		nilIfEmpty(log.Modality),
		nilIfEmpty(log.IntegrationPath),
		nilIfEmpty(log.AuthSource),
		nilIfEmpty(log.UpstreamHost),
		log.IsPaid,
		log.TokensInput,
		log.TokensOutput,
		log.CostUSD,
		log.LatencyMs,
		log.StatusCode,
		nilIfEmpty(log.ErrorMessage),
		log.HadThinking,
		pq.Array(log.FallbackChain),
		log.BillingMode,
		log.CostTruthSource,
		log.ObservabilityConfidence,
		log.ProjectedSavingsUSD,
		emptyIfEmpty(log.StrategyConfidence),
		emptyJSONIfEmpty(log.ProviderObservabilityJSON),
		emptyIfEmpty(log.AdvisoryComplexity),
		log.AdvisoryScore,
		emptyIfEmpty(log.AdvisoryRecommendedProvider),
		emptyIfEmpty(log.AdvisoryRecommendedModel),
		log.AdvisoryIncompatibleSkippedCount,
		log.RouterMode,
		emptyIfEmpty(log.SmartStrategy),
		log.HasToolUse,
		log.ToolCallCount,
		nilIfEmpty(log.ToolChoice),
		log.AttemptSeq,
		nilIfEmpty(log.CacheStatus),
		log.CacheReadTokens,
		log.CacheWriteTokens,
		nilIfEmpty(log.CopilotInitiator),
		nilIfEmpty(log.AgentName),
		nilIfEmpty(log.AgentRole),
		nilIfEmpty(log.EVOContext),
	)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23503" && pqErr.Constraint == "usage_logs_client_id_fkey" {
			return fmt.Errorf("insert usage log: client_id %q violates clients FK: %w", log.ClientID, err)
		}
		return err
	}
	return nil
}

// Query returns recent usage logs, optionally filtered by client_id.
func (s *UsageStore) Query(clientID string, limit int) ([]models.UsageLog, error) {
	return s.QueryFiltered(QueryFilter{ClientID: clientID, Limit: limit})
}

// QueryFiltered returns usage logs matching the given filter criteria.
func (s *UsageStore) QueryFiltered(f QueryFilter) ([]models.UsageLog, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}

	where, args, argIdx := buildWhere(f)

	q := fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY %s LIMIT $%d`,
		selectColumns, usageFromClause, where, orderClause(f.SortBy, f.SortDir), argIdx)
	args = append(args, f.Limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}

// QueryPaginated returns usage logs with total count for pagination.
func (s *UsageStore) QueryPaginated(f QueryFilter) (*PaginatedResult, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 25
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	where, args, argIdx := buildWhere(f)

	// Count total
	countQ := fmt.Sprintf("SELECT COUNT(*) FROM %s%s", usageFromClause, where)
	var total int
	if err := s.db.QueryRow(countQ, args...).Scan(&total); err != nil {
		return nil, fmt.Errorf("count usage logs: %w", err)
	}

	// Fetch page
	q := fmt.Sprintf(`SELECT %s FROM %s%s ORDER BY %s LIMIT $%d OFFSET $%d`,
		selectColumns, usageFromClause, where, orderClause(f.SortBy, f.SortDir), argIdx, argIdx+1)
	args = append(args, f.Limit, f.Offset)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query usage logs: %w", err)
	}
	defer rows.Close()

	logs, err := scanRows(rows)
	if err != nil {
		return nil, err
	}
	if logs == nil {
		logs = []models.UsageLog{}
	}
	return &PaginatedResult{Items: logs, Total: total}, nil
}

// GetByRequestID returns a single usage log by its request_id.
func (s *UsageStore) GetByRequestID(requestID string) (*models.UsageLog, error) {
	q := fmt.Sprintf("SELECT %s FROM %s WHERE l.request_id = $1 LIMIT 1", selectColumns, usageFromClause)
	rows, err := s.db.Query(q, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, nil
	}
	l, err := scanUsageLog(rows)
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// QueryChain returns all usage logs sharing the same root_request_id, ordered by attempt_seq.
func (s *UsageStore) QueryChain(rootRequestID string) ([]models.UsageLog, error) {
	q := fmt.Sprintf("SELECT %s FROM %s WHERE l.root_request_id = $1 ORDER BY l.attempt_seq ASC, l.created_at ASC LIMIT 50",
		selectColumns, usageFromClause)
	rows, err := s.db.Query(q, rootRequestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRows(rows)
}
