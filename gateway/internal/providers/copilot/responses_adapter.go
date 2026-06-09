package copilot

// SECTION: Responses API adapter for /responses-only Copilot models
//
// LESSON (2026-05-10): Copilot model presence in GET /models is insufficient.
// `supported_endpoints` controls transport. gpt-5.5 is only accessible via
// /responses, NOT /chat/completions. Always check supported_endpoints before
// routing a new Copilot model to /chat/completions.
//
// To add a future /responses-only model: add its bare name to responsesOnlyModels.

const responsesPath = "/responses"

// responsesOnlyModels is the explicit set of Copilot models that MUST use
// /responses instead of /chat/completions. Data-driven: add new models here
// when Copilot CAPI GET /models shows supported_endpoints=["/responses"] only.
var responsesOnlyModels = map[string]bool{
	"gpt-5.5": true,
}

// isResponsesModel reports whether the given bare model name (no "copilot/" prefix)
// must be dispatched to /responses instead of /chat/completions.
func isResponsesModel(model string) bool {
	return responsesOnlyModels[model]
}
