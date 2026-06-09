package routing

import (
	"errors"
	"strings"
)

// ErrNoProviders is returned when no provider is available for a request.
var ErrNoProviders = errors.New("no available providers for this request")

// MaxRetryAttempts is the maximum number of providers to try (1 primary + 2 fallbacks).
const MaxRetryAttempts = 3

// minimaxTokenLimit is the maximum estimated token count before minimax is demoted.
// Estimated tokens = bodySize / 4 (crude heuristic; ~4 chars per token).
// Modern Minimax models (M2.5/M2.7) support 250k+ context; demotion limit is
// increased to 240k (~1MB body) to avoid unnecessary demotion while still
// protecting against extreme latency on very large prompts.
const minimaxTokenLimit = 240000

// ProviderType distinguishes subscription proxies from direct API providers.
type ProviderType string

const (
	TypeSubscription ProviderType = "subscription"
	TypeAPI          ProviderType = "api"
)

// ProviderEntry defines a provider in the priority chain.
type ProviderEntry struct {
	Name        string
	Type        ProviderType
	ModelFamily string // "claude", "openai", or "" for any
}

// Config configures the routing engine.
type Config struct {
	PriorityChain []ProviderEntry
}

// StatusChecker provides the current status of a provider.
type StatusChecker interface {
	ProviderStatus(name string) string
}

// RoutingRequest contains the info needed to select a provider.
type RoutingRequest struct {
	Model             string
	PreferredProvider string        // X-Preferred-Provider header
	AllowedProviders  []string      // client policy; empty = all allowed
	PaidFallback      bool          // explicit opt-in to paid API fallback; default false = subscription-only
	Mode              RouterMode    // resolved router mode (direct/auto/mini/free/smart)
	Strategy          SmartStrategy // smart strategy if Mode==ModeSmart
	BodySize          int           // request body size in bytes; used for token estimation
	HasTools          bool          // true if request contains tool/function definitions; tools add token overhead
}

// RoutingResult contains the selected provider and metadata.
type RoutingResult struct {
	Provider ProviderEntry
	Mode     RouterMode    // which mode was used
	Strategy SmartStrategy // which strategy if smart
	Skipped  []string      // providers skipped (unhealthy/exhausted)
}

// Engine selects providers based on priority, health, model family, and client policy.
type Engine struct {
	cfg    Config
	status StatusChecker
}

// NewEngine creates a routing engine with the given config and status checker.
func NewEngine(cfg Config, status StatusChecker) *Engine {
	return &Engine{cfg: cfg, status: status}
}

// Select picks the best available provider for the request.
func (e *Engine) Select(req RoutingRequest) (RoutingResult, error) {
	family := modelFamily(req.Model)
	allowed := toSet(req.AllowedProviders)

	// If preferred provider is specified and available, use it
	if req.PreferredProvider != "" {
		for _, p := range e.cfg.PriorityChain {
			if p.Name == req.PreferredProvider && e.isAvailable(p.Name) && isAllowed(p.Name, allowed) && IsProviderModelCompatible(p.Name, req.Model) {
				return RoutingResult{Provider: p}, nil
			}
		}
		// Preferred not available — fall through to normal chain
	}

	var result RoutingResult
	result.Mode = req.Mode
	result.Strategy = req.Strategy

	// First pass: family-matched providers
	if family != "" {
		for _, p := range e.cfg.PriorityChain {
			if !isAllowed(p.Name, allowed) {
				continue
			}
			if !req.PaidFallback && p.Type == TypeAPI {
				continue // skip paid providers unless explicitly allowed
			}
			if p.ModelFamily != family {
				continue
			}
			if !IsProviderModelCompatible(p.Name, req.Model) {
				continue
			}
			if !e.isAvailable(p.Name) {
				result.Skipped = append(result.Skipped, p.Name)
				continue
			}
			result.Provider = p
			return result, nil
		}
	}

	// Second pass: any compatible provider (for "auto" or when family-matched exhausted)
	for _, p := range e.cfg.PriorityChain {
		if !isAllowed(p.Name, allowed) {
			continue
		}
		if !req.PaidFallback && p.Type == TypeAPI {
			continue // skip paid providers unless explicitly allowed
		}
		if !IsProviderModelCompatible(p.Name, req.Model) {
			continue
		}
		if !e.isAvailable(p.Name) {
			if !sliceContains(result.Skipped, p.Name) {
				result.Skipped = append(result.Skipped, p.Name)
			}
			continue
		}
		result.Provider = p
		return result, nil
	}

	return RoutingResult{}, ErrNoProviders
}

// SelectAll returns up to MaxRetryAttempts available providers in priority order.
// Used by the retry/fallback logic to get a list of candidates to try sequentially.
func (e *Engine) SelectAll(req RoutingRequest) []ProviderEntry {
	family := modelFamily(req.Model)
	allowed := toSet(req.AllowedProviders)
	seen := make(map[string]bool)
	var candidates []ProviderEntry

	// If preferred and available, it goes first
	if req.PreferredProvider != "" {
		for _, p := range e.cfg.PriorityChain {
			if p.Name == req.PreferredProvider && e.isAvailable(p.Name) && isAllowed(p.Name, allowed) && IsProviderModelCompatible(p.Name, req.Model) {
				if !req.PaidFallback && p.Type == TypeAPI {
					break
				}
				candidates = append(candidates, p)
				seen[p.Name] = true
				break
			}
		}
	}

	// Family-matched providers
	if family != "" {
		for _, p := range e.cfg.PriorityChain {
			if len(candidates) >= MaxRetryAttempts {
				break
			}
			if seen[p.Name] || !isAllowed(p.Name, allowed) {
				continue
			}
			if !req.PaidFallback && p.Type == TypeAPI {
				continue
			}
			if p.ModelFamily != family {
				continue
			}
			if !IsProviderModelCompatible(p.Name, req.Model) {
				continue
			}
			if !e.isAvailable(p.Name) {
				continue
			}
			candidates = append(candidates, p)
			seen[p.Name] = true
		}
	}

	// Any remaining compatible providers
	for _, p := range e.cfg.PriorityChain {
		if len(candidates) >= MaxRetryAttempts {
			break
		}
		if seen[p.Name] || !isAllowed(p.Name, allowed) {
			continue
		}
		if !req.PaidFallback && p.Type == TypeAPI {
			continue
		}
		if !IsProviderModelCompatible(p.Name, req.Model) {
			continue
		}
		if !e.isAvailable(p.Name) {
			continue
		}
		candidates = append(candidates, p)
		seen[p.Name] = true
	}

	// Demote minimax if estimated tokens exceed limit.
	// cheapTokenEstimate = bodySize / 4 (crude heuristic; ~4 chars per token).
	// When estimated tokens > minimaxTokenLimit and minimax appears in the chain,
	// move it to the last position if other options exist, or skip it.
	e.demoteMinimaxForLargeBody(&candidates, req.BodySize, req.HasTools)

	return candidates
}

// unavailableStatuses are provider statuses that should be skipped during routing.
var unavailableStatuses = map[string]bool{
	"error":           true,
	"quota_exhausted": true,
	"auth_expired":    true,
	"disabled":        true,
	"unconfigured":    true,
	"circuit_open":    true,
}

func (e *Engine) isAvailable(name string) bool {
	status := e.status.ProviderStatus(name)
	return !unavailableStatuses[status]
}

// demoteMinimaxForLargeBody moves minimax to the last position in candidates
// when the estimated token count exceeds minimaxTokenLimit.
// This prevents minimax from handling requests that may exceed its context limits.
//
// When hasTools is true, a more conservative estimate is used because tool payloads
// have higher token density (JSON overhead, repeated schemas) than plain text.
// Threshold: bodySize > 640KB triggers demotion for tool-heavy requests.
func (e *Engine) demoteMinimaxForLargeBody(candidates *[]ProviderEntry, bodySize int, hasTools bool) {
	if bodySize <= 0 {
		return
	}

	// Determine if body size exceeds threshold for demotion.
	// Without tools: bodySize/4 gives ~4 chars/token heuristic.
	// With tools: use more conservative threshold (640KB) because tool JSON
	// has higher token density due to schema repetition and structural overhead.
	var threshold int
	if hasTools {
		threshold = 640 * 1024 // 640KB - tool-heavy requests
	} else {
		threshold = minimaxTokenLimit * 4 // ~940KB - standard heuristic
	}

	if bodySize <= threshold {
		return
	}

	cands := *candidates
	minimaxIdx := -1
	for i, p := range cands {
		if p.Name == "minimax" {
			minimaxIdx = i
			break
		}
	}

	// If minimax not in list, or it's the only option, nothing to demote.
	if minimaxIdx == -1 || len(cands) <= 1 {
		return
	}

	// Move minimax to the end.
	minimax := cands[minimaxIdx]
	*candidates = append(cands[:minimaxIdx], cands[minimaxIdx+1:]...)
	*candidates = append(*candidates, minimax)
}

// modelFamily extracts the provider family from a model name.
func modelFamily(model string) string {
	mode, _ := ResolveRouterMode(model)
	if mode != ModeDirect {
		return "" // router modes are not family-scoped
	}
	if strings.HasPrefix(model, "claude-") {
		return "claude"
	}
	if strings.HasPrefix(model, "gpt-") || strings.HasPrefix(model, "o1") || strings.HasPrefix(model, "o3") || strings.HasPrefix(model, "o4") {
		return "openai"
	}
	if strings.HasPrefix(model, "gemini-") {
		return "gemini"
	}
	if strings.HasPrefix(model, "opencode/") {
		return "opencode"
	}
	// Minimax direct naming (e.g., minimax-m2.5, minimax-m2.5-free)
	if strings.HasPrefix(model, "minimax-") {
		return "minimax"
	}
	// Minimax provider/model format (e.g., minimax/minimax-m2.5:free, minimax/M2.5, minimax/MiniMax-M2.5)
	if strings.Contains(model, "/") {
		segments := strings.SplitN(model, "/", 2)
		if len(segments) == 2 {
			provider := strings.ToLower(segments[0])
			modelPart := segments[1]
			lowerModel := strings.ToLower(modelPart)
			if strings.HasPrefix(lowerModel, "claude-") {
				return "claude"
			}
			// Recognized provider prefixes map to their canonical families
			if provider == "anthropic" {
				return "claude"
			}
			if provider == "openai" {
				return "openai"
			}
			// Check various Minimax model naming patterns (case-insensitive)
			if strings.HasPrefix(lowerModel, "minimax-") ||
				strings.HasPrefix(lowerModel, "m2") {
				return "minimax"
			}
		}
		return "openrouter"
	}
	return ""
}

func toSet(items []string) map[string]bool {
	if len(items) == 0 {
		return nil
	}
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func isAllowed(name string, allowed map[string]bool) bool {
	if allowed == nil {
		return true
	}
	return allowed[name]
}

func IsProviderModelCompatible(provider, model string) bool {
	family := modelFamily(model)
	if strings.EqualFold(provider, "copilot") && hasMismatchedProviderPrefix(provider, model) {
		return false
	}
	if strings.EqualFold(provider, "codex") && family == "claude" {
		return false
	}
	if canonicalModel(model) != "gpt-5.5" {
		return true
	}
	switch strings.ToLower(provider) {
	case "codex", "openai", "openai-api", "copilot":
		return true
	default:
		return false
	}
}

func hasMismatchedProviderPrefix(provider, model string) bool {
	if mode, _ := ResolveRouterMode(model); mode != ModeDirect {
		return false
	}
	parts := strings.SplitN(strings.ToLower(model), "/", 2)
	return len(parts) == 2 && isProviderPrefix(parts[0]) && parts[0] != strings.ToLower(provider)
}

func isProviderPrefix(prefix string) bool {
	switch prefix {
	case "anthropic", "copilot", "codex", "openai", "openai-api":
		return true
	default:
		return false
	}
}

func canonicalModel(model string) string {
	lower := strings.ToLower(model)
	if parts := strings.SplitN(lower, "/", 2); len(parts) == 2 {
		return parts[1]
	}
	return lower
}

func sliceContains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}
