package store

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stables-dev/stables/gateway/internal/trace"
)

func TestTraceStoreInsert(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewTraceStore(db)
	event := &trace.Event{
		TraceID:   "trace-1",
		EventSeq:  7,
		EventType: "route.selected",
	}

	mock.ExpectExec(regexp.QuoteMeta(`
		INSERT INTO semantic_trace_events (
			trace_id, run_id, request_id, session_id, turn_id,
			event_seq, event_type, arm, client_id,
			agent_name, agent_role, payload_json
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`)).
		WithArgs("trace-1", nil, nil, nil, nil, 7, "route.selected", nil, nil, nil, nil, nil).
		WillReturnResult(sqlmock.NewResult(1, 1))

	if err := store.Insert(event); err != nil {
		t.Fatalf("Insert: %v", err)
	}
}

func TestTraceStoreQueryByTraceIDUsesDefaultLimit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewTraceStore(db)
	rows := sqlmock.NewRows([]string{
		"trace_id", "run_id", "request_id", "session_id", "turn_id",
		"event_seq", "event_type", "arm", "client_id", "agent_name", "agent_role", "payload_json",
	}).AddRow(
		"trace-1", "run-1", "req-1", "session-1", "turn-1",
		1, "route.selected", "cheap-first", "client-1", "router", "planner", `{"ok":true}`,
	)

	mock.ExpectQuery(regexp.QuoteMeta(`
		SELECT trace_id, COALESCE(run_id,''), COALESCE(request_id,''),
		       COALESCE(session_id,''), COALESCE(turn_id,''),
		       event_seq, event_type, COALESCE(arm,''),
		       COALESCE(client_id,''), COALESCE(agent_name,''),
		       COALESCE(agent_role,''), COALESCE(payload_json,'')
		FROM semantic_trace_events
		WHERE trace_id = $1
		ORDER BY event_seq ASC
		LIMIT $2`)).
		WithArgs("trace-1", 100).
		WillReturnRows(rows)

	events, err := store.QueryByTraceID("trace-1", 0)
	if err != nil {
		t.Fatalf("QueryByTraceID: %v", err)
	}
	if len(events) != 1 || events[0].AgentRole != "planner" {
		t.Fatalf("events = %+v, want AgentRole planner", events)
	}
}

func TestTraceStoreDeleteOlderThan(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer db.Close()

	store := NewTraceStore(db)
	cutoff := time.Now().UTC()
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM semantic_trace_events WHERE created_at < $1")).
		WithArgs(cutoff).
		WillReturnResult(sqlmock.NewResult(0, 4))

	affected, err := store.DeleteOlderThan(cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if affected != 4 {
		t.Fatalf("affected = %d, want 4", affected)
	}

	execErr := errors.New("delete failed")
	mock.ExpectExec(regexp.QuoteMeta("DELETE FROM semantic_trace_events WHERE created_at < $1")).
		WithArgs(cutoff).
		WillReturnError(execErr)

	_, err = store.DeleteOlderThan(cutoff)
	if !errors.Is(err, execErr) {
		t.Fatalf("err = %v, want wrapped %v", err, execErr)
	}
}
