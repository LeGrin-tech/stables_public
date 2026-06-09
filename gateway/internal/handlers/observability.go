package handlers

import (
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/store"
)

// ObservabilityHandler provides observability and provider analytics endpoints.
type ObservabilityHandler struct {
	usage *store.UsageStore
}

// NewObservabilityHandler creates an observability handler.
func NewObservabilityHandler(u *store.UsageStore) *ObservabilityHandler {
	return &ObservabilityHandler{usage: u}
}

// providerMeta holds static metadata about a provider's observability properties.
type providerMeta struct {
	Name                    string `json:"name"`
	Transport               string `json:"transport"`
	BillingMode             string `json:"billing_mode"`
	CostTruthSource         string `json:"cost_truth_source"`
	ObservabilityConfidence string `json:"observability_confidence"`
	ToolCalls               bool   `json:"tool_calls"`
	Streaming               bool   `json:"streaming"`
	Vision                  bool   `json:"vision"`
	Thinking                bool   `json:"thinking"`
	// ModelCapabilities is populated only for providers with per-model capability variance
	// (currently Bedrock). It exposes truthful per-model capability data so operators
	// are not misled by the conservative provider-level default.
	ModelCapabilities map[string]bedrockModelCapEntry `json:"model_capabilities,omitempty"`
}

// bedrockModelCapEntry is the per-model capability row in the Bedrock breakdown.
// Exported in JSON so admin clients can surface truthful per-model routing constraints.
type bedrockModelCapEntry struct {
	ToolCalls bool `json:"tool_calls"`
	Streaming bool `json:"streaming"`
	Vision    bool `json:"vision"`
	Thinking  bool `json:"thinking"`
}

// bedrockModelDetail is one row in the /admin/observability/providers/bedrock/models response.
type bedrockModelDetail struct {
	Alias     string `json:"alias"`
	ToolCalls bool   `json:"tool_calls"`
	Streaming bool   `json:"streaming"`
	Vision    bool   `json:"vision"`
	Thinking  bool   `json:"thinking"`
}

// providerTransport maps provider names to their transport layer.
// This makes the Meridian sidecar dependency explicit and the replacement seam visible.
var providerTransport = map[string]string{
	"claude-max": "meridian-sidecar",
	"meridian":   "meridian-sidecar",
	"anthropic":  "bifrost-api",
	"codex":      "codex-sidecar",
	"copilot":    "copilot-sidecar",
	"opencode":   "opencode-sidecar",
	"openai":     "bifrost-api",
	"gemini":     "bifrost-api",
	"openrouter": "bifrost-api",
	"bedrock":    "aws-bedrock",
}

var knownProviders = []string{
	"anthropic", "meridian", "claude-max",
	"codex", "copilot", "opencode",
	"openai", "gemini", "openrouter", "bedrock",
}

// ProviderMatrix handles GET /admin/observability/providers — static capability matrix.
func (h *ObservabilityHandler) ProviderMatrix(w http.ResponseWriter, r *http.Request) {
	var matrix []providerMeta
	for _, name := range knownProviders {
		cap := routing.ProviderCapabilities[name]
		entry := providerMeta{
			Name:                    name,
			Transport:               providerTransport[name],
			BillingMode:             models.DeriveBillingMode(name),
			CostTruthSource:         models.DeriveCostTruthSource(name),
			ObservabilityConfidence: models.DeriveObservabilityConfidence(name),
			ToolCalls:               cap.ToolCalls,
			Streaming:               cap.Streaming,
			Vision:                  cap.Vision,
			Thinking:                cap.Thinking,
		}
		// Bedrock has per-model capability variance: expose truthful per-model breakdown
		// so operators are not misled by the conservative provider-level default.
		if name == "bedrock" {
			entry.ModelCapabilities = buildBedrockModelCapabilities()
		}
		matrix = append(matrix, entry)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"providers": matrix,
	})
}

// Summary handles GET /admin/observability/summary — aggregated observability overview.
func (h *ObservabilityHandler) Summary(w http.ResponseWriter, r *http.Request) {
	f := parseTimeRange(r)
	stats, err := h.usage.QueryByProvider(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query provider stats"})
		return
	}
	if stats == nil {
		stats = []store.ProviderUsageStats{}
	}

	summary, err := h.usage.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query summary"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"overall":   summary,
		"providers": stats,
	})
}

// ProviderUsage handles GET /admin/providers/{id}/usage — per-provider usage stats.
func (h *ObservabilityHandler) ProviderUsage(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("id")
	if provider == "" {
		writeJSON(w, http.StatusBadRequest, errorBody{"provider id required"})
		return
	}

	f := parseTimeRange(r)
	f.Provider = provider
	f.Limit = 500

	summary, err := h.usage.QuerySummary(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query usage"})
		return
	}

	// Recent requests for this provider
	f.Limit = 10
	recent, err := h.usage.QueryFiltered(f)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorBody{"failed to query recent"})
		return
	}
	if recent == nil {
		recent = []models.UsageLog{}
	}

	cap := routing.ProviderCapabilities[provider]

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"provider":                 provider,
		"transport":                providerTransport[provider],
		"billing_mode":             models.DeriveBillingMode(provider),
		"cost_truth_source":        models.DeriveCostTruthSource(provider),
		"observability_confidence": models.DeriveObservabilityConfidence(provider),
		"capabilities": map[string]bool{
			"tool_calls": cap.ToolCalls,
			"streaming":  cap.Streaming,
			"vision":     cap.Vision,
			"thinking":   cap.Thinking,
		},
		"usage":           summary,
		"recent_requests": recent,
	})
}

// SECTION: Bedrock per-model observability

// BedrockModels handles GET /admin/observability/providers/bedrock/models.
// Returns truthful per-model capability breakdown for all known Bedrock models.
// This endpoint exists because the provider-level Bedrock entry uses a conservative
// default (ToolCalls=false) that is misleading for Claude models on Bedrock.
func (h *ObservabilityHandler) BedrockModels(w http.ResponseWriter, r *http.Request) {
	aliases := routing.BedrockModelAliases()
	rows := make([]bedrockModelDetail, 0, len(aliases))
	for _, alias := range aliases {
		cap := routing.BedrockModelCapabilities(alias)
		rows = append(rows, bedrockModelDetail{
			Alias:     alias,
			ToolCalls: cap.ToolCalls,
			Streaming: cap.Streaming,
			Vision:    cap.Vision,
			Thinking:  cap.Thinking,
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"provider": "bedrock",
		"models":   rows,
	})
}

// buildBedrockModelCapabilities returns the per-model capability map for Bedrock,
// keyed by model alias. Used to enrich the provider matrix with truthful data.
func buildBedrockModelCapabilities() map[string]bedrockModelCapEntry {
	aliases := routing.BedrockModelAliases()
	result := make(map[string]bedrockModelCapEntry, len(aliases))
	for _, alias := range aliases {
		cap := routing.BedrockModelCapabilities(alias)
		result[alias] = bedrockModelCapEntry{
			ToolCalls: cap.ToolCalls,
			Streaming: cap.Streaming,
			Vision:    cap.Vision,
			Thinking:  cap.Thinking,
		}
	}
	return result
}
