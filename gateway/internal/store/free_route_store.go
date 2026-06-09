package store

import (
	"database/sql"
	"fmt"
	"time"
)

// FreeRouteHealth holds local health signals for a provider's free routes.
type FreeRouteHealth struct {
	Provider             string   `json:"provider"`
	FreeRequestCount     int      `json:"free_request_count"`
	FreeErrorCount       int      `json:"free_error_count"`
	FreeFallbackCount    int      `json:"free_fallback_count"`
	FreeHighLatencyCount int      `json:"free_high_latency_count"`
	SaturationStatus     string   `json:"saturation_status"`
	Hints                []string `json:"hints"`
}

// IncidentCluster represents a provider+model error cluster.
type IncidentCluster struct {
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	ErrorCount    int    `json:"error_count"`
	FallbackCount int    `json:"fallback_count"`
	LatestAt      string `json:"latest_at"`
}

// AlternateSuggestion is a healthier free-model alternative.
type AlternateSuggestion struct {
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	RequestCount int    `json:"request_count"`
	ErrorCount   int    `json:"error_count"`
	LastSeenAt   string `json:"last_seen_at"`
}

// FreeRouteStore handles free-route health queries.
type FreeRouteStore struct {
	db *sql.DB
}

// NewFreeRouteStore creates a FreeRouteStore.
func NewFreeRouteStore(db *sql.DB) *FreeRouteStore {
	return &FreeRouteStore{db: db}
}

// QueryHealth returns local health signals for a provider's free routes within the given period.
func (s *FreeRouteStore) QueryHealth(provider string, since time.Time) (*FreeRouteHealth, error) {
	q := `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE error_message IS NOT NULL AND error_message != ''),
			COUNT(*) FILTER (WHERE array_length(fallback_chain, 1) > 0),
			COUNT(*) FILTER (WHERE latency_ms >= 10000)
		FROM usage_logs
		WHERE provider_used = $1
		  AND created_at >= $2
		  AND is_paid = false`

	h := &FreeRouteHealth{Provider: provider}
	err := s.db.QueryRow(q, provider, since).Scan(
		&h.FreeRequestCount, &h.FreeErrorCount,
		&h.FreeFallbackCount, &h.FreeHighLatencyCount,
	)
	if err != nil {
		return nil, fmt.Errorf("query free route health: %w", err)
	}

	h.SaturationStatus, h.Hints = deriveSaturation(h)
	return h, nil
}

// QueryIncidentClusters returns top error clusters for a provider.
func (s *FreeRouteStore) QueryIncidentClusters(provider string, since time.Time, limit int) ([]IncidentCluster, error) {
	if limit <= 0 || limit > 20 {
		limit = 5
	}

	q := `
		SELECT provider_used, model_actual,
		       COUNT(*) AS error_count,
		       COUNT(*) FILTER (WHERE array_length(fallback_chain, 1) > 0) AS fallback_count,
		       MAX(created_at)::text AS latest_at
		FROM usage_logs
		WHERE provider_used = $1
		  AND created_at >= $2
		  AND is_paid = false
		  AND error_message IS NOT NULL AND error_message != ''
		GROUP BY provider_used, model_actual
		ORDER BY error_count DESC
		LIMIT $3`

	rows, err := s.db.Query(q, provider, since, limit)
	if err != nil {
		return nil, fmt.Errorf("query incident clusters: %w", err)
	}
	defer rows.Close()

	var clusters []IncidentCluster
	for rows.Next() {
		var c IncidentCluster
		if err := rows.Scan(&c.Provider, &c.Model, &c.ErrorCount, &c.FallbackCount, &c.LatestAt); err != nil {
			return nil, err
		}
		clusters = append(clusters, c)
	}
	return clusters, rows.Err()
}

// QueryAlternateSuggestions returns the healthiest free-model alternatives excluding a given model.
func (s *FreeRouteStore) QueryAlternateSuggestions(excludeProvider string, since time.Time, limit int) ([]AlternateSuggestion, error) {
	if limit <= 0 || limit > 10 {
		limit = 3
	}

	q := `
		SELECT provider_used, model_actual,
		       COUNT(*) AS request_count,
		       COUNT(*) FILTER (WHERE error_message IS NOT NULL AND error_message != '') AS error_count,
		       MAX(created_at)::text AS last_seen_at
		FROM usage_logs
		WHERE created_at >= $1
		  AND is_paid = false
		  AND provider_used != $2
		GROUP BY provider_used, model_actual
		ORDER BY error_count ASC, request_count DESC
		LIMIT $3`

	rows, err := s.db.Query(q, since, excludeProvider, limit)
	if err != nil {
		return nil, fmt.Errorf("query alternate suggestions: %w", err)
	}
	defer rows.Close()

	var suggestions []AlternateSuggestion
	for rows.Next() {
		var a AlternateSuggestion
		if err := rows.Scan(&a.Provider, &a.Model, &a.RequestCount, &a.ErrorCount, &a.LastSeenAt); err != nil {
			return nil, err
		}
		suggestions = append(suggestions, a)
	}
	return suggestions, rows.Err()
}

func deriveSaturation(h *FreeRouteHealth) (string, []string) {
	var hints []string

	if h.FreeErrorCount > 0 {
		hints = append(hints, "errors observed on free routes")
	}
	if h.FreeFallbackCount > 0 {
		hints = append(hints, "fallbacks used on free routes")
	}
	if h.FreeHighLatencyCount > 0 {
		hints = append(hints, "slow requests (≥10s) observed on free routes")
	}

	status := "healthy"
	if h.FreeErrorCount > 0 {
		status = "degraded"
	} else if h.FreeFallbackCount > 0 || h.FreeHighLatencyCount > 0 {
		status = "watch"
	}

	return status, hints
}
