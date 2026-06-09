package handlers

import (
	"encoding/json"
	"fmt"
	"time"
)

// convertResponsesAPIToChat transforms Responses API request format to Chat Completions format.
func convertResponsesAPIToChat(req *responsesRequest) map[string]interface{} {
	messages := []map[string]interface{}{}

	if req.Instructions != "" {
		messages = append(messages, map[string]interface{}{
			"role":    "system",
			"content": req.Instructions,
		})
	}

	for _, item := range req.Input {
		switch item.Type {
		case "message":
			messages = append(messages, map[string]interface{}{
				"role":    item.Role,
				"content": item.Content,
			})
		case "function_call":
			messages = append(messages, map[string]interface{}{
				"role":    "assistant",
				"content": nil,
				"tool_calls": []map[string]interface{}{{
					"id":   item.CallID,
					"type": "function",
					"function": map[string]interface{}{
						"name":      item.Name,
						"arguments": orDefault(item.Arguments, "{}"),
					},
				}},
			})
		case "function_call_output":
			messages = append(messages, map[string]interface{}{
				"role":         "tool",
				"tool_call_id": item.CallID,
				"content":      orDefault(item.Output, ""),
			})
		}
	}

	result := map[string]interface{}{
		"model":    req.Model,
		"messages": messages,
	}

	if req.Temperature != nil {
		result["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		result["top_p"] = *req.TopP
	}
	if req.MaxOutputTokens != nil {
		result["max_tokens"] = *req.MaxOutputTokens
	}
	if req.Tools != nil {
		result["tools"] = normalizeResponsesTools(req.Tools)
	}
	if req.ToolChoice != nil {
		result["tool_choice"] = normalizeResponsesToolChoice(req.ToolChoice)
	}
	if req.Reasoning != nil && req.Reasoning.Effort != "" {
		result["reasoning_effort"] = req.Reasoning.Effort
	}
	if req.Seed != nil {
		result["seed"] = *req.Seed
	}
	if req.Text != nil && req.Text.Format != nil {
		result["response_format"] = req.Text.Format
	}

	return result
}

// convertChatToResponsesAPI transforms Chat Completions response to Responses API format.
func convertChatToResponsesAPI(resp *chatCompletionResponse, model string) map[string]interface{} {
	output := []map[string]interface{}{}

	if len(resp.Choices) > 0 {
		msg := resp.Choices[0].Message

		if msg.Content != "" {
			output = append(output, map[string]interface{}{
				"type": "message",
				"role": "assistant",
				"content": []map[string]interface{}{{
					"type": "output_text",
					"text": msg.Content,
				}},
			})
		}

		for _, tc := range msg.ToolCalls {
			output = append(output, map[string]interface{}{
				"type":      "function_call",
				"id":        tc.ID,
				"call_id":   tc.ID,
				"name":      tc.Function.Name,
				"arguments": orDefault(tc.Function.Arguments, "{}"),
			})
		}
	}

	status := "completed"
	if len(resp.Choices) > 0 && resp.Choices[0].FinishReason == "length" {
		status = "incomplete"
	}

	id := resp.ID
	if id == "" {
		id = fmt.Sprintf("resp_%d", time.Now().UnixMilli())
	}

	m := resp.Model
	if m == "" {
		m = model
	}

	result := map[string]interface{}{
		"id":     id,
		"object": "response",
		"model":  m,
		"status": status,
		"output": output,
	}

	if resp.Usage != nil {
		result["usage"] = map[string]interface{}{
			"input_tokens":  resp.Usage.PromptTokens,
			"output_tokens": resp.Usage.CompletionTokens,
			"total_tokens":  resp.Usage.TotalTokens,
		}
	}

	return result
}

// normalizeResponsesTools ensures tool format matches Chat Completions expectations.
func normalizeResponsesTools(tools []json.RawMessage) []json.RawMessage {
	normalized := make([]json.RawMessage, len(tools))
	for i, raw := range tools {
		var tool map[string]interface{}
		if err := json.Unmarshal(raw, &tool); err != nil {
			normalized[i] = raw
			continue
		}
		// If type=function and has "name" at top level but no "function" key, wrap it
		if tool["type"] == "function" && tool["name"] != nil && tool["function"] == nil {
			fn := map[string]interface{}{"name": tool["name"]}
			if v, ok := tool["description"]; ok {
				fn["description"] = v
			}
			if v, ok := tool["parameters"]; ok {
				fn["parameters"] = v
			}
			if v, ok := tool["strict"]; ok {
				fn["strict"] = v
			}
			wrapped := map[string]interface{}{"type": "function", "function": fn}
			b, _ := json.Marshal(wrapped)
			normalized[i] = b
		} else {
			normalized[i] = raw
		}
	}
	return normalized
}

// normalizeResponsesToolChoice ensures tool_choice format matches Chat Completions expectations.
func normalizeResponsesToolChoice(raw json.RawMessage) json.RawMessage {
	var tc map[string]interface{}
	if err := json.Unmarshal(raw, &tc); err != nil {
		return raw
	}
	// If type=function with name at top but no function.name, wrap it
	if tc["type"] == "function" && tc["name"] != nil {
		fn, ok := tc["function"].(map[string]interface{})
		if !ok || fn["name"] == nil {
			wrapped := map[string]interface{}{
				"type":     "function",
				"function": map[string]interface{}{"name": tc["name"]},
			}
			b, _ := json.Marshal(wrapped)
			return b
		}
	}
	return raw
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
