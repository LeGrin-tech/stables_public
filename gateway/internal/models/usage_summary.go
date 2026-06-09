package models

// UsageSummary holds aggregated usage statistics for a client or globally.
type UsageSummary struct {
	TotalRequests   int     `json:"total_requests"`
	PaidRequests    int     `json:"paid_requests"`
	UnpaidRequests  int     `json:"unpaid_requests"`
	TotalTokensIn   int     `json:"total_tokens_in"`
	TotalTokensOut  int     `json:"total_tokens_out"`
	TotalCostUSD    float64 `json:"total_cost_usd"`
	ErrorCostUSD    float64 `json:"error_cost_usd"`
	TotalSavingsUSD float64 `json:"total_savings_usd"`
	ErrorCount      int     `json:"error_count"`
	AvgLatencyMs    int     `json:"avg_latency_ms"`
}

// ProviderBreakdown holds per-provider usage stats within a summary.
type ProviderBreakdown struct {
	Provider     string  `json:"provider"`
	RequestCount int     `json:"request_count"`
	TokensIn     int     `json:"tokens_in"`
	TokensOut    int     `json:"tokens_out"`
	CostUSD      float64 `json:"cost_usd"`
	ErrorCount   int     `json:"error_count"`
	AvgLatencyMs int     `json:"avg_latency_ms"`
}

// SummarizeUsage computes a UsageSummary from a slice of UsageLogs.
// This is the in-memory path; the DB path uses SQL aggregation.
func SummarizeUsage(logs []UsageLog) UsageSummary {
	s := UsageSummary{}
	if len(logs) == 0 {
		return s
	}

	var totalLatency int64
	for _, l := range logs {
		s.TotalRequests++
		if l.IsPaid {
			s.PaidRequests++
		} else {
			s.UnpaidRequests++
		}
		s.TotalTokensIn += l.TokensInput
		s.TotalTokensOut += l.TokensOutput
		s.TotalCostUSD += l.CostUSD
		s.TotalSavingsUSD += l.ProjectedSavingsUSD
		if l.ErrorMessage != "" {
			s.ErrorCount++
			s.ErrorCostUSD += l.CostUSD
		}
		totalLatency += int64(l.LatencyMs)
	}
	s.AvgLatencyMs = int(totalLatency / int64(s.TotalRequests))
	return s
}

// BreakdownByProvider computes per-provider stats from a slice of UsageLogs.
func BreakdownByProvider(logs []UsageLog) []ProviderBreakdown {
	m := map[string]*ProviderBreakdown{}
	for _, l := range logs {
		pb, ok := m[l.ProviderUsed]
		if !ok {
			pb = &ProviderBreakdown{Provider: l.ProviderUsed}
			m[l.ProviderUsed] = pb
		}
		pb.RequestCount++
		pb.TokensIn += l.TokensInput
		pb.TokensOut += l.TokensOutput
		pb.CostUSD += l.CostUSD
		if l.ErrorMessage != "" {
			pb.ErrorCount++
		}
	}

	result := make([]ProviderBreakdown, 0, len(m))
	for _, pb := range m {
		result = append(result, *pb)
	}
	return result
}
