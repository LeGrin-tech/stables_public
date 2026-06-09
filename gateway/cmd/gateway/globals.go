package main

import (
	"database/sql"

	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/store"

	bifrost "github.com/maximhq/bifrost/core"
)

// Package-level globals for stores and connections.
// These are initialized in main() and used by route handlers.
var (
	conn          *sql.DB
	clientStore   *store.ClientStore
	usageStore    *store.UsageStore
	fallbackStore *store.FallbackAttemptStore
	traceStore    *store.TraceStore
	healthMon     *health.Monitor
	gateway       *bifrost.Bifrost
)
