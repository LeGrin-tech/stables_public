package store

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func TestFallbackAttemptStoreInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewFallbackAttemptStore(db)
	attempt := &models.FallbackAttempt{
		RootRequestID:  "root-1",
		RequestID:      "req-1",
		HopSeq:         2,
		TargetProvider: "openai",
		TargetModel:    "gpt-5.4",
		TriggerStatus:  429,
		LatencyMs:      345,
		Succeeded:      true,
	}

	mock.ExpectExec(regexp.QuoteMeta(`
		INSERT INTO fallback_attempts (
			root_request_id, request_id, hop_seq,
			source_provider, source_model,
			target_provider, target_model,
			decision_reason, trigger_error_type, trigger_status,
			latency_ms, succeeded
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`)).
		WithArgs(
			"root-1", "req-1", 2,
			nil, nil,
			"openai", "gpt-5.4",
			nil, nil, 429,
			345, true,
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := store.Insert(attempt); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestFallbackAttemptStoreQueryByRootRequestUsesDefaultLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewFallbackAttemptStore(db)
	createdAt := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "root_request_id", "request_id", "hop_seq",
		"source_provider", "source_model",
		"target_provider", "target_model",
		"decision_reason", "trigger_error_type",
		"trigger_status", "latency_ms", "succeeded", "created_at",
	}).AddRow(
		1, "root-1", "req-1", 1,
		"copilot", "claude", "openai", "gpt-5.4",
		"retryable_error", "timeout", 500, 123, false, createdAt,
	)

	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT id, root_request_id, request_id, hop_seq,
		       COALESCE(source_provider,''), COALESCE(source_model,''),
		       target_provider, target_model,
		       COALESCE(decision_reason,''), COALESCE(trigger_error_type,''),
		       trigger_status, latency_ms, succeeded, created_at
		FROM fallback_attempts
		WHERE root_request_id = $1
		ORDER BY hop_seq ASC
		LIMIT $2`)).
		WithArgs("root-1", 50).
		WillReturnRows(rows)

	attempts, err := store.QueryByRootRequest("root-1", 0)
	if err != nil {
		t.Fatalf("QueryByRootRequest: %v", err)
	}
	if len(attempts) != 1 {
		t.Fatalf("len(attempts) = %d, want 1", len(attempts))
	}
	if attempts[0].TargetModel != "gpt-5.4" {
		t.Fatalf("TargetModel = %q, want gpt-5.4", attempts[0].TargetModel)
	}
	if attempts[0].CreatedAt != createdAt {
		t.Fatalf("CreatedAt = %v, want %v", attempts[0].CreatedAt, createdAt)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestFallbackAttemptStoreQueryByRootRequestScanError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewFallbackAttemptStore(db)
	rows := sqlmock.NewRows([]string{
		"id", "root_request_id", "request_id", "hop_seq",
		"source_provider", "source_model",
		"target_provider", "target_model",
		"decision_reason", "trigger_error_type",
		"trigger_status", "latency_ms", "succeeded", "created_at",
	}).AddRow(
		1, "root-1", "req-1", "bad-hop",
		"copilot", "claude", "openai", "gpt-5.4",
		"retryable_error", "timeout", 500, 123, false, time.Now().UTC(),
	)

	mock.ExpectQuery("SELECT id, root_request_id").WithArgs("root-1", 10).WillReturnRows(rows)

	_, err = store.QueryByRootRequest("root-1", 10)
	if err == nil || err.Error() == "" || !regexp.MustCompile(`scan fallback attempt`).MatchString(err.Error()) {
		t.Fatalf("err = %v, want scan fallback attempt", err)
	}
}

func TestFallbackAttemptStoreDeleteOlderThan(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewFallbackAttemptStore(db)
	cutoff := time.Now().UTC()

	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM fallback_attempts WHERE created_at < $1")).
		WithArgs(cutoff).
		WillReturnResult(sqlmock.NewResult(0, 3))

	affected, err := store.DeleteOlderThan(cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if affected != 3 {
		t.Fatalf("affected = %d, want 3", affected)
	}

	execErr := errors.New("delete failed")
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM fallback_attempts WHERE created_at < $1")).
		WithArgs(cutoff).
		WillReturnError(execErr)

	_, err = store.DeleteOlderThan(cutoff)
	if !errors.Is(err, execErr) {
		t.Fatalf("err = %v, want wrapped %v", err, execErr)
	}
}
