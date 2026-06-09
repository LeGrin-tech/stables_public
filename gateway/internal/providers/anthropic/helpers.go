package anthropic

import (
	"encoding/json"
)

// SECTION: Shared constants

const (
	jsonKeyArguments           = "arguments"
	jsonKeyContent             = "content"
	jsonKeyFunction            = "function"
	jsonKeyID                  = "id"
	jsonKeyModel               = "model"
	jsonKeyName                = "name"
	jsonKeyRole                = "role"
	jsonKeyType                = "type"
	jsonKeyToolCalls           = "tool_calls"
	jsonTypeFunction           = "function"
	jsonTypeTool               = "tool"
	jsonTypeToolUse            = "tool_use"
	objectChatCompletion       = "chat.completion"
	objectChatCompletionChunk  = "chat.completion.chunk"
	roleAssistant              = "assistant"
	roleSystem                 = "system"
	roleUser                   = "user"
	stopReasonStop             = "stop"
	finishReasonToolCalls      = "tool_calls"
	toolCallsFieldName         = "tool_calls"
	contentBlockTypeText       = "text"
	contentBlockTypeToolResult = "tool_result"
	toolUseIDField             = "tool_use_id"
	toolChoiceAuto             = "auto"
	toolChoiceNone             = "none"
	toolChoiceAny              = "any"
)

// SECTION: Helpers

// extractRequestModel gets the model from the (already-converted) Anthropic request body.
func extractRequestModel(body []byte) (string, bool) {
	var req struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &req) != nil {
		return "", false
	}
	return req.Model, req.Model != ""
}

// jsonFloat64ToInt extracts an integer from a JSON map (handles float64 from encoding/json).
func jsonFloat64ToInt(m map[string]interface{}, key string) int {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
