package copilot

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SECTION: Responses API response → Chat Completions response conversion

// knownResponsesOutputTypes is the set of output item types this adapter can
// safely translate. Any type not in this set causes a typed error (fail loud).
var knownResponsesOutputTypes = map[string]bool{
	"message":       true,
	"function_call": true,
}

// skippableResponsesOutputTypes contains output item types that are valid in
// GPT-5-class Responses API responses but carry no Chat Completions equivalent.
// These are silently skipped during conversion rather than causing an error.
// "reasoning" items appear before message/function_call in o-series / GPT-5 outputs.
var skippableResponsesOutputTypes = map[string]bool{
	"reasoning": true,
}

// convertResponsesResponseToChat converts an OpenAI Responses API response body
// to Chat Completions format so the gateway's downstream handler is unaffected.
//
// Output item handling:
//   - "message"       → choices[0].message.content (text extraction)
//   - "function_call" → choices[0].message.tool_calls[], finish_reason="tool_calls"
//   - anything else   → typed error (fail loud, no silent drops)
func convertResponsesResponseToChat(body []byte, model string) ([]byte, error) {
	// Use a raw map to avoid struct field mismatches across API versions.
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse responses response: %w", err)
	}

	id, _ := resp["id"].(string)
	usage, _ := resp["usage"].(map[string]interface{})
	inputTokens := intFromMap(usage, "input_tokens")
	outputTokens := intFromMap(usage, "output_tokens")

	output, _ := resp["output"].([]interface{})

	var text string
	var toolCalls []interface{}
	finishReason := "stop"

	for i, raw := range output {
		item, ok := raw.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf(
				"copilot responses adapter: output[%d] is not an object (got %T); "+
					"cannot safely translate to Chat Completions format", i, raw)
		}
		itemType, _ := item["type"].(string)

		if skippableResponsesOutputTypes[itemType] {
			// Known non-chat item (e.g. "reasoning"): skip silently.
			continue
		}

		if !knownResponsesOutputTypes[itemType] {
			return nil, fmt.Errorf(
				"copilot responses adapter: unsupported output item type %q; "+
					"cannot safely translate to Chat Completions format", itemType)
		}

		switch itemType {
		case "message":
			text += extractResponsesText(item["content"])

		case "function_call":
			// Responses function_call → Chat tool_call entry.
			// Strict validation: malformed upstream must not silently produce empty fields.

			// call_id: must be a non-empty string (no fallback to "id" — fail loud).
			rawCallID, callIDPresent := item["call_id"]
			if !callIDPresent {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: call_id is required", i)
			}
			callID, callIDIsString := rawCallID.(string)
			if !callIDIsString {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: call_id must be a string, got %T", i, rawCallID)
			}
			if callID == "" {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: call_id must be a non-empty string", i)
			}

			// name: must be a non-empty string.
			rawName, namePresent := item["name"]
			if !namePresent {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: name is required", i)
			}
			name, nameIsString := rawName.(string)
			if !nameIsString {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: name must be a string, got %T", i, rawName)
			}
			if name == "" {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: name must be a non-empty string", i)
			}

			// arguments: must be present and a string; empty string is allowed (no-arg functions).
			rawArgs, argsPresent := item["arguments"]
			if !argsPresent {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: arguments is required", i)
			}
			args, argsIsString := rawArgs.(string)
			if !argsIsString {
				return nil, fmt.Errorf(
					"copilot responses adapter: output[%d] function_call: arguments must be a string, got %T", i, rawArgs)
			}

			toolCalls = append(toolCalls, map[string]interface{}{
				"id":   callID,
				"type": "function",
				"function": map[string]interface{}{
					"name":      name,
					"arguments": args,
				},
			})
			finishReason = "tool_calls"
		}
	}

	// Build the assistant message.
	msg := map[string]interface{}{
		"role":    "assistant",
		"content": text,
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}

	chatResp := map[string]interface{}{
		"id":     id,
		"object": "chat.completion",
		"model":  model,
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"message":       msg,
				"finish_reason": finishReason,
			},
		},
		"usage": map[string]interface{}{
			"prompt_tokens":     inputTokens,
			"completion_tokens": outputTokens,
			"total_tokens":      inputTokens + outputTokens,
		},
	}

	return json.Marshal(chatResp)
}

// extractResponsesText pulls plain text from a Responses API message content field.
// Content may be a string or an array of content parts (output_text / text).
func extractResponsesText(content interface{}) string {
	switch c := content.(type) {
	case string:
		return c
	case []interface{}:
		var sb strings.Builder
		for _, part := range c {
			pm, ok := part.(map[string]interface{})
			if !ok {
				continue
			}
			t, _ := pm["type"].(string)
			if t == "output_text" || t == "text" {
				if txt, ok := pm["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	}
	return ""
}

// intFromMap safely reads an int from a map[string]interface{} JSON field.
func intFromMap(m map[string]interface{}, key string) int {
	if m == nil {
		return 0
	}
	v, _ := m[key].(float64)
	return int(v)
}
