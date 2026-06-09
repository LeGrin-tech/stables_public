package models

import "strings"

// ModelCost holds per-token pricing for a model.
// Prices are in USD per token (not per 1K or 1M tokens).
type ModelCost struct {
	InputPerToken  float64
	OutputPerToken float64
}

// modelCosts is the canonical pricing table for API providers.
// Subscription providers (copilot, codex, claude-max, opencode) are free — no entry needed.
// Prices sourced from provider pricing pages as of 2025-04.
// Updated periodically; local estimates only (not upstream truth).
var modelCosts = map[string]ModelCost{
	// OpenAI
	"gpt-5.5":         {InputPerToken: 5e-6, OutputPerToken: 30e-6},
	"gpt-4o":          {InputPerToken: 2.5e-6, OutputPerToken: 10e-6},
	"gpt-4o-mini":     {InputPerToken: 0.15e-6, OutputPerToken: 0.6e-6},
	"gpt-4-turbo":     {InputPerToken: 10e-6, OutputPerToken: 30e-6},
	"gpt-4":           {InputPerToken: 30e-6, OutputPerToken: 60e-6},
	"gpt-3.5-turbo":   {InputPerToken: 0.5e-6, OutputPerToken: 1.5e-6},
	"o1":              {InputPerToken: 15e-6, OutputPerToken: 60e-6},
	"o1-mini":         {InputPerToken: 3e-6, OutputPerToken: 12e-6},
	"o3-mini":         {InputPerToken: 1.1e-6, OutputPerToken: 4.4e-6},
	"gpt-4.1":         {InputPerToken: 2e-6, OutputPerToken: 8e-6},
	"gpt-4.1-mini":    {InputPerToken: 0.4e-6, OutputPerToken: 1.6e-6},
	"gpt-4.1-nano":    {InputPerToken: 0.1e-6, OutputPerToken: 0.4e-6},
	"gpt-4.5-preview": {InputPerToken: 75e-6, OutputPerToken: 150e-6},
	"gpt-5-mini":      {InputPerToken: 1.5e-6, OutputPerToken: 6e-6},

	// OpenAI embeddings
	"text-embedding-3-small": {InputPerToken: 0.02e-6, OutputPerToken: 0},
	"text-embedding-3-large": {InputPerToken: 0.13e-6, OutputPerToken: 0},
	"text-embedding-ada-002": {InputPerToken: 0.1e-6, OutputPerToken: 0},

	// OpenAI TTS (per character ≈ per token approximation)
	"tts-1":           {InputPerToken: 15e-6, OutputPerToken: 0},
	"tts-1-hd":        {InputPerToken: 30e-6, OutputPerToken: 0},
	"gpt-4o-mini-tts": {InputPerToken: 0.6e-6, OutputPerToken: 12e-6},

	// OpenAI STT (per second ≈ not token-based; use 0 as placeholder)
	"whisper-1":         {InputPerToken: 0, OutputPerToken: 0},
	"gpt-4o-transcribe": {InputPerToken: 0, OutputPerToken: 0},

	// Anthropic
	"claude-sonnet-4-20250514":                 {InputPerToken: 3e-6, OutputPerToken: 15e-6},
	"claude-3-5-sonnet-20241022":               {InputPerToken: 3e-6, OutputPerToken: 15e-6},
	"claude-3-5-haiku-20241022":                {InputPerToken: 0.8e-6, OutputPerToken: 4e-6},
	"claude-3-opus-20240229":                   {InputPerToken: 15e-6, OutputPerToken: 75e-6},
	"claude-3-haiku-20240307":                  {InputPerToken: 0.25e-6, OutputPerToken: 1.25e-6},
	"anthropic.claude-opus-4-7":                {InputPerToken: 22e-6, OutputPerToken: 110e-6},
	"anthropic.claude-opus-4-6-v1":             {InputPerToken: 20e-6, OutputPerToken: 100e-6},
	"anthropic.claude-sonnet-4-6":              {InputPerToken: 3e-6, OutputPerToken: 15e-6},
	"anthropic.claude-haiku-4-5-20251001-v1:0": {InputPerToken: 1e-6, OutputPerToken: 5e-6},

	// Gemini
	"gemini-2.5-flash": {InputPerToken: 0.15e-6, OutputPerToken: 0.6e-6},
	"gemini-2.5-pro":   {InputPerToken: 1.25e-6, OutputPerToken: 10e-6},
	"gemini-2.0-flash": {InputPerToken: 0.1e-6, OutputPerToken: 0.4e-6},
	"gemini-1.5-pro":   {InputPerToken: 1.25e-6, OutputPerToken: 5e-6},
	"gemini-1.5-flash": {InputPerToken: 0.075e-6, OutputPerToken: 0.3e-6},

	// OpenRouter xAI Grok
	"openrouter/x-ai/grok-3-mini": {InputPerToken: 0.30e-6, OutputPerToken: 0.50e-6},
	"openrouter/x-ai/grok-4-fast": {InputPerToken: 0.20e-6, OutputPerToken: 0.50e-6},
	"openrouter/x-ai/grok-4.20":   {InputPerToken: 1.25e-6, OutputPerToken: 2.50e-6},

	// Amazon Bedrock practical low-cost models
	"amazon.nova-micro-v1:0": {InputPerToken: 0.035e-6, OutputPerToken: 0.14e-6},
	"amazon.nova-lite-v1:0":  {InputPerToken: 0.06e-6, OutputPerToken: 0.24e-6},
	"amazon.nova-pro-v1:0":   {InputPerToken: 0.80e-6, OutputPerToken: 3.20e-6},
	// Nova 2 Lite — pricing from AWS public docs (us-east-1, on-demand).
	"us.amazon.nova-2-lite-v1:0": {InputPerToken: 0.10e-6, OutputPerToken: 0.40e-6},
}

// EstimateCostUSD returns a local cost estimate for a request.
// Returns 0 for subscription providers (free) and unknown models.
func EstimateCostUSD(provider, model string, tokensIn, tokensOut int) float64 {
	// Subscription providers are free — no cost
	switch provider {
	case "copilot", "codex", "opencode", "claude-max", "meridian",
		"openai-pro-1", "openai-pro", "copilot-1":
		return 0
	}

	// Resolve cost aliases first (meridian-prefixed, shorthand names)
	resolved := resolveCostAlias(model)
	cost, ok := modelCosts[resolved]
	if !ok {
		// Try prefix matching for versioned model names (e.g. "gpt-4o-2024-08-06")
		cost, ok = matchModelPrefix(resolved)
		if !ok {
			return 0
		}
	}

	return cost.InputPerToken*float64(tokensIn) + cost.OutputPerToken*float64(tokensOut)
}

// costAliases maps model name variants to canonical pricing names.
// Ported from v1's PRICE_ALIASES (smart-router.js).
var costAliases = map[string]string{
	"meridian/claude-sonnet-4-6":  "claude-sonnet-4-20250514",
	"claude-sonnet-4-6":           "claude-sonnet-4-20250514",
	"claude-opus-4-6":             "claude-3-opus-20240229",
	"bedrock/claude-opus-4.7":     "anthropic.claude-opus-4-7",
	"bedrock/claude-sonnet-4.6":   "anthropic.claude-sonnet-4-6",
	"bedrock/claude-haiku-4.5":    "anthropic.claude-haiku-4-5-20251001-v1:0",
	"bedrock/nova-micro":          "amazon.nova-micro-v1:0",
	"bedrock/nova-lite":           "amazon.nova-lite-v1:0",
	"bedrock/nova-pro":            "amazon.nova-pro-v1:0",
	"bedrock/nova-2-lite":         "us.amazon.nova-2-lite-v1:0",
	"openrouter/x-ai/grok-3-mini": "openrouter/x-ai/grok-3-mini",
	"openrouter/x-ai/grok-4-fast": "openrouter/x-ai/grok-4-fast",
	"openrouter/x-ai/grok-4.20":   "openrouter/x-ai/grok-4.20",
}

// resolveCostAlias maps model name variants to canonical pricing names.
// Also strips "meridian/" prefix for models not in the explicit alias map.
func resolveCostAlias(model string) string {
	if canonical, ok := costAliases[model]; ok {
		return canonical
	}
	if strings.HasPrefix(model, "meridian/") {
		return strings.TrimPrefix(model, "meridian/")
	}
	if strings.HasPrefix(model, "bedrock/") {
		return strings.TrimPrefix(model, "bedrock/")
	}
	return model
}

// matchModelPrefix finds the best matching cost entry by prefix.
func matchModelPrefix(model string) (ModelCost, bool) {
	bestKey := ""
	for key := range modelCosts {
		if strings.HasPrefix(model, key) && len(key) > len(bestKey) {
			bestKey = key
		}
	}
	if bestKey != "" {
		return modelCosts[bestKey], true
	}
	return ModelCost{}, false
}
