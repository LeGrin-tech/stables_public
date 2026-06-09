package copilot

import (
	"encoding/json"
)

// SECTION: Response transformation

// normalizeChoices merges parallel tool calls from separate choices into a single choice.
// Copilot Chat API returns one tool_call per choice; OpenAI standard packs them all in one.
func normalizeChoices(body []byte) []byte {
	var resp map[string]interface{}
	if json.Unmarshal(body, &resp) != nil {
		return body
	}
	choices, ok := resp["choices"].([]interface{})
	if !ok || len(choices) <= 1 {
		return body
	}

	var toolChoices []map[string]interface{}
	var textChoice map[string]interface{}

	for _, c := range choices {
		choice, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		msg, _ := choice["message"].(map[string]interface{})
		if msg == nil {
			continue
		}
		tc, _ := msg["tool_calls"].([]interface{})
		if len(tc) > 0 {
			toolChoices = append(toolChoices, choice)
		} else if textChoice == nil {
			textChoice = choice
		}
	}

	if len(toolChoices) <= 1 {
		return body
	}

	// Merge all tool_calls into the first tool choice
	var allToolCalls []interface{}
	for _, tc := range toolChoices {
		msg := tc["message"].(map[string]interface{})
		calls := msg["tool_calls"].([]interface{})
		allToolCalls = append(allToolCalls, calls...)
	}

	// Use text content from text choice or first tool choice
	var content interface{}
	if textChoice != nil {
		msg := textChoice["message"].(map[string]interface{})
		content = msg["content"]
	} else {
		msg := toolChoices[0]["message"].(map[string]interface{})
		content = msg["content"]
	}

	merged := map[string]interface{}{
		"index": 0,
		"message": map[string]interface{}{
			"role":       "assistant",
			"content":    content,
			"tool_calls": allToolCalls,
		},
		"finish_reason": "tool_calls",
	}
	resp["choices"] = []interface{}{merged}

	out, err := json.Marshal(resp)
	if err != nil {
		return body
	}
	return out
}
