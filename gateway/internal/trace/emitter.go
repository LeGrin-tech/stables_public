package trace

import (
	"encoding/json"
	"log"
	"net/http"
)

// Store is the interface for trace event persistence.
type Store interface {
	Insert(e *Event) error
}

// Emitter emits semantic trace events for an LLM request lifecycle.
// Safe for concurrent use. Nil-safe: methods are no-ops if Emitter is nil.
type Emitter struct {
	store Store
}

// NewEmitter creates an emitter backed by the given store.
func NewEmitter(store Store) *Emitter {
	return &Emitter{store: store}
}

// EmitIngress records a request ingress event with prompt shape analysis.
func (e *Emitter) EmitIngress(r *http.Request, requestID string, body []byte, model string, stream bool) {
	if e == nil || !Enabled() {
		return
	}

	shape := BuildPromptShape(body)
	payload := map[string]interface{}{
		"model":        model,
		"stream":       stream,
		"prompt_shape": shape,
	}
	payloadJSON, _ := json.Marshal(payload)

	event := &Event{
		TraceID:   traceIDFromRequest(r, requestID),
		RunID:     r.Header.Get("X-Run-Id"),
		RequestID: requestID,
		SessionID: r.Header.Get("X-Session-Id"),
		TurnID:    r.Header.Get("X-Turn-Id"),
		EventSeq:  0,
		EventType: "ingress",
		Arm:       armFromRequest(r),
		Payload:   string(payloadJSON),
	}

	if err := e.store.Insert(event); err != nil {
		log.Printf("WARN: trace ingress event failed: %v", err)
	}
}

// EmitEgress records a request completion event with routing outcome.
func (e *Emitter) EmitEgress(r *http.Request, requestID string, provider string, model string, statusCode int, latencyMs int, usedFallback bool) {
	if e == nil || !Enabled() {
		return
	}

	payload := map[string]interface{}{
		"provider":      provider,
		"model":         model,
		"status_code":   statusCode,
		"latency_ms":    latencyMs,
		"used_fallback": usedFallback,
	}
	payloadJSON, _ := json.Marshal(payload)

	event := &Event{
		TraceID:   traceIDFromRequest(r, requestID),
		RunID:     r.Header.Get("X-Run-Id"),
		RequestID: requestID,
		SessionID: r.Header.Get("X-Session-Id"),
		TurnID:    r.Header.Get("X-Turn-Id"),
		EventSeq:  1,
		EventType: "egress",
		Arm:       armFromRequest(r),
		Payload:   string(payloadJSON),
	}

	if err := e.store.Insert(event); err != nil {
		log.Printf("WARN: trace egress event failed: %v", err)
	}
}

func traceIDFromRequest(r *http.Request, fallback string) string {
	if id := r.Header.Get("X-Trace-Id"); id != "" {
		return id
	}
	return fallback
}

func armFromRequest(r *http.Request) string {
	if arm := r.Header.Get("X-Semantic-Arm"); arm != "" {
		return arm
	}
	return "default"
}
