package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Counter is a thread-safe monotonically increasing counter with labels.
type Counter struct {
	mu     sync.RWMutex
	values map[string]*atomic.Int64
}

// NewCounter creates a new labeled counter.
func NewCounter() *Counter {
	return &Counter{values: make(map[string]*atomic.Int64)}
}

// Inc increments the counter for the given label set.
func (c *Counter) Inc(labels map[string]string) {
	c.Add(labels, 1)
}

// Add increments the counter by n for the given label set.
func (c *Counter) Add(labels map[string]string, n int64) {
	if n <= 0 {
		return
	}
	key := labelsKey(labels)
	c.mu.RLock()
	v, ok := c.values[key]
	c.mu.RUnlock()
	if ok {
		v.Add(n)
		return
	}

	c.mu.Lock()
	if v, ok = c.values[key]; ok {
		c.mu.Unlock()
		v.Add(n)
		return
	}
	v = &atomic.Int64{}
	v.Store(n)
	c.values[key] = v
	c.mu.Unlock()
}

// Snapshot returns all label→value pairs.
func (c *Counter) Snapshot() map[string]int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap := make(map[string]int64, len(c.values))
	for k, v := range c.values {
		snap[k] = v.Load()
	}
	return snap
}

// Gauge is a thread-safe gauge with labels.
type Gauge struct {
	mu     sync.RWMutex
	values map[string]*atomic.Int64
}

// NewGauge creates a new labeled gauge.
func NewGauge() *Gauge {
	return &Gauge{values: make(map[string]*atomic.Int64)}
}

// Set sets the gauge to the given value.
func (g *Gauge) Set(labels map[string]string, value int64) {
	key := labelsKey(labels)
	g.mu.RLock()
	v, ok := g.values[key]
	g.mu.RUnlock()
	if ok {
		v.Store(value)
		return
	}

	g.mu.Lock()
	if v, ok = g.values[key]; ok {
		g.mu.Unlock()
		v.Store(value)
		return
	}
	v = &atomic.Int64{}
	v.Store(value)
	g.values[key] = v
	g.mu.Unlock()
}

// Snapshot returns all label→value pairs.
func (g *Gauge) Snapshot() map[string]int64 {
	g.mu.RLock()
	defer g.mu.RUnlock()
	snap := make(map[string]int64, len(g.values))
	for k, v := range g.values {
		snap[k] = v.Load()
	}
	return snap
}

// Store holds all gateway metrics.
type Store struct {
	Requests       *Counter // llm_router_requests_total{provider,model,status,is_paid}
	TokensIn       *Counter // llm_router_tokens_input_total{provider}
	TokensOut      *Counter // llm_router_tokens_output_total{provider}
	Fallbacks      *Counter // llm_router_fallback_total{from_provider,to_provider}
	ProviderHealth *Gauge   // llm_router_provider_health{provider}
}

// NewStore creates a metrics store with all metric types.
func NewStore() *Store {
	return &Store{
		Requests:       NewCounter(),
		TokensIn:       NewCounter(),
		TokensOut:      NewCounter(),
		Fallbacks:      NewCounter(),
		ProviderHealth: NewGauge(),
	}
}

// RecordRequest logs a request metric.
func (s *Store) RecordRequest(provider, model string, statusCode int, isPaid bool) {
	paid := "false"
	if isPaid {
		paid = "true"
	}
	s.Requests.Inc(map[string]string{
		"provider": provider,
		"model":    model,
		"status":   fmt.Sprintf("%d", statusCode),
		"is_paid":  paid,
	})
}

// RecordTokens logs token usage.
func (s *Store) RecordTokens(provider string, tokensIn, tokensOut int) {
	labels := map[string]string{"provider": provider}
	s.TokensIn.Add(labels, int64(tokensIn))
	s.TokensOut.Add(labels, int64(tokensOut))
}

// Handler returns an HTTP handler that serves metrics in Prometheus text format.
func (s *Store) Handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")

		var lines []string
		lines = append(lines, formatCounter("llm_router_requests_total", s.Requests)...)
		lines = append(lines, formatCounter("llm_router_tokens_input_total", s.TokensIn)...)
		lines = append(lines, formatCounter("llm_router_tokens_output_total", s.TokensOut)...)
		lines = append(lines, formatCounter("llm_router_fallback_total", s.Fallbacks)...)
		lines = append(lines, formatGauge("llm_router_provider_health", s.ProviderHealth)...)

		// Add uptime
		lines = append(lines, fmt.Sprintf("llm_router_uptime_seconds %d", int(time.Since(startTime).Seconds())))

		fmt.Fprint(w, strings.Join(lines, "\n")+"\n")
	}
}

var startTime = time.Now()

func labelsKey(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + labels[k]
	}
	return strings.Join(parts, ",")
}

func formatCounter(name string, c *Counter) []string {
	snap := c.Snapshot()
	if len(snap) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("# TYPE %s counter", name)}
	for labels, val := range snap {
		if labels == "" {
			lines = append(lines, fmt.Sprintf("%s %d", name, val))
		} else {
			lines = append(lines, fmt.Sprintf("%s{%s} %d", name, labels, val))
		}
	}
	return lines
}

func formatGauge(name string, g *Gauge) []string {
	snap := g.Snapshot()
	if len(snap) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("# TYPE %s gauge", name)}
	for labels, val := range snap {
		if labels == "" {
			lines = append(lines, fmt.Sprintf("%s %d", name, val))
		} else {
			lines = append(lines, fmt.Sprintf("%s{%s} %d", name, labels, val))
		}
	}
	return lines
}
