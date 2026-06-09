package store

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/stables-dev/stables/gateway/internal/trace"
)

// TraceStore handles persistence for semantic trace events.
type TraceStore struct {
	db *sql.DB
}

// NewTraceStore creates a TraceStore backed by the given connection.
func NewTraceStore(db *sql.DB) *TraceStore {
	return &TraceStore{db: db}
}

// Insert writes a semantic trace event to the database.
func (s *TraceStore) Insert(e *trace.Event) error {
	_, err := s.db.Exec(`
		INSERT INTO semantic_trace_events (
			trace_id, run_id, request_id, session_id, turn_id,
			event_seq, event_type, arm, client_id,
			agent_name, agent_role, payload_json
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		e.TraceID, nilIfEmpty(e.RunID), nilIfEmpty(e.RequestID),
		nilIfEmpty(e.SessionID), nilIfEmpty(e.TurnID),
		e.EventSeq, e.EventType, nilIfEmpty(e.Arm), nilIfEmpty(e.ClientID),
		nilIfEmpty(e.AgentName), nilIfEmpty(e.AgentRole), nilIfEmpty(e.Payload),
	)
	return err
}

// QueryByTraceID returns all events for a given trace, ordered by event_seq.
func (s *TraceStore) QueryByTraceID(traceID string, limit int) ([]trace.Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT trace_id, COALESCE(run_id,''), COALESCE(request_id,''),
		       COALESCE(session_id,''), COALESCE(turn_id,''),
		       event_seq, event_type, COALESCE(arm,''),
		       COALESCE(client_id,''), COALESCE(agent_name,''),
		       COALESCE(agent_role,''), COALESCE(payload_json,'')
		FROM semantic_trace_events
		WHERE trace_id = $1
		ORDER BY event_seq ASC
		LIMIT $2`, traceID, limit)
	if err != nil {
		return nil, fmt.Errorf("query trace events: %w", err)
	}
	defer rows.Close()

	var events []trace.Event
	for rows.Next() {
		var e trace.Event
		if err := rows.Scan(
			&e.TraceID, &e.RunID, &e.RequestID,
			&e.SessionID, &e.TurnID,
			&e.EventSeq, &e.EventType, &e.Arm,
			&e.ClientID, &e.AgentName, &e.AgentRole, &e.Payload,
		); err != nil {
			return nil, fmt.Errorf("scan trace event: %w", err)
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

// DeleteOlderThan removes trace events older than the given cutoff.
func (s *TraceStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	res, err := s.db.Exec("DELETE FROM semantic_trace_events WHERE created_at < $1", cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete old trace events: %w", err)
	}
	return res.RowsAffected()
}
