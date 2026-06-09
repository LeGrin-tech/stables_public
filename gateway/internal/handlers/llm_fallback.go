package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/stables-dev/stables/gateway/internal/models"
)

// recordFallbackAttempt persists a failed provider attempt for request forensics (nil-safe).
func (h *LLMHandler) recordFallbackAttempt(rootRequestID, providerName, model string, hopIndex int, start time.Time, chain []string) {
	if h.fallbacks == nil {
		return
	}
	sourceProvider := ""
	if hopIndex > 0 && hopIndex <= len(chain) {
		sourceProvider = chain[hopIndex-1]
	}
	decisionReason := models.DecisionRetryableError
	if isSemanticSubstitutionFallback(providerName, model) {
		decisionReason = models.DecisionSemanticSubstitution
	}
	_ = h.fallbacks.Insert(&models.FallbackAttempt{
		RootRequestID:  rootRequestID,
		RequestID:      rootRequestID,
		HopSeq:         hopIndex + 1,
		SourceProvider: sourceProvider,
		TargetProvider: providerName,
		TargetModel:    model,
		DecisionReason: decisionReason,
		LatencyMs:      int(time.Since(start).Milliseconds()),
		Succeeded:      false,
	})
}

func isSemanticSubstitutionFallback(providerName, model string) bool {
	providerName = strings.TrimPrefix(providerName, "byok-")
	model = strings.ToLower(model)
	return providerName == "minimax" || strings.HasPrefix(model, "minimax/") || strings.HasPrefix(model, "minimax-")
}

func (h *LLMHandler) setFallbackHeaders(w http.ResponseWriter, chain []string) {
	if len(chain) > 1 {
		w.Header().Set("X-Fallback-Chain", strings.Join(chain, ","))
	}
}
