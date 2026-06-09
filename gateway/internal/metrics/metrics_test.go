package metrics

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCounter_Inc(t *testing.T) {
	c := NewCounter()
	labels := map[string]string{"provider": "claude-max", "status": "200"}
	c.Inc(labels)
	c.Inc(labels)
	c.Inc(labels)

	snap := c.Snapshot()
	key := labelsKey(labels)
	if snap[key] != 3 {
		t.Errorf("expected 3, got %d", snap[key])
	}
}

func TestCounter_Add(t *testing.T) {
	c := NewCounter()
	labels := map[string]string{"provider": "claude-max"}
	c.Add(labels, 100)
	c.Add(labels, 50)

	snap := c.Snapshot()
	key := labelsKey(labels)
	if snap[key] != 150 {
		t.Errorf("expected 150, got %d", snap[key])
	}
}

func TestCounter_AddZeroNoOp(t *testing.T) {
	c := NewCounter()
	labels := map[string]string{"provider": "claude-max"}
	c.Add(labels, 0)
	c.Add(labels, -5)

	snap := c.Snapshot()
	if len(snap) != 0 {
		t.Errorf("expected no entries for zero/negative adds, got %d", len(snap))
	}
}

func TestCounter_DifferentLabels(t *testing.T) {
	c := NewCounter()
	c.Inc(map[string]string{"provider": "claude-max"})
	c.Inc(map[string]string{"provider": "openai-pro-1"})
	c.Inc(map[string]string{"provider": "claude-max"})

	snap := c.Snapshot()
	if len(snap) != 2 {
		t.Errorf("expected 2 label sets, got %d", len(snap))
	}
}

func TestGauge_Set(t *testing.T) {
	g := NewGauge()
	labels := map[string]string{"provider": "claude-max"}
	g.Set(labels, 1)

	snap := g.Snapshot()
	key := labelsKey(labels)
	if snap[key] != 1 {
		t.Errorf("expected 1, got %d", snap[key])
	}

	g.Set(labels, 0)
	snap = g.Snapshot()
	if snap[key] != 0 {
		t.Errorf("expected 0, got %d", snap[key])
	}
}

func TestStore_RecordRequest(t *testing.T) {
	s := NewStore()
	s.RecordRequest("claude-max", "claude-sonnet-4-20250514", 200, false)
	s.RecordRequest("claude-max", "claude-sonnet-4-20250514", 200, false)
	s.RecordRequest("openai-pro-1", "gpt-4o", 500, true)

	snap := s.Requests.Snapshot()
	if len(snap) != 2 {
		t.Errorf("expected 2 label sets, got %d", len(snap))
	}
}

func TestStore_Handler_PrometheusFormat(t *testing.T) {
	s := NewStore()
	s.RecordRequest("claude-max", "claude-sonnet-4-20250514", 200, false)
	s.ProviderHealth.Set(map[string]string{"provider": "claude-max"}, 1)

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/metrics", nil)
	s.Handler()(w, req)

	body := w.Body.String()

	if !strings.Contains(body, "llm_router_requests_total") {
		t.Error("expected llm_router_requests_total in output")
	}
	if !strings.Contains(body, "# TYPE llm_router_requests_total counter") {
		t.Error("expected TYPE annotation")
	}
	if !strings.Contains(body, "provider=claude-max") {
		t.Error("expected provider label")
	}
	if !strings.Contains(body, "llm_router_provider_health") {
		t.Error("expected provider health gauge")
	}
	if !strings.Contains(body, "llm_router_uptime_seconds") {
		t.Error("expected uptime metric")
	}
	if w.Header().Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("unexpected content-type: %s", w.Header().Get("Content-Type"))
	}
}

func TestStore_RecordTokens(t *testing.T) {
	s := NewStore()
	s.RecordTokens("claude-max", 1000, 500)
	s.RecordTokens("claude-max", 200, 100)

	inSnap := s.TokensIn.Snapshot()
	outSnap := s.TokensOut.Snapshot()

	inKey := labelsKey(map[string]string{"provider": "claude-max"})
	if inSnap[inKey] != 1200 {
		t.Errorf("expected tokens_in 1200, got %d", inSnap[inKey])
	}
	if outSnap[inKey] != 600 {
		t.Errorf("expected tokens_out 600, got %d", outSnap[inKey])
	}
}

func TestLabelsKey_Sorted(t *testing.T) {
	key1 := labelsKey(map[string]string{"b": "2", "a": "1"})
	key2 := labelsKey(map[string]string{"a": "1", "b": "2"})
	if key1 != key2 {
		t.Errorf("label keys should be deterministic regardless of map order: %s vs %s", key1, key2)
	}
}
