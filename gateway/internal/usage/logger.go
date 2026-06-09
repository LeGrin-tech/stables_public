package usage

import (
	"log"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
)

// Logger provides async, non-blocking usage logging.
// Logging failures never block the request path.
type Logger struct {
	ch    chan *models.UsageLog
	store *store.UsageStore
}

// NewLogger creates a Logger that writes via the given store.
// bufSize controls the channel buffer; logs are dropped if full.
func NewLogger(s *store.UsageStore, bufSize int) *Logger {
	if bufSize <= 0 {
		bufSize = 256
	}
	l := &Logger{
		ch:    make(chan *models.UsageLog, bufSize),
		store: s,
	}
	go l.drain()
	return l
}

// Log enqueues a usage log entry. Non-blocking: drops silently if buffer is full.
func (l *Logger) Log(entry *models.UsageLog) {
	select {
	case l.ch <- entry:
	default:
		log.Printf("WARN: usage log channel full, dropping entry for model=%s", entry.ModelRequested)
	}
}

func (l *Logger) drain() {
	for entry := range l.ch {
		if err := l.store.Insert(entry); err != nil {
			log.Printf("ERROR: usage log insert failed: %v", err)
		}
	}
}

// Close stops the logger drain goroutine. Call during shutdown.
func (l *Logger) Close() {
	close(l.ch)
}

// IsPaidProvider returns true if the provider is a pay-as-you-go API provider.
func IsPaidProvider(provider string) bool {
	provider = routing.CanonicalProviderName(provider)
	switch provider {
	case "openai", "anthropic":
		return true
	default:
		return false
	}
}
