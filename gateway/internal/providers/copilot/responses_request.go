package copilot

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SECTION: Chat Completions → Responses API request conversion

// convertToResponsesRequest converts a Chat Completions request body to the
// OpenAI Responses API format accepted by api.githubcopilot.com/responses.
//
// Mapping:
//   - system/developer messages → instructions string
//   - user/assistant messages   → input[]{type:"message", role, content}
//   - assistant + tool_calls    → input[]{type:"function_call", call_id, name, arguments}
//   - tool messages             → input[]{type:"function_call_output", call_id, output}
//   - tools[]                   → Responses function tool shape (name/description/parameters at top level)
//   - tool_choice               → passed through as-is (string or object)
//   - max_tokens / max_completion_tokens → max_output_tokens
//   - stripped: parallel_tool_calls, service_tier, store, metadata, messages
func convertToResponsesRequest(body []byte) ([]byte, error) {
	var chat map[string]interface{}
	if err := json.Unmarshal(body, &chat); err != nil {
		return nil, fmt.Errorf("parse request: %w", err)
	}

	model, _ := chat["model"].(string)
	model = strings.TrimPrefix(model, "copilot/")

	messages, _ := chat["messages"].([]interface{})
	var instructions []string
	var input []interface{}

	for _, m := range messages {
		msg, ok := m.(map[string]interface{})
		if !ok {
			continue
		}
		role, _ := msg["role"].(string)

		switch role {
		case "system", "developer":
			content := normalizeResponsesContent(msg["content"])
			if content != "" {
				instructions = append(instructions, content)
			}

		case "assistant":
			// If the assistant message has tool_calls, emit function_call items.
			toolCalls, hasTC := msg["tool_calls"].([]interface{})
			if hasTC && len(toolCalls) > 0 {
				// Emit text content first if present.
				if content := normalizeResponsesContent(msg["content"]); content != "" {
					input = append(input, map[string]interface{}{
						"type":    "message",
						"role":    "assistant",
						"content": content,
					})
				}
				for i, tc := range toolCalls {
					tcMap, ok := tc.(map[string]interface{})
					if !ok {
						return nil, fmt.Errorf("tool_calls[%d] is not an object", i)
					}
					callID, hasID := tcMap["id"].(string)
					if !hasID || callID == "" {
						return nil, fmt.Errorf("tool_calls[%d]: id must be a non-empty string", i)
					}
					fn, hasFn := tcMap["function"].(map[string]interface{})
					if !hasFn {
						return nil, fmt.Errorf("tool_calls[%d]: function must be an object", i)
					}
					name, hasName := fn["name"].(string)
					if !hasName || name == "" {
						return nil, fmt.Errorf("tool_calls[%d]: function.name must be a non-empty string", i)
					}
					// arguments must be present and a string; empty string is allowed.
					rawArgs, argsPresent := fn["arguments"]
					if !argsPresent {
						return nil, fmt.Errorf("tool_calls[%d]: function.arguments is required", i)
					}
					args, argsIsString := rawArgs.(string)
					if !argsIsString {
						return nil, fmt.Errorf("tool_calls[%d]: function.arguments must be a string, got %T", i, rawArgs)
					}
					input = append(input, map[string]interface{}{
						"type":      "function_call",
						"call_id":   callID,
						"name":      name,
						"arguments": args,
					})
				}
			} else {
				input = append(input, map[string]interface{}{
					"type":    "message",
					"role":    "assistant",
					"content": normalizeResponsesContent(msg["content"]),
				})
			}

		case "tool":
			// Chat Completions tool result → Responses function_call_output.
			callID, _ := msg["tool_call_id"].(string)
			output := normalizeResponsesContent(msg["content"])
			input = append(input, map[string]interface{}{
				"type":    "function_call_output",
				"call_id": callID,
				"output":  output,
			})

		default: // "user"
			input = append(input, map[string]interface{}{
				"type":    "message",
				"role":    role,
				"content": normalizeResponsesContent(msg["content"]),
			})
		}
	}

	req := map[string]interface{}{
		"model": model,
		"input": input,
	}

	if len(instructions) > 0 {
		req["instructions"] = strings.Join(instructions, "\n")
	}

	// Translate token limit fields.
	if v, ok := chat["max_tokens"]; ok {
		req["max_output_tokens"] = v
	} else if v, ok := chat["max_completion_tokens"]; ok {
		req["max_output_tokens"] = v
	}

	// Convert tools from Chat schema to Responses function tool shape.
	// Chat: [{type:"function", function:{name, description, parameters}}]
	// Responses: [{type:"function", name, description, parameters}]
	if rawTools, ok := chat["tools"].([]interface{}); ok && len(rawTools) > 0 {
		converted, err := convertToolsToResponses(rawTools)
		if err != nil {
			return nil, fmt.Errorf("convert tools: %w", err)
		}
		req["tools"] = converted
	}

	// Pass tool_choice through as-is (string "auto"/"none"/"required" or object).
	if tc, ok := chat["tool_choice"]; ok && tc != nil {
		req["tool_choice"] = tc
	}

	// Pass through safe scalar fields.
	for _, field := range []string{"temperature", "top_p", "stream"} {
		if v, ok := chat[field]; ok && v != nil {
			req[field] = v
		}
	}

	// Explicitly do NOT copy: parallel_tool_calls, service_tier, store, metadata, messages, tools (handled above).

	return json.Marshal(req)
}

// convertToolsToResponses converts Chat Completions tool definitions to the
// Responses API function tool shape (fields promoted to top level, no wrapper).
func convertToolsToResponses(tools []interface{}) ([]interface{}, error) {
	out := make([]interface{}, 0, len(tools))
	for _, t := range tools {
		tm, ok := t.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("tool entry is not an object")
		}
		toolType, _ := tm["type"].(string)
		if toolType != "function" {
			return nil, fmt.Errorf("unsupported tool type %q for Responses API; only 'function' is supported", toolType)
		}
		fn, ok := tm["function"].(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("tool missing 'function' object")
		}
		entry := map[string]interface{}{
			"type": "function",
			"name": fn["name"],
		}
		if desc, ok := fn["description"]; ok {
			entry["description"] = desc
		}
		if params, ok := fn["parameters"]; ok {
			entry["parameters"] = params
		}
		if strict, ok := fn["strict"]; ok {
			entry["strict"] = strict
		}
		out = append(out, entry)
	}
	return out, nil
}

// normalizeResponsesContent converts message content to a plain string.
func normalizeResponsesContent(content interface{}) string {
	if content == nil {
		return ""
	}
	if s, ok := content.(string); ok {
		return s
	}
	parts, ok := content.([]interface{})
	if !ok {
		return fmt.Sprintf("%v", content)
	}
	var texts []string
	for _, p := range parts {
		pm, ok := p.(map[string]interface{})
		if !ok {
			continue
		}
		if t, ok := pm["text"].(string); ok {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "")
}
