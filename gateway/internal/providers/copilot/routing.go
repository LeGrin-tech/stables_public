package copilot

import "regexp"

// SECTION: Dual-endpoint routing

// Copilot Chat API models
var copilotChatPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^claude-`),
	regexp.MustCompile(`^gpt-4o`),
	regexp.MustCompile(`^gpt-4\.1`),
	regexp.MustCompile(`^gpt-5`),
	regexp.MustCompile(`^gemini-`),
}

// GitHub Models API models
var githubModelsPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^deepseek-`),
	regexp.MustCompile(`^phi-`),
	regexp.MustCompile(`^llama-`),
	regexp.MustCompile(`^o3-`),
	regexp.MustCompile(`^o4-`),
	regexp.MustCompile(`^cohere-`),
	regexp.MustCompile(`^mistral-`),
	regexp.MustCompile(`^grok-`),
	regexp.MustCompile(`^xai/`),
}

// ResolveEndpoint maps a model name to its target endpoint.
// Returns "copilot-chat", "github-models", or "" for unknown models.
func ResolveEndpoint(model string) string {
	for _, p := range copilotChatPatterns {
		if p.MatchString(model) {
			return "copilot-chat"
		}
	}
	for _, p := range githubModelsPatterns {
		if p.MatchString(model) {
			return "github-models"
		}
	}
	return ""
}
