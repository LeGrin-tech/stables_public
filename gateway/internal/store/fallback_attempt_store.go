package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// FallbackAttemptStore handles persistence for fallback attempt records.
type FallbackAttemptStore struct {
	db *sql.DB
}

// NewFallbackAttemptStore creates a FallbackAttemptStore backed by the given connection.
func NewFallbackAttemptStore(db *sql.DB) *FallbackAttemptStore {
	return &FallbackAttemptStore{db: db}
}

// Insert writes a fallback attempt row to the database.
func (s *FallbackAttemptStore) Insert(a *models.FallbackAttempt) error {
	_, err := s.db.Exec(`
		INSERT INTO fallback_attempts (
			root_request_id, request_id, hop_seq,
			source_provider, source_model,
			target_provider, target_model,
			decision_reason, trigger_error_type, trigger_status,
			latency_ms, succeeded
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		a.RootRequestID,
		a.RequestID,
		a.HopSeq,
		nilIfEmpty(a.SourceProvider),
		nilIfEmpty(a.SourceModel),
		a.TargetProvider,
		a.TargetModel,
		nilIfEmpty(a.DecisionReason),
		nilIfEmpty(a.TriggerErrorType),
		a.TriggerStatus,
		a.LatencyMs,
		a.Succeeded,
	)
	return err
}

// QueryByRootRequest returns all fallback attempts for a given root request, ordered by hop_seq.
func (s *FallbackAttemptStore) QueryByRootRequest(rootRequestID string, limit int) ([]models.FallbackAttempt, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	q := `
		SELECT id, root_request_id, request_id, hop_seq,
		       COALESCE(source_provider,''), COALESCE(source_model,''),
		       target_provider, target_model,
		       COALESCE(decision_reason,''), COALESCE(trigger_error_type,''),
		       trigger_status, latency_ms, succeeded, created_at
		FROM fallback_attempts
		WHERE root_request_id = $1
		ORDER BY hop_seq ASC
		LIMIT $2`

	rows, err := s.db.Query(q, rootRequestID, limit)
	if err != nil {
		return nil, fmt.Errorf("query fallback attempts: %w", err)
	}
	defer rows.Close()

	var attempts []models.FallbackAttempt
	for rows.Next() {
		var a models.FallbackAttempt
		if err := rows.Scan(
			&a.ID, &a.RootRequestID, &a.RequestID, &a.HopSeq,
			&a.SourceProvider, &a.SourceModel,
			&a.TargetProvider, &a.TargetModel,
			&a.DecisionReason, &a.TriggerErrorType,
			&a.TriggerStatus, &a.LatencyMs, &a.Succeeded, &a.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan fallback attempt: %w", err)
		}
		attempts = append(attempts, a)
	}
	return attempts, rows.Err()
}

// DeleteOlderThan removes fallback attempt rows with created_at before the given cutoff.
func (s *FallbackAttemptStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	res, err := s.db.Exec("DELETE FROM fallback_attempts WHERE created_at < $1", cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete old fallback attempts: %w", err)
	}
	return res.RowsAffected()
}
