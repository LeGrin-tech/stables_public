package health

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

// Monitor periodically checks health of all registered subscription providers.
type Monitor struct {
	registry *providers.Registry
	interval time.Duration
	mu       sync.RWMutex
	statuses map[string]providers.HealthStatus
	failures map[string]int // consecutive failure count
	stop     chan struct{}
}

const (
	defaultInterval = 30 * time.Second
	checkTimeout    = 5 * time.Second // per-provider health check timeout
	errorThreshold  = 3               // consecutive failures before marking error
)

// NewMonitor creates a health monitor for the given registry.
func NewMonitor(registry *providers.Registry, interval time.Duration) *Monitor {
	if interval == 0 {
		interval = defaultInterval
	}
	return &Monitor{
		registry: registry,
		interval: interval,
		statuses: make(map[string]providers.HealthStatus),
		failures: make(map[string]int),
		stop:     make(chan struct{}),
	}
}

// Start begins periodic health checking in a background goroutine.
func (m *Monitor) Start() {
	go m.loop()
}

// Stop signals the monitor to stop.
func (m *Monitor) Stop() {
	close(m.stop)
}

// Status returns the current health status for a provider.
func (m *Monitor) Status(name string) (providers.HealthStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.statuses[name]
	return s, ok
}

// RunChecks runs a single round of health checks synchronously.
// Intended for testing; production code uses Start/Stop.
func (m *Monitor) RunChecks() {
	m.checkAll()
}

// AllStatuses returns a copy of all current provider health statuses.
func (m *Monitor) AllStatuses() map[string]providers.HealthStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make(map[string]providers.HealthStatus, len(m.statuses))
	for k, v := range m.statuses {
		result[k] = v
	}
	return result
}

func (m *Monitor) loop() {
	// Run immediately on start
	m.checkAll()

	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			m.checkAll()
		case <-m.stop:
			return
		}
	}
}

func (m *Monitor) checkAll() {
	for _, p := range m.registry.All() {
		ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
		status := p.Health(ctx)
		cancel()

		m.mu.Lock()
		name := p.Name()

		if status.Status == "healthy" {
			m.failures[name] = 0
			status.LastSuccess = time.Now()
			m.statuses[name] = status
		} else {
			// Preserve LastSuccess from previous checks
			if prev, ok := m.statuses[name]; ok {
				status.LastSuccess = prev.LastSuccess
			}
			m.failures[name]++
			if m.failures[name] >= errorThreshold {
				status.Status = "error"
				status.Reason = "consecutive failures >= " + string(rune('0'+errorThreshold))
			}
			m.statuses[name] = status
		}
		m.mu.Unlock()

		if status.Status != "healthy" {
			log.Printf("health: %s = %s (%s)", name, status.Status, status.Reason)
		}
	}
}

// ProviderStatus returns the current status string for a provider.
// Satisfies routing.StatusChecker interface.
func (m *Monitor) ProviderStatus(name string) string {
	s, ok := m.Status(name)
	if !ok {
		return "unconfigured"
	}
	return s.Status
}

// CheckOne runs a single health check for a specific provider.
func (m *Monitor) CheckOne(name string) (providers.HealthStatus, bool) {
	p := m.registry.Get(name)
	if p == nil {
		return providers.HealthStatus{}, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	status := p.Health(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()

	if status.Status == "healthy" {
		m.failures[name] = 0
	} else {
		m.failures[name]++
		if m.failures[name] >= errorThreshold {
			status.Status = "error"
		}
	}
	m.statuses[name] = status
	return status, true
}
