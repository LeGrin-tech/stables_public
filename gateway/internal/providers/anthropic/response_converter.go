package anthropic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SECTION: Anthropic → OpenAI response conversion (non-streaming)

// ConvertAnthropicResponseToOpenAI converts an Anthropic Messages API response
// to OpenAI Chat Completions format. If the body already looks like an OpenAI
// response (has "choices" key), it is returned as-is.
func ConvertAnthropicResponseToOpenAI(body []byte) ([]byte, error) {
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse anthropic response: %w", err)
	}

	// Safety: if response already has "choices", it's already OpenAI format.
	if _, ok := resp["choices"]; ok {
		return body, nil
	}

	// Extract fields from Anthropic response.
	id, _ := resp[jsonKeyID].(string)
	model, _ := resp[jsonKeyModel].(string)
	stopReason, _ := resp["stop_reason"].(string)
	contentBlocks, _ := resp[jsonKeyContent].([]interface{})
	usageMap, _ := resp["usage"].(map[string]interface{})

	// Build the message.
	var textParts []string
	var toolCalls []interface{}
	for _, block := range contentBlocks {
		b, ok := block.(map[string]interface{})
		if !ok {
			continue
		}
		blockType, _ := b[jsonKeyType].(string)
		switch blockType {
		case "text":
			if text, ok := b["text"].(string); ok {
				textParts = append(textParts, text)
			}
		case jsonTypeToolUse:
			toolID, _ := b[jsonKeyID].(string)
			name, _ := b[jsonKeyName].(string)
			inputObj := b["input"]
			argsBytes, err := json.Marshal(inputObj)
			if err != nil {
				argsBytes = []byte("{}")
			}
			toolCalls = append(toolCalls, map[string]interface{}{
				jsonKeyID:   toolID,
				jsonKeyType: jsonTypeFunction,
				jsonKeyFunction: map[string]interface{}{
					jsonKeyName: name,
					"arguments": string(argsBytes),
				},
			})
			// "thinking" blocks are skipped — not part of OpenAI format.
		}
	}

	message := map[string]interface{}{jsonKeyRole: roleAssistant}
	if len(toolCalls) > 0 {
		message[toolCallsFieldName] = toolCalls
		if len(textParts) > 0 {
			message[jsonKeyContent] = strings.Join(textParts, "")
		} else {
			message[jsonKeyContent] = nil
		}
	} else {
		message[jsonKeyContent] = strings.Join(textParts, "")
	}

	// Map finish reason.
	finishReason := mapStopReason(stopReason)

	// Map usage.
	promptTokens := jsonFloat64ToInt(usageMap, "input_tokens")
	completionTokens := jsonFloat64ToInt(usageMap, "output_tokens")

	// Build OpenAI response ID.
	openaiID := id
	if openaiID != "" && !strings.HasPrefix(openaiID, "chatcmpl-") {
		openaiID = "chatcmpl-" + openaiID
	}

	result := map[string]interface{}{
		"id":         openaiID,
		"object":     objectChatCompletion,
		"created":    time.Now().Unix(),
		jsonKeyModel: model,
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"message":       message,
				"finish_reason": finishReason,
			},
		},
		"usage": map[string]interface{}{
			"prompt_tokens":     promptTokens,
			"completion_tokens": completionTokens,
			"total_tokens":      promptTokens + completionTokens,
		},
	}

	return json.Marshal(result)
}

// mapStopReason converts Anthropic stop_reason to OpenAI finish_reason.
func mapStopReason(reason string) string {
	switch reason {
	case "end_turn":
		return stopReasonStop
	case jsonTypeToolUse:
		return finishReasonToolCalls
	case "max_tokens":
		return "length"
	case "stop_sequence":
		return stopReasonStop
	default:
		return stopReasonStop
	}
}
