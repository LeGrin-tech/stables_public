package routing

import (
	"encoding/json"
	"math"
	"regexp"
	"strings"
)

// SECTION: Types and Constants

// Complexity represents the heuristic complexity classification of a request.
type Complexity string

const (
	ComplexitySimple    Complexity = "simple"
	ComplexityMedium    Complexity = "medium"
	ComplexityComplex   Complexity = "complex"
	ComplexityReasoning Complexity = "reasoning"
)

// Tier thresholds (v1 parity: config/cml.js TIER_THRESHOLDS)
const (
	thresholdSimple  = 0.15
	thresholdMedium  = 0.35
	thresholdComplex = 0.60
	boundaryBias     = 0.05
)

// Scoring divisors for 7-dimension normalization
const (
	tokenHintDivisor          = 500
	codePresenceDivisor       = 3
	reasoningMarkersDivisor   = 3
	technicalTermsDivisor     = 3
	simpleIndicatorsDivisor   = 2
	multiStepDivisor          = 3
	questionComplexityDivisor = 3
)

// reasoningMinMarkers is the threshold for forced REASONING classification.
const reasoningMinMarkers = 2

// SECTION: Package-level state

// 7-dimension scoring weights (v1 parity: config/cml.js DIMENSION_WEIGHTS)
var dimensionWeights = struct {
	tokenCount, codePresence, reasoningMarkers, technicalTerms float64
	simpleIndicators, multiStepPatterns, questionComplexity    float64
}{
	tokenCount:         0.10,
	codePresence:       0.30,
	reasoningMarkers:   0.25,
	technicalTerms:     0.25,
	simpleIndicators:   -0.05,
	multiStepPatterns:  0.03,
	questionComplexity: 0.02,
}

// Compiled regex patterns for dimension signals
var (
	codePatterns      = regexp.MustCompile(`(?i)\b(def|class|async|function|algorithm|implement|refactor|debug|optimize)\b`)
	reasoningPatterns = regexp.MustCompile(`(?i)\b(step by step|think through|analyze|evaluate)\b`)
	technicalPatterns = regexp.MustCompile(`(?i)\b(architecture|distributed|encryption|microservice|api|rest|graphql|protocol|caching|database|consistency|tradeoff|scalab\w*|deploy\w*|container|docker|kubernetes|oauth|jwt|token|latency|throughput|concurren\w*|race condition|deadlock)\b`)
	simplePatterns    = regexp.MustCompile(`(?i)\b(what is|define|hello|list|hi|hey|thanks|thank you|help me)\b`)
	multistepPatterns = regexp.MustCompile(`(?i)(\b(first|then|finally)\b|\d+\.\s)`)
)

// SECTION: Types

// AdvisoryClassification holds the advisory strategy's analysis of a request.
type AdvisoryClassification struct {
	Complexity   Complexity `json:"complexity"`
	Score        float64    `json:"score"`
	HasTools     bool       `json:"has_tools"`
	MessageCount int        `json:"message_count"`
	TokenHint    int        `json:"token_hint"`
	Reason       string     `json:"reason"`
}

// AdvisoryRecommendation is the recommendation-only output for smart/advisory.
type AdvisoryRecommendation struct {
	Classification           AdvisoryClassification `json:"classification"`
	RecommendedProvider      string                 `json:"recommended_provider"`
	RecommendedModel         string                 `json:"recommended_model"`
	CandidateCount           int                    `json:"candidate_count"`
	IncompatibleSkippedCount int                    `json:"incompatible_skipped_count"`
	IncompatibleSkipped      []string               `json:"incompatible_skipped,omitempty"`
}

// scoringDimensions holds the 7 dimension scores.
type scoringDimensions struct {
	tokenCount, codePresence, reasoningMarkers, technicalTerms float64
	simpleIndicators, multiStepPatterns, questionComplexity    float64
}

// SECTION: Helpers

func countMatches(re *regexp.Regexp, text string) int {
	return len(re.FindAllString(text, -1))
}

func clamp01(v float64) float64 {
	return math.Max(0, math.Min(1, v))
}

// calcDimensions computes all 7 dimension scores from input text.
func calcDimensions(text string) scoringDimensions {
	return scoringDimensions{
		tokenCount:         clamp01(float64(len(text)/4) / tokenHintDivisor),
		codePresence:       clamp01(float64(countMatches(codePatterns, text)) / codePresenceDivisor),
		reasoningMarkers:   clamp01(float64(countMatches(reasoningPatterns, text)) / reasoningMarkersDivisor),
		technicalTerms:     clamp01(float64(countMatches(technicalPatterns, text)) / technicalTermsDivisor),
		simpleIndicators:   clamp01(float64(countMatches(simplePatterns, text)) / simpleIndicatorsDivisor),
		multiStepPatterns:  clamp01(float64(countMatches(multistepPatterns, text)) / multiStepDivisor),
		questionComplexity: clamp01(float64(strings.Count(text, "?")) / questionComplexityDivisor),
	}
}

// weightedScore applies dimension weights to produce a raw score.
func weightedScore(d scoringDimensions) float64 {
	return d.tokenCount*dimensionWeights.tokenCount +
		d.codePresence*dimensionWeights.codePresence +
		d.reasoningMarkers*dimensionWeights.reasoningMarkers +
		d.technicalTerms*dimensionWeights.technicalTerms +
		d.simpleIndicators*dimensionWeights.simpleIndicators +
		d.multiStepPatterns*dimensionWeights.multiStepPatterns +
		d.questionComplexity*dimensionWeights.questionComplexity
}

// reasonFromScore determines complexity tier and reason from raw score.
func reasonFromScore(score float64, hasTools bool) (Complexity, string) {
	switch {
	case score >= thresholdComplex-boundaryBias:
		return ComplexityReasoning, "high complexity score"
	case score >= thresholdMedium-boundaryBias:
		return ComplexityComplex, "medium-high complexity"
	case score >= thresholdSimple-boundaryBias:
		return ComplexityMedium, "moderate complexity"
	default:
		if hasTools {
			return ComplexityMedium, "tool use"
		}
		return ComplexitySimple, "low complexity"
	}
}

// SECTION: Message extraction

type advisoryMsg struct {
	Content json.RawMessage `json:"content"`
}

func extractMessagesText(body []byte) string {
	var req struct {
		Messages []advisoryMsg `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return string(body)
	}
	var parts []string
	for _, m := range req.Messages {
		var s string
		if json.Unmarshal(m.Content, &s) == nil {
			parts = append(parts, s)
		} else {
			parts = append(parts, string(m.Content))
		}
	}
	return strings.Join(parts, "\n")
}

// SECTION: Public API

// ClassifyRequest uses a 7-dimension heuristic scorer to estimate request complexity.
// Ported from v1's tier0.js assessor (LiteLLM complexity_based_routing, Apache 2.0).
func ClassifyRequest(body []byte, hasTools bool) AdvisoryClassification {
	c := AdvisoryClassification{HasTools: hasTools}

	var req struct {
		Messages []struct {
			Content interface{} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err == nil {
		c.MessageCount = len(req.Messages)
	}

	text := extractMessagesText(body)
	c.TokenHint = len(text) / 4

	dims := calcDimensions(text)
	c.Score = clamp01(weightedScore(dims))

	// Special rule: 2+ reasoning markers → forced REASONING
	if countMatches(reasoningPatterns, text) >= reasoningMinMarkers {
		c.Complexity = ComplexityReasoning
		c.Reason = "reasoning markers detected"
		return c
	}

	c.Complexity, c.Reason = reasonFromScore(c.Score, hasTools)
	return c
}

// AdvisorySelectAll reorders providers based on complexity classification.
// Reasoning/Complex → prefer highest-capability providers (those with thinking/vision).
// Simple → same as cheap-first (cheapest subscription first).
// Medium → standard priority chain order.
func AdvisorySelectAll(candidates []ProviderEntry, classification AdvisoryClassification) []ProviderEntry {
	if len(candidates) <= 1 || classification.Complexity == ComplexitySimple {
		return candidates
	}

	if classification.Complexity == ComplexityComplex || classification.Complexity == ComplexityReasoning {
		return preferCapable(candidates)
	}

	return candidates
}

// RecommendFromChain ranks compatible baseline chain steps without changing execution order.
func RecommendFromChain(chain []ChainStep, classification AdvisoryClassification) AdvisoryRecommendation {
	rec := AdvisoryRecommendation{Classification: classification}
	var candidates []ProviderEntry
	modelByProvider := make(map[string]string)
	for _, step := range chain {
		if len(step.Models) == 0 {
			continue
		}
		model := step.Models[0]
		if !IsProviderModelCompatible(step.Provider, model) {
			rec.IncompatibleSkippedCount++
			rec.IncompatibleSkipped = append(rec.IncompatibleSkipped, step.Provider)
			continue
		}
		if classification.HasTools && !SupportsToolCallsForModel(step.Provider, model) {
			rec.IncompatibleSkippedCount++
			rec.IncompatibleSkipped = append(rec.IncompatibleSkipped, step.Provider)
			continue
		}
		candidates = append(candidates, ProviderEntry{Name: step.Provider})
		modelByProvider[step.Provider] = model
	}
	rec.CandidateCount = len(candidates)
	ranked := AdvisorySelectAll(candidates, classification)
	if len(ranked) > 0 {
		rec.RecommendedProvider = ranked[0].Name
		rec.RecommendedModel = modelByProvider[ranked[0].Name]
	}
	return rec
}

// preferCapable moves high-capability providers (those known to support thinking)
// to the front of the candidate list.
func preferCapable(candidates []ProviderEntry) []ProviderEntry {
	var thinking, vision, other []ProviderEntry
	for _, c := range candidates {
		cap := ProviderCapabilities[c.Name]
		if cap.Thinking {
			thinking = append(thinking, c)
		} else if cap.Vision {
			vision = append(vision, c)
		} else {
			other = append(other, c)
		}
	}
	return append(append(thinking, vision...), other...)
}
