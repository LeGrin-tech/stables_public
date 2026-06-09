package routing

import "encoding/json"

// SECTION: Constants for eligibility limits

const (
	limitMaxMessages  = 10
	limitMaxUserTurns = 5
	limitTotalChars   = 10000
	limitApproxTokens = 2500
	limitMaxTokens    = 2000
	charsPerToken     = 4
)

// SECTION: Constants for eligibility reasons

const (
	reasonUnparseableBody     = "unparseable_body"
	reasonStreamingRequested  = "streaming_requested"
	reasonToolsPresent        = "tools_present"
	reasonToolChoiceRequested = "tool_choice_requested"
	reasonNonTextContent      = "non_text_content"
	reasonTooManyMessages     = "too_many_messages"
	reasonTooManyUserTurns    = "too_many_user_turns"
	reasonPromptTooLong       = "prompt_too_long"
	reasonLongContext         = "long_context"
	reasonLargeMaxTokens      = "large_max_tokens"
)

// SECTION: Constants for content types

const (
	contentTypeText = "text"
	contentTypeNone = "none"
)

// CheapFirstModel is the default cheap model used by the cheap-first strategy.
// Mirrors v1: CHEAP_FIRST_MODEL = { provider: 'openai', model: 'gpt-5-mini' }
var CheapFirstModel = ChainStep{
	Provider: "copilot",
	Models:   []string{"gpt-5-mini"},
}

// CheapFirstEligibility holds the result of cheap-first eligibility assessment.
type CheapFirstEligibility struct {
	Eligible     bool     `json:"eligible"`
	Reasons      []string `json:"reasons"`
	MessageCount int      `json:"message_count"`
	TotalChars   int      `json:"total_chars"`
	ApproxTokens int      `json:"approx_tokens"`
}

// AssessCheapFirstEligibility checks whether a request is eligible for cheap-first routing.
// Ported from v1 assessCheapFirstEligibility() and relaxed:
//   - non-streaming only
//   - no tool_choice / tools
//   - text-only (no images/files)
//   - ≤10 messages, ≤5 user turns
//   - ≤10000 chars, ≤5000 approx tokens
//   - ≤2000 max_tokens
func AssessCheapFirstEligibility(body []byte, isStreaming bool) CheapFirstEligibility {
	result := CheapFirstEligibility{}

	req, err := parseRequest(body)
	if err != nil {
		result.Reasons = append(result.Reasons, reasonUnparseableBody)
		return result
	}

	result.Reasons = append(result.Reasons,
		checkStreaming(isStreaming, req.Stream)...)

	result.Reasons = append(result.Reasons,
		checkTools(req.Tools, req.ToolChoice)...)

	result.Reasons = append(result.Reasons,
		checkMessageLimits(req.Messages, req.TotalChars)...)

	result.MessageCount = len(req.Messages)
	result.TotalChars = req.TotalChars
	result.ApproxTokens = req.TotalChars / charsPerToken

	if result.ApproxTokens > limitApproxTokens {
		result.Reasons = append(result.Reasons, reasonLongContext)
	}
	if req.MaxTokens > limitMaxTokens {
		result.Reasons = append(result.Reasons, reasonLargeMaxTokens)
	}

	result.Eligible = len(result.Reasons) == 0
	return result
}

// SECTION: Request parsing

type parsedRequest struct {
	Messages   []messageContent
	Tools      []json.RawMessage
	ToolChoice interface{}
	MaxTokens  int
	Stream     bool
	TotalChars int
}

type messageContent struct {
	Role    string
	Content interface{}
}

func parseRequest(body []byte) (parsedRequest, error) {
	var raw struct {
		Messages []struct {
			Role    string      `json:"role"`
			Content interface{} `json:"content"`
		} `json:"messages"`
		Tools      []json.RawMessage `json:"tools"`
		ToolChoice interface{}       `json:"tool_choice"`
		MaxTokens  int               `json:"max_tokens"`
		Stream     bool              `json:"stream"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return parsedRequest{}, err
	}

	req := parsedRequest{
		Tools:      raw.Tools,
		ToolChoice: raw.ToolChoice,
		MaxTokens:  raw.MaxTokens,
		Stream:     raw.Stream,
	}
	for _, m := range raw.Messages {
		req.Messages = append(req.Messages, messageContent{Role: m.Role, Content: m.Content})
		req.TotalChars += extractTextLength(m.Content)
	}
	return req, nil
}

// SECTION: Eligibility checks

func checkStreaming(isStreamingArg, isStreamingBody bool) []string {
	if isStreamingArg || isStreamingBody {
		return []string{reasonStreamingRequested}
	}
	return nil
}

func checkTools(tools []json.RawMessage, toolChoice interface{}) []string {
	var reasons []string
	if len(tools) > 0 {
		reasons = append(reasons, reasonToolsPresent)
	}
	if toolChoice != nil {
		if tc, ok := toolChoice.(string); !ok || tc != contentTypeNone {
			reasons = append(reasons, reasonToolChoiceRequested)
		}
	}
	return reasons
}

func checkMessageLimits(messages []messageContent, totalChars int) []string {
	var reasons []string
	userMsgCount := 0
	nonTextParts := 0

	for _, msg := range messages {
		if msg.Role == "user" {
			userMsgCount++
		}
		nonTextParts += countNonTextParts(msg.Content)
	}

	if nonTextParts > 0 {
		reasons = append(reasons, reasonNonTextContent)
	}
	if len(messages) > limitMaxMessages {
		reasons = append(reasons, reasonTooManyMessages)
	}
	if userMsgCount > limitMaxUserTurns {
		reasons = append(reasons, reasonTooManyUserTurns)
	}
	if totalChars > limitTotalChars {
		reasons = append(reasons, reasonPromptTooLong)
	}

	return reasons
}

// SECTION: Content analysis helpers

func extractTextLength(content interface{}) int {
	switch c := content.(type) {
	case string:
		return len(c)
	case []interface{}:
		return sumTextPartsLength(c)
	default:
		return 0
	}
}

func sumTextPartsLength(parts []interface{}) int {
	total := 0
	for _, part := range parts {
		if text := extractTextFromPart(part); text != "" {
			total += len(text)
		}
	}
	return total
}

func extractTextFromPart(part interface{}) string {
	m, ok := part.(map[string]interface{})
	if !ok {
		return ""
	}
	if m["type"] != contentTypeText {
		return ""
	}
	text, _ := m["text"].(string)
	return text
}

func countNonTextParts(content interface{}) int {
	parts, ok := content.([]interface{})
	if !ok {
		return 0
	}
	return countNonTextPartsInSlice(parts)
}

func countNonTextPartsInSlice(parts []interface{}) int {
	count := 0
	for _, part := range parts {
		if !isTextPart(part) {
			count++
		}
	}
	return count
}

func isTextPart(part interface{}) bool {
	m, ok := part.(map[string]interface{})
	if !ok {
		return false
	}
	t, _ := m["type"].(string)
	return t == contentTypeText
}

// BuildCheapFirstChain returns [cheap_model, baseline] when eligible,
// or [baseline] when not eligible. The baseline comes from the client's
// configured fallback chain or the auto default.
// Duplicate provider:model pairs are removed (v1 parity: dedupeChain).
func BuildCheapFirstChain(eligible bool, baseline []ChainStep) []ChainStep {
	if !eligible || len(baseline) == 0 {
		return baseline
	}
	chain := make([]ChainStep, 0, 1+len(baseline))
	chain = append(chain, CheapFirstModel)
	chain = append(chain, baseline...)
	return DedupeChain(chain)
}

// DedupeChain removes duplicate provider:model[0] pairs from a chain,
// keeping the first occurrence. Mirrors v1 dedupeChain().
func DedupeChain(chain []ChainStep) []ChainStep {
	seen := make(map[string]bool, len(chain))
	result := make([]ChainStep, 0, len(chain))
	for _, step := range chain {
		if len(step.Models) == 0 {
			continue
		}
		key := step.Provider + ":" + step.Models[0]
		if seen[key] {
			continue
		}
		seen[key] = true
		result = append(result, step)
	}
	return result
}
