package store

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/lib/pq"
	"github.com/stables-dev/stables/gateway/internal/models"
)

// buildWhere constructs WHERE clause and args from a QueryFilter.
func buildWhere(f QueryFilter) (string, []interface{}, int) {
	return buildWhereWithAliases(f, "l", "c")
}

func buildWhereWithAliases(f QueryFilter, logAlias, clientAlias string) (string, []interface{}, int) {
	var conditions []string
	var args []interface{}
	argIdx := 1
	logColumn := func(column string) string { return logAlias + "." + column }
	clientName := clientAlias + ".name"

	addCond := func(cond string, val interface{}) {
		conditions = append(conditions, fmt.Sprintf(cond, argIdx))
		args = append(args, val)
		argIdx++
	}

	if f.ClientID != "" {
		addCond(logColumn("client_id")+" = $%d", f.ClientID)
	}
	if f.ClientName != "" {
		addCond("COALESCE(NULLIF("+clientName+", ''), '(unnamed client) ' || left("+logColumn("client_id")+"::text, 8)) ILIKE $%d", "%"+f.ClientName+"%")
	}
	if !f.From.IsZero() {
		addCond(logColumn("created_at")+" >= $%d", f.From)
	}
	if !f.To.IsZero() {
		addCond(logColumn("created_at")+" <= $%d", f.To)
	}
	if f.Provider != "" {
		addCond(logColumn("provider_used")+" = $%d", f.Provider)
	}
	if f.RequestedProvider != "" {
		addCond(logColumn("requested_provider")+" = $%d", f.RequestedProvider)
	}
	if f.Model != "" {
		addCond("("+logColumn("model_requested")+" = $%d OR "+logColumn("model_routed")+" = $%[1]d OR "+logColumn("model_actual")+" = $%[1]d)", f.Model)
	}
	if f.Status == "error" {
		conditions = append(conditions, logColumn("error_message")+" IS NOT NULL AND "+logColumn("error_message")+" != ''")
	} else if f.Status == "success" {
		conditions = append(conditions, "("+logColumn("error_message")+" IS NULL OR "+logColumn("error_message")+" = '')")
	}
	if f.RouterMode != "" {
		addCond(logColumn("router_mode")+" = $%d", f.RouterMode)
	}
	if f.SmartStrategy != "" {
		addCond(logColumn("smart_strategy")+" = $%d", f.SmartStrategy)
	}
	if f.HasToolUse != nil {
		addCond(logColumn("has_tool_use")+" = $%d", *f.HasToolUse)
	}
	if f.UsedFallback != nil {
		if *f.UsedFallback {
			conditions = append(conditions, "array_length("+logColumn("fallback_chain")+", 1) > 0")
		} else {
			conditions = append(conditions, "("+logColumn("fallback_chain")+" IS NULL OR array_length("+logColumn("fallback_chain")+", 1) IS NULL)")
		}
	}
	if f.Modality != "" {
		addCond(logColumn("modality")+" = $%d", f.Modality)
	}
	if f.Operation != "" {
		addCond(logColumn("operation")+" = $%d", f.Operation)
	}
	if query := strings.TrimSpace(f.Query); query != "" {
		addCond(`(
			`+logColumn("error_message")+` ILIKE $%d OR
			`+logColumn("request_id")+` ILIKE $%[1]d OR
			`+logColumn("root_request_id")+` ILIKE $%[1]d OR
			`+logColumn("chain_id")+` ILIKE $%[1]d OR
			`+logColumn("client_id")+`::text ILIKE $%[1]d OR
			COALESCE(`+clientName+`, '') ILIKE $%[1]d OR
			`+logColumn("provider_used")+` ILIKE $%[1]d OR
			`+logColumn("requested_provider")+` ILIKE $%[1]d OR
			`+logColumn("routed_provider")+` ILIKE $%[1]d OR
			`+logColumn("model_requested")+` ILIKE $%[1]d OR
			`+logColumn("model_routed")+` ILIKE $%[1]d OR
			`+logColumn("model_actual")+` ILIKE $%[1]d
		)`, "%"+query+"%")
	}

	var where string
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}
	return where, args, argIdx
}

func appendWhereCondition(where, condition string) string {
	if where != "" {
		return where + " AND " + condition
	}
	return " WHERE " + condition
}

// allowedSortColumns prevents SQL injection in ORDER BY.
var allowedSortColumns = map[string]string{
	"created_at": "l.created_at",
	"latency_ms": "l.latency_ms",
	"cost_usd":   "l.cost_usd",
	"tokens":     "l.tokens_input + l.tokens_output",
	"provider":   "l.provider_used",
	"model":      "l.model_actual",
	"status":     "l.status_code",
}

func orderClause(sortBy, sortDir string) string {
	col, ok := allowedSortColumns[sortBy]
	if !ok {
		col = "l.created_at"
	}
	dir := "DESC"
	if strings.EqualFold(sortDir, "asc") {
		dir = "ASC"
	}
	return col + " " + dir
}

const selectColumns = `
	l.id, l.request_id, l.root_request_id, l.chain_id, COALESCE(l.client_id::text,''),
	COALESCE(NULLIF(c.name, ''), CASE WHEN l.client_id IS NULL THEN '' ELSE '(unnamed client) ' || left(l.client_id::text, 8) END) AS client_name,
	COALESCE(l.requested_provider,''), COALESCE(l.routed_provider,''), l.provider_used,
	COALESCE(l.model_requested,''), COALESCE(l.model_routed,''), COALESCE(l.model_actual,''), COALESCE(l.operation,''), COALESCE(l.modality,''),
	COALESCE(l.integration_path,''), COALESCE(l.auth_source,''), COALESCE(l.upstream_host,''),
	l.is_paid, COALESCE(l.tokens_input,0), COALESCE(l.tokens_output,0), COALESCE(l.cost_usd,0),
	COALESCE(l.latency_ms,0), COALESCE(l.status_code,0), COALESCE(l.error_message,''), COALESCE(l.had_thinking,false),
	COALESCE(l.fallback_chain, '{}'),
	l.billing_mode, l.cost_truth_source, l.observability_confidence,
	l.projected_savings_usd, COALESCE(l.strategy_confidence,''),
	COALESCE(l.provider_observability_json,'{}'),
	COALESCE(l.advisory_complexity,'') AS advisory_complexity, COALESCE(l.advisory_score,0) AS advisory_score,
	COALESCE(l.advisory_recommended_provider,'') AS advisory_recommended_provider, COALESCE(l.advisory_recommended_model,'') AS advisory_recommended_model,
	COALESCE(l.advisory_incompatible_skipped_count,0) AS advisory_incompatible_skipped_count,
	l.router_mode, COALESCE(l.smart_strategy,''),
	l.has_tool_use, l.tool_call_count, COALESCE(l.tool_choice,''), l.attempt_seq,
	COALESCE(l.cache_status,''), COALESCE(l.cache_read_tokens,0), COALESCE(l.cache_write_tokens,0),
	COALESCE(l.copilot_initiator,''),
	COALESCE(l.agent_name,''), COALESCE(l.agent_role,''), COALESCE(l.evo_context,''),
	COALESCE(l.created_at, now())`

const usageFromClause = `usage_logs l LEFT JOIN clients c ON c.id = l.client_id`

func scanUsageLog(rows *sql.Rows) (models.UsageLog, error) {
	var l models.UsageLog
	var tokensInput, tokensOutput, latencyMs, statusCode, cacheReadTokens, cacheWriteTokens sql.NullInt64
	var costUSD, advisoryScore sql.NullFloat64
	var hadThinking sql.NullBool
	var createdAt sql.NullTime
	columns, err := rows.Columns()
	if err != nil {
		return l, err
	}
	scanTargets := []interface{}{
		&l.ID, &l.RequestID, &l.RootRequestID, &l.ChainID, &l.ClientID,
	}
	if len(columns) > 5 && columns[5] == "client_name" {
		scanTargets = append(scanTargets, &l.ClientName)
	}
	scanTargets = append(scanTargets,
		&l.RequestedProvider, &l.RoutedProvider, &l.ProviderUsed,
		&l.ModelRequested, &l.ModelRouted, &l.ModelActual, &l.Operation, &l.Modality,
		&l.IntegrationPath, &l.AuthSource, &l.UpstreamHost,
		&l.IsPaid, &tokensInput, &tokensOutput, &costUSD,
		&latencyMs, &statusCode, &l.ErrorMessage, &hadThinking,
		pq.Array(&l.FallbackChain),
		&l.BillingMode, &l.CostTruthSource, &l.ObservabilityConfidence,
		&l.ProjectedSavingsUSD, &l.StrategyConfidence,
		&l.ProviderObservabilityJSON,
	)
	if len(columns) > len(scanTargets) && columns[len(scanTargets)] == "advisory_complexity" {
		scanTargets = append(scanTargets,
			&l.AdvisoryComplexity, &advisoryScore,
			&l.AdvisoryRecommendedProvider, &l.AdvisoryRecommendedModel,
			&l.AdvisoryIncompatibleSkippedCount,
		)
	}
	scanTargets = append(scanTargets,
		&l.RouterMode, &l.SmartStrategy,
		&l.HasToolUse, &l.ToolCallCount, &l.ToolChoice, &l.AttemptSeq,
		&l.CacheStatus, &cacheReadTokens, &cacheWriteTokens,
		&l.CopilotInitiator,
		&l.AgentName, &l.AgentRole, &l.EVOContext,
		&createdAt,
	)
	err = rows.Scan(scanTargets...)
	if err == nil {
		l.TokensInput = int(tokensInput.Int64)
		l.TokensOutput = int(tokensOutput.Int64)
		l.CostUSD = costUSD.Float64
		l.AdvisoryScore = advisoryScore.Float64
		l.LatencyMs = int(latencyMs.Int64)
		l.StatusCode = int(statusCode.Int64)
		l.HadThinking = hadThinking.Bool
		l.CacheReadTokens = int(cacheReadTokens.Int64)
		l.CacheWriteTokens = int(cacheWriteTokens.Int64)
		l.CreatedAt = createdAt.Time
	}
	return l, err
}

func scanRows(rows *sql.Rows) ([]models.UsageLog, error) {
	var logs []models.UsageLog
	for rows.Next() {
		l, err := scanUsageLog(rows)
		if err != nil {
			return nil, err
		}
		logs = append(logs, l)
	}
	return logs, rows.Err()
}
