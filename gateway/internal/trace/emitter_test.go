package trace

import (
	"net/http/httptest"
	"testing"
)

type mockStore struct {
	events []*Event
}

func (m *mockStore) Insert(e *Event) error {
	m.events = append(m.events, e)
	return nil
}

func TestEmitter_NilSafe(t *testing.T) {
	var e *Emitter
	// Should not panic
	e.EmitIngress(httptest.NewRequest("POST", "/", nil), "req_1", []byte(`{}`), "gpt-4", false)
	e.EmitEgress(httptest.NewRequest("POST", "/", nil), "req_1", "openai", "gpt-4", 200, 100, false)
}

func TestEmitter_DisabledByDefault(t *testing.T) {
	store := &mockStore{}
	e := NewEmitter(store)
	e.EmitIngress(httptest.NewRequest("POST", "/", nil), "req_1", []byte(`{}`), "gpt-4", false)
	if len(store.events) != 0 {
		t.Error("should not emit when SEMANTIC_TRACE_ENABLED is not set")
	}
}

func TestEmitter_EmitIngress(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")
	store := &mockStore{}
	e := NewEmitter(store)

	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("X-Trace-Id", "trace-123")
	req.Header.Set("X-Session-Id", "session-abc")

	body := []byte(`{"messages":[{"role":"user","content":"hi"}]}`)
	e.EmitIngress(req, "req_1", body, "gpt-4", false)

	if len(store.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(store.events))
	}
	ev := store.events[0]
	if ev.TraceID != "trace-123" {
		t.Errorf("TraceID = %q, want trace-123", ev.TraceID)
	}
	if ev.SessionID != "session-abc" {
		t.Errorf("SessionID = %q, want session-abc", ev.SessionID)
	}
	if ev.EventType != "ingress" {
		t.Errorf("EventType = %q, want ingress", ev.EventType)
	}
	if ev.EventSeq != 0 {
		t.Errorf("EventSeq = %d, want 0", ev.EventSeq)
	}
}

func TestEmitter_EmitEgress(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")
	store := &mockStore{}
	e := NewEmitter(store)

	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	e.EmitEgress(req, "req_2", "openai", "gpt-4", 200, 150, true)

	if len(store.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(store.events))
	}
	ev := store.events[0]
	if ev.EventType != "egress" {
		t.Errorf("EventType = %q, want egress", ev.EventType)
	}
	if ev.EventSeq != 1 {
		t.Errorf("EventSeq = %d, want 1", ev.EventSeq)
	}
	if ev.TraceID != "req_2" {
		t.Errorf("TraceID = %q, want req_2 (fallback to requestID)", ev.TraceID)
	}
}

func TestEmitter_ArmFromHeader(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")
	store := &mockStore{}
	e := NewEmitter(store)

	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("X-Semantic-Arm", "experiment-A")
	e.EmitIngress(req, "req_3", []byte(`{}`), "gpt-4", false)

	if store.events[0].Arm != "experiment-A" {
		t.Errorf("Arm = %q, want experiment-A", store.events[0].Arm)
	}
}
