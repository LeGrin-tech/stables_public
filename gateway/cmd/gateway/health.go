package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"time"

	bifrost "github.com/maximhq/bifrost/core"

	"github.com/stables-dev/stables/gateway/internal/providers/health"
)

var (
	startTime     time.Time
	startOnce     sync.Once
	dbConn        *sql.DB
	dbMu          sync.RWMutex
	gwInst        *bifrost.Bifrost
	gwMu          sync.RWMutex
	healthMu      sync.RWMutex
	healthMonInst *health.Monitor
)

func init() {
	startOnce.Do(func() {
		startTime = time.Now()
	})
}

func setDB(conn *sql.DB) {
	dbMu.Lock()
	defer dbMu.Unlock()
	dbConn = conn
}

func getDB() *sql.DB {
	dbMu.RLock()
	defer dbMu.RUnlock()
	return dbConn
}

func setGateway(gw *bifrost.Bifrost) {
	gwMu.Lock()
	defer gwMu.Unlock()
	gwInst = gw
}

func getGateway() *bifrost.Bifrost {
	gwMu.RLock()
	defer gwMu.RUnlock()
	return gwInst
}

func setHealthMonitor(m *health.Monitor) {
	healthMu.Lock()
	defer healthMu.Unlock()
	healthMonInst = m
}

func getHealthMonitor() *health.Monitor {
	healthMu.RLock()
	defer healthMu.RUnlock()
	return healthMonInst
}

// ProviderStatus represents a provider's current state.
type ProviderStatus struct {
	Status         string `json:"status"`
	Reason         string `json:"reason,omitempty"`
	LatencyMs      int    `json:"latency_ms,omitempty"`
	AuthState      string `json:"auth_state,omitempty"`
	QuotaState     string `json:"quota_state,omitempty"`
	TransportState string `json:"transport_state,omitempty"`
}

// DatabaseStatus represents the database connection state.
type DatabaseStatus struct {
	Status string `json:"status"`
}

// BifrostStatus represents the Bifrost core gateway state.
type BifrostStatus struct {
	Initialized bool `json:"initialized"`
}

// HealthResponse is the JSON response for GET /health.
type HealthResponse struct {
	Status        string                    `json:"status"`
	Version       string                    `json:"version"`
	UptimeSeconds float64                   `json:"uptime_seconds"`
	Providers     map[string]ProviderStatus `json:"providers"`
	Database      DatabaseStatus            `json:"database"`
	Bifrost       BifrostStatus             `json:"bifrost"`
	Timestamp     string                    `json:"timestamp"`
}

// ValidProviderStatuses enumerates allowed provider status values.
var ValidProviderStatuses = map[string]bool{
	"healthy":      true,
	"degraded":     true,
	"exhausted":    true,
	"unconfigured": true,
	"error":        true,
}

// keyProviders are the providers that must be available for the service to be ready.
var keyProviders = []string{"codex", "copilot"}

// keyProviderHealthy returns true if at least one key provider reports "healthy"
// in the monitor's most recent cached statuses.
func keyProviderHealthy(mon *health.Monitor) bool {
	if mon == nil {
		return false
	}
	all := mon.AllStatuses()
	for _, name := range keyProviders {
		if s, ok := all[name]; ok && s.Status == "healthy" {
			return true
		}
	}
	return false
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	dbStatus := "disconnected"
	if conn := getDB(); conn != nil {
		if err := conn.PingContext(r.Context()); err == nil {
			dbStatus = "connected"
		}
	}

	bifrostInit := getGateway() != nil

	// Build provider statuses from health monitor
	// Bifrost API providers: show "configured" if env key is set, "unconfigured" otherwise
	claudeAPIStatus := ProviderStatus{Status: "unconfigured"}
	if os.Getenv("ANTHROPIC_API_KEY") != "" {
		claudeAPIStatus = ProviderStatus{Status: "configured", AuthState: "ok"}
	}
	openaiAPIStatus := ProviderStatus{Status: "unconfigured"}
	if os.Getenv("OPENAI_API_KEY") != "" {
		openaiAPIStatus = ProviderStatus{Status: "configured", AuthState: "ok"}
	}
	providerStatuses := map[string]ProviderStatus{
		"claude-api": claudeAPIStatus,
		"openai-api": openaiAPIStatus,
	}
	mon := getHealthMonitor()
	if mon != nil {
		for name, s := range mon.AllStatuses() {
			providerStatuses[name] = ProviderStatus{
				Status:         s.Status,
				Reason:         s.Reason,
				LatencyMs:      s.LatencyMs,
				AuthState:      s.AuthState,
				QuotaState:     s.QuotaState,
				TransportState: s.TransportState,
			}
		}
	}

	resp := HealthResponse{
		Status:        "ok",
		Version:       "0.1.0",
		UptimeSeconds: time.Since(startTime).Seconds(),
		Providers:     providerStatuses,
		Database:      DatabaseStatus{Status: dbStatus},
		Bifrost:       BifrostStatus{Initialized: bifrostInit},
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
	}

	httpStatus := http.StatusOK
	if !keyProviderHealthy(mon) {
		resp.Status = "degraded"
		httpStatus = http.StatusServiceUnavailable
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	json.NewEncoder(w).Encode(resp)
}
