package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/db"
	"github.com/stables-dev/stables/gateway/internal/dedup"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/notify"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/providers/health"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
	"github.com/stables-dev/stables/gateway/internal/trace"
	"github.com/stables-dev/stables/gateway/internal/usage"
)

func main() {
	port := os.Getenv("PORT")
	adminKey := os.Getenv("ADMIN_API_KEY")

	// Database (optional — gateway starts without DB for dev)
	conn = setupDatabase()
	if conn != nil {
		defer conn.Close()
		setDB(conn)
	}

	// Initialize Bifrost core
	gateway = setupBifrost()
	setGateway(gateway)

	// Stores
	clientStore, usageStore, fallbackStore, traceStore = setupStores(conn)

	// Seed clients from env
	seedClients(clientStore)

	// Usage logger
	usageLogger := newUsageLogger(usageStore)
	if usageLogger != nil {
		defer usageLogger.Close()
	}

	// Retention cleanup
	retention := setupRetention(usageStore, fallbackStore, traceStore)
	if retention != nil {
		defer retention.Stop()
	}

	// Auth middleware
	authMW := newAuthMiddleware(clientStore, adminKey)

	// Rate limiter
	limiter := newRateLimiter()

	// Public routes
	mux := http.NewServeMux()
	metricsStore := metrics.NewStore()
	registerPublicRoutes(mux, metricsStore)

	// Subscription provider registry
	registry := providers.NewRegistry()
	registerSubProviders(registry)

	// Health monitor for subscription providers
	healthMon = health.NewMonitor(registry, 0)
	healthMon.Start()
	defer healthMon.Stop()
	setHealthMonitor(healthMon)

	// Quota tracker and disabled set
	quotaTracker := routing.NewQuotaTracker(5 * time.Hour)
	disabledSet := routing.NewDisabledSet()

	// Circuit breaker and composite status
	alertNotifier := notify.NotifierFromURL(os.Getenv("ALERT_WEBHOOK_URL"))
	circuitBreaker := routing.NewCircuitBreaker(alertNotifier)
	compositeStatus := routing.NewCompositeStatus(healthMon, quotaTracker, disabledSet)
	compositeStatus.SetCircuitBreaker(circuitBreaker)

	// Per-provider concurrency semaphore.
	// Default: 20 in-flight requests per provider. Override with PROVIDER_MAX_CONCURRENCY.
	maxConcurrency := routing.DefaultMaxConcurrency
	if v := os.Getenv("PROVIDER_MAX_CONCURRENCY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			maxConcurrency = n
		}
	}
	providerSema := routing.NewProviderSemaphore(maxConcurrency)

	// Build routing engine
	routingEngine := routing.NewEngine(buildRoutingConfig(registry), compositeStatus)

	// Wire LLM handler
	llm := wireLLMHandler(gateway, usageLogger, registry, quotaTracker, circuitBreaker, providerSema, metricsStore, usageStore, fallbackStore, traceStore)
	llm.SetEngine(routingEngine)
	smartAdmin := handlers.NewSmartAdminHandler(usageStore, models.DefaultSmartConfig())
	llm.SetSmartConfig(smartAdmin)

	// BYOK resolver
	var modalityBYOK handlers.ModalityBYOKResolver
	if conn != nil {
		accountStore := store.NewProviderAccountStore(conn)
		byokResolver := byok.NewResolver(accountStore)
		llm.SetBYOKResolver(byokResolver)
		modalityBYOK = handlers.NewModalityBYOKAdapter(func(ctx context.Context, clientID, provider string) (string, string, error) {
			cred, err := byokResolver.Resolve(ctx, clientID, provider)
			if err != nil || cred == nil {
				return "", "", err
			}
			return cred.APIKey, cred.Owner, nil
		})
	}

	// Response cache
	respCache := setupResponseCache(os.Getenv("REDIS_URL"), llm)

	// Protected routes
	registerProtectedRoutes(mux, llm, authMW, limiter, usageLogger, gateway, modalityBYOK)

	// Admin routes
	adminMux := http.NewServeMux()
	registerAdminRoutes(adminMux, authMW, registry, healthMon, quotaTracker, disabledSet, respCache, smartAdmin)
	mux.Handle("/admin/", authMW(adminMux))

	// Dashboard SPA (served on main mux, no auth required for static files)
	if dashDir := os.Getenv("DASHBOARD_DIR"); dashDir != "" {
		serveDashboardSPA(mux, dashDir)
	}

	// Server
	srv := newServer(mux, port)
	serve(srv)
}

// setupDatabase connects to the database and runs migrations.
func setupDatabase() *sql.DB {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return nil
	}

	var err error
	conn, err = db.Connect(dbURL)
	if err != nil {
		log.Printf("WARN: database unavailable: %v", err)
		return nil
	}

	if err := db.RunMigrations(conn, migrationsPath()); err != nil {
		log.Printf("WARN: migrations failed: %v", err)
	}

	return conn
}

// setupBifrost initializes the Bifrost core gateway.
func setupBifrost() *bifrost.Bifrost {
	account := &RouterAccount{}
	gw, err := bifrost.Init(context.Background(), schemas.BifrostConfig{
		Account: account,
	})
	if err != nil {
		log.Fatalf("bifrost init: %v", err)
	}
	return gw
}

// setupStores creates all stores if database is available.
func setupStores(conn *sql.DB) (*store.ClientStore, *store.UsageStore, *store.FallbackAttemptStore, *store.TraceStore) {
	if conn == nil {
		return nil, nil, nil, nil
	}
	return store.NewClientStore(conn), store.NewUsageStore(conn),
		store.NewFallbackAttemptStore(conn), store.NewTraceStore(conn)
}

// seedClients seeds clients from environment variables.
func seedClients(clientStore *store.ClientStore) {
	if clientStore == nil {
		return
	}
	n, err := store.SeedClients(context.Background(), clientStore)
	if err != nil {
		log.Fatalf("client seeding failed: %v", err)
	} else if n > 0 {
		log.Printf("seeded %d client(s) from environment", n)
	}
}

// migrationsPath returns the path to database migrations.
func migrationsPath() string {
	if p := os.Getenv("MIGRATIONS_PATH"); p != "" {
		return p
	}
	return "migrations"
}

// wireLLMHandler creates and configures the LLM handler with all dependencies.
func wireLLMHandler(
	gw *bifrost.Bifrost,
	usageLogger *usage.Logger,
	registry *providers.Registry,
	quotaTracker *routing.QuotaTracker,
	circuitBreaker *routing.CircuitBreaker,
	providerSema *routing.ProviderSemaphore,
	metricsStore *metrics.Store,
	usageStore *store.UsageStore,
	fallbackStore *store.FallbackAttemptStore,
	traceStore *store.TraceStore,
) *handlers.LLMHandler {
	llm := handlers.NewLLMHandler(gw, usageLogger, registry)
	llm.SetQuotaTracker(quotaTracker)
	llm.SetCircuitBreaker(circuitBreaker)
	llm.SetProviderSemaphore(providerSema)
	llm.SetMetrics(metricsStore)
	llm.SetDedupMap(dedup.New())
	llm.SetBudgetChecker(handlers.NewBudgetChecker(usageStore))
	llm.SetLoopDetector(handlers.NewLoopDetector())
	llm.SetRetryDetector(handlers.NewRetryDetector())

	if traceStore != nil {
		llm.SetTraceEmitter(trace.NewEmitter(traceStore))
	}
	if fallbackStore != nil {
		llm.SetFallbackRecorder(fallbackStore)
	}

	return llm
}
