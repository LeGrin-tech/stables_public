package handlers

import (
	bifrost "github.com/maximhq/bifrost/core"
	"github.com/stables-dev/stables/gateway/internal/byok"
	"github.com/stables-dev/stables/gateway/internal/cache"
	"github.com/stables-dev/stables/gateway/internal/dedup"
	"github.com/stables-dev/stables/gateway/internal/metrics"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/trace"
	"github.com/stables-dev/stables/gateway/internal/usage"
)

// SECTION: Context keys

type contextKey string

const requestIDKey contextKey = "request_id"
const usageMetadataKey contextKey = "usage_metadata"
const originalRequestKey contextKey = "original_request"

// SECTION: Usage metadata

type usageMetadata struct {
	RequestedProvider                string
	RoutedProvider                   string
	ModelRouted                      string
	Operation                        string
	Modality                         string
	IntegrationPath                  string
	AuthSource                       string
	UpstreamHost                     string
	RootRequestID                    string
	ChainID                          string
	RouterMode                       string
	SmartStrategy                    string
	HasToolUse                       bool
	ToolCallCount                    int
	ToolChoice                       string
	FallbackChain                    []string
	AttemptSeq                       int
	ProviderObservabilityJSON        string
	AdvisoryComplexity               string
	AdvisoryScore                    float64
	AdvisoryRecommendedProvider      string
	AdvisoryRecommendedModel         string
	AdvisoryIncompatibleSkippedCount int
	CacheReadTokens                  int
	CacheWriteTokens                 int
	CopilotInitiator                 string
	AgentName                        string
	AgentRole                        string
	EVOContext                       string
}

// SECTION: Interfaces

// FallbackRecorder persists fallback attempt records.
type FallbackRecorder interface {
	Insert(a *models.FallbackAttempt) error
}

// SmartConfigProvider provides the current SmartConfig (thread-safe).
type SmartConfigProvider interface {
	GetConfig() models.SmartConfig
}

// SECTION: LLMHandler

// LLMHandler routes LLM requests through Bifrost core or subscription providers.
type LLMHandler struct {
	gateway       *bifrost.Bifrost
	logger        *usage.Logger              // nil-safe: no logging if nil
	registry      *providers.Registry        // nil-safe: no subscription routing if nil
	engine        *routing.Engine            // nil-safe: falls back to prefix-based routing
	quota         *routing.QuotaTracker      // nil-safe: no quota tracking if nil
	metrics       *metrics.Store             // nil-safe: no metrics if nil
	fallbacks     FallbackRecorder           // nil-safe: no fallback recording if nil
	smartConfig   SmartConfigProvider        // nil-safe: defaults apply if nil
	byokResolver  *byok.Resolver             // nil-safe: no BYOK credential resolution if nil
	dedupMap      *dedup.Map                 // nil-safe: no dedup if nil
	responseCache *cache.ResponseCache       // nil-safe: no response caching if nil
	traceEmitter  *trace.Emitter             // nil-safe: no trace events if nil
	budget        *BudgetChecker             // nil-safe: no budget enforcement if nil
	loopDetector  *LoopDetector              // nil-safe: no loop detection if nil
	retryDetector *RetryDetector             // nil-safe: no retry detection if nil
	breaker       *routing.CircuitBreaker    // nil-safe: no circuit breaker if nil
	sema          *routing.ProviderSemaphore // nil-safe: no concurrency cap if nil
}

// NewLLMHandler creates a handler that delegates to the Bifrost gateway instance.
// registry is optional — if provided, X-Preferred-Provider routing is enabled.
func NewLLMHandler(gw *bifrost.Bifrost, logger *usage.Logger, registry ...*providers.Registry) *LLMHandler {
	h := &LLMHandler{gateway: gw, logger: logger}
	if len(registry) > 0 {
		h.registry = registry[0]
	}
	return h
}

// SetEngine attaches a routing engine for multi-provider selection.
func (h *LLMHandler) SetEngine(e *routing.Engine) {
	h.engine = e
}

// SetQuotaTracker attaches a quota tracker for recording request outcomes.
func (h *LLMHandler) SetQuotaTracker(q *routing.QuotaTracker) {
	h.quota = q
}

// SetMetrics attaches a metrics store for Prometheus-compatible request tracking.
func (h *LLMHandler) SetMetrics(m *metrics.Store) {
	h.metrics = m
}

// SetFallbackRecorder attaches a store for recording fallback attempts.
func (h *LLMHandler) SetFallbackRecorder(f FallbackRecorder) {
	h.fallbacks = f
}

// SetSmartConfig attaches a smart config provider for strategy-level decisions.
func (h *LLMHandler) SetSmartConfig(sc SmartConfigProvider) {
	h.smartConfig = sc
}

// SetBYOKResolver attaches a BYOK credential resolver for per-client API key override.
func (h *LLMHandler) SetBYOKResolver(r *byok.Resolver) {
	h.byokResolver = r
}

// SetDedupMap attaches a dedup map for in-flight request deduplication.
func (h *LLMHandler) SetDedupMap(d *dedup.Map) {
	h.dedupMap = d
}

// SetResponseCache attaches a Redis response cache for temp=0 non-streaming requests.
func (h *LLMHandler) SetResponseCache(c *cache.ResponseCache) {
	h.responseCache = c
}

// SetTraceEmitter attaches an optional semantic trace emitter.
func (h *LLMHandler) SetTraceEmitter(e *trace.Emitter) {
	h.traceEmitter = e
}

// SetBudgetChecker attaches an optional budget enforcement checker.
func (h *LLMHandler) SetBudgetChecker(b *BudgetChecker) {
	h.budget = b
}

// SetLoopDetector attaches an optional request-path loop detector.
func (h *LLMHandler) SetLoopDetector(d *LoopDetector) {
	h.loopDetector = d
}

// SetRetryDetector attaches an optional prompt retry detector.
func (h *LLMHandler) SetRetryDetector(d *RetryDetector) {
	h.retryDetector = d
}

// SetCircuitBreaker attaches a circuit breaker for failure-based provider availability.
func (h *LLMHandler) SetCircuitBreaker(cb *routing.CircuitBreaker) {
	h.breaker = cb
}

// SetProviderSemaphore attaches a per-provider concurrency limiter.
// When a provider is at its in-flight limit, TryAcquire returns false and the
// request skips that provider (fast fallback, no queuing).
func (h *LLMHandler) SetProviderSemaphore(s *routing.ProviderSemaphore) {
	h.sema = s
}

// Registry returns the provider registry.
func (h *LLMHandler) Registry() *providers.Registry {
	return h.registry
}

// SECTION: Request metadata

// chatCompletionMeta extracts just enough from the request to route it.
type chatCompletionMeta struct {
	Model  string `json:"model"`
	Stream bool   `json:"stream"`
}
