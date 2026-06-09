package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/stables-dev/stables/gateway/internal/store"
	"github.com/stables-dev/stables/gateway/internal/usage"
)

// setupRetention configures and starts the usage retention cleanup runner.
func setupRetention(usageStore *store.UsageStore, fallbackStore *store.FallbackAttemptStore, traceStore *store.TraceStore) *store.RetentionRunner {
	if usageStore == nil {
		return nil
	}

	retentionDays := 90
	if rd := os.Getenv("RETENTION_DAYS"); rd != "" {
		if d, err := fmt.Sscanf(rd, "%d", &retentionDays); d == 1 && err == nil && retentionDays > 0 {
			// valid
		} else {
			retentionDays = 90
		}
	}

	retention := store.NewRetentionRunner(
		usageStore,
		fallbackStore,
		time.Duration(retentionDays)*24*time.Hour,
		6*time.Hour,
	)
	if traceStore != nil {
		retention.SetTraceStore(traceStore)
	}
	retention.Start()
	log.Printf("retention cleanup enabled: %d days, check every 6h", retentionDays)

	return retention
}

// newUsageLogger creates an async usage logger if usage store is available.
func newUsageLogger(usageStore *store.UsageStore) *usage.Logger {
	if usageStore == nil {
		return nil
	}
	return usage.NewLogger(usageStore, 256)
}
