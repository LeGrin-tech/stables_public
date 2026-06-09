package handlers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/usage"
)

// recordAllMetrics updates quota, breaker, and metrics based on request outcome.
func (h *LLMHandler) recordAllMetrics(provider, modelRequested string, statusCode, tokensIn, tokensOut int, isError bool, errMsg string) {
	// Quota
	if h.quota != nil && provider != "" {
		h.quota.RecordRequest(provider, isError)
		if isError {
			ec := providers.ClassifyError(fmt.Errorf("%s", errMsg))
			if ec.Class == providers.ErrQuotaExhausted || ec.Class == providers.ErrRateLimited {
				h.quota.MarkExhausted(provider, errMsg)
			}
		}
	}
	// Circuit breaker
	if h.breaker != nil && provider != "" {
		if isError {
			h.breaker.RecordFailure(provider)
		} else {
			h.breaker.RecordSuccess(provider)
		}
	}
	// Metrics
	if h.metrics != nil && provider != "" {
		h.metrics.RecordRequest(provider, modelRequested, statusCode, usage.IsPaidProvider(provider))
		if tokensIn > 0 || tokensOut > 0 {
			h.metrics.RecordTokens(provider, tokensIn, tokensOut)
		}
	}
}

func (h *LLMHandler) logUsage(ctx context.Context, clientID, modelRequested, modelActual, provider string, latencyMs, tokensIn, tokensOut int, errMsg string, hadThinking bool) {
	requestID := requestIDFromContext(ctx)
	meta := usageMetadataFromContext(ctx, provider)
	statusCode := 200
	if errMsg != "" {
		statusCode = 502
	}
	h.recordAllMetrics(provider, modelRequested, statusCode, tokensIn, tokensOut, errMsg != "", errMsg)

	if origReq, ok := ctx.Value(originalRequestKey).(*http.Request); ok {
		usedFallback := meta.AttemptSeq > 1
		h.traceEmitter.EmitEgress(origReq, requestID, provider, modelActual, statusCode, latencyMs, usedFallback)
	}
	if h.logger == nil {
		return
	}

	savings := models.EstimateSavings(provider, modelRequested, tokensIn, tokensOut, meta.RouterMode, meta.SmartStrategy)

	copilotInit := ""
	if provider == providerCopilot {
		copilotInit = meta.CopilotInitiator
	}
	modelRouted := meta.ModelRouted
	if modelRouted == "" {
		modelRouted = modelRequested
	}

	h.logger.Log(&models.UsageLog{
		RequestID:                        requestID,
		RootRequestID:                    meta.RootRequestID,
		ChainID:                          meta.ChainID,
		ClientID:                         clientID,
		RequestedProvider:                meta.RequestedProvider,
		RoutedProvider:                   meta.RoutedProvider,
		ProviderUsed:                     provider,
		ModelRequested:                   modelRequested,
		ModelRouted:                      modelRouted,
		ModelActual:                      modelActual,
		Operation:                        meta.Operation,
		Modality:                         meta.Modality,
		IntegrationPath:                  meta.IntegrationPath,
		AuthSource:                       models.DeriveAuthSource(provider),
		UpstreamHost:                     models.DeriveUpstreamHost(provider),
		IsPaid:                           usage.IsPaidProvider(provider),
		TokensInput:                      tokensIn,
		TokensOutput:                     tokensOut,
		CostUSD:                          models.EstimateCostUSD(provider, modelRequested, tokensIn, tokensOut),
		LatencyMs:                        latencyMs,
		StatusCode:                       statusCode,
		ErrorMessage:                     errMsg,
		HadThinking:                      hadThinking,
		BillingMode:                      models.DeriveBillingMode(provider),
		CostTruthSource:                  models.DeriveCostTruthSource(provider),
		ObservabilityConfidence:          models.DeriveObservabilityConfidence(provider),
		ProjectedSavingsUSD:              savings.ProjectedSavingsUSD,
		StrategyConfidence:               savings.StrategyConfidence,
		RouterMode:                       meta.RouterMode,
		SmartStrategy:                    meta.SmartStrategy,
		HasToolUse:                       meta.HasToolUse,
		ToolCallCount:                    meta.ToolCallCount,
		ToolChoice:                       meta.ToolChoice,
		FallbackChain:                    meta.FallbackChain,
		AttemptSeq:                       meta.AttemptSeq,
		ProviderObservabilityJSON:        meta.ProviderObservabilityJSON,
		AdvisoryComplexity:               meta.AdvisoryComplexity,
		AdvisoryScore:                    meta.AdvisoryScore,
		AdvisoryRecommendedProvider:      meta.AdvisoryRecommendedProvider,
		AdvisoryRecommendedModel:         meta.AdvisoryRecommendedModel,
		AdvisoryIncompatibleSkippedCount: meta.AdvisoryIncompatibleSkippedCount,
		CacheReadTokens:                  meta.CacheReadTokens,
		CacheWriteTokens:                 meta.CacheWriteTokens,
		CopilotInitiator:                 copilotInit,
		AgentName:                        meta.AgentName,
		AgentRole:                        meta.AgentRole,
		EVOContext:                       meta.EVOContext,
	})
}
