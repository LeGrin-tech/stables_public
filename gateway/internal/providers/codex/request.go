package codex

import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"strings"
)

var stripCodexTemperature = regexp.MustCompile(`^gpt-5\.(4|5)($|[-:])`)

// convertToCodexRequest converts a Chat Completions request body to Codex backend format.
func convertToCodexRequest(body []byte) ([]byte, error) {
	var chat map[string]interface{}
	if err := json.Unmarshal(body, &chat); err != nil {
		preview := string(body)
		if len(preview) > 500 {
			preview = preview[:500] + "..."
		}
		log.Printf("[codex] PARSE ERROR: body len=%d err=%v preview=%q", len(body), err, preview)
		return nil, fmt.Errorf("parse request: %w", err)
	}

	model, _ := chat[jsonKeyModel].(string)
	model = strings.TrimPrefix(model, "codex/")

	messages, _ := chat["messages"].([]interface{})
	var instructions []string
	var input []interface{}

	for _, m := range messages {
		msg, ok := m.(map[string]interface{})
		if !ok {
			continue
		}
		role, _ := msg[jsonKeyRole].(string)

		switch role {
		case "system", "developer":
			content := normalizeContent(msg[jsonKeyContent])
			if content != "" {
				instructions = append(instructions, content)
			}

		case "user":
			input = append(input, map[string]interface{}{
				jsonKeyType:    jsonTypeMessage,
				jsonKeyRole:    "user",
				jsonKeyContent: normalizeContent(msg[jsonKeyContent]),
			})

		case roleAssistant:
			toolCalls, hasToolCalls := msg[jsonKeyToolCalls].([]interface{})
			if hasToolCalls && len(toolCalls) > 0 {
				content := normalizeContent(msg[jsonKeyContent])
				if content != "" {
					input = append(input, map[string]interface{}{
						jsonKeyType:    jsonTypeMessage,
						jsonKeyRole:    roleAssistant,
						jsonKeyContent: content,
					})
				}
				for _, tc := range toolCalls {
					tcMap, ok := tc.(map[string]interface{})
					if !ok {
						continue
					}
					fn, _ := tcMap[jsonKeyFunction].(map[string]interface{})
					callID, _ := tcMap[jsonKeyID].(string)
					name, _ := fn[jsonKeyName].(string)
					args, _ := fn[jsonKeyArguments].(string)
					input = append(input, map[string]interface{}{
						jsonKeyType:      jsonTypeFunctionCall,
						"call_id":        callID,
						jsonKeyName:      name,
						jsonKeyArguments: args,
					})
				}
			} else {
				input = append(input, map[string]interface{}{
					jsonKeyType:    jsonTypeMessage,
					jsonKeyRole:    roleAssistant,
					jsonKeyContent: normalizeContent(msg[jsonKeyContent]),
				})
			}

		case "tool":
			callID, _ := msg["tool_call_id"].(string)
			content := normalizeContent(msg[jsonKeyContent])
			input = append(input, map[string]interface{}{
				jsonKeyType: jsonTypeFunctionCallOutput,
				"call_id":   callID,
				"output":    content,
			})
		}
	}

	req := map[string]interface{}{
		jsonKeyModel:   model,
		"instructions": strings.Join(instructions, "\n"),
		"input":        input,
		"stream":       true, // Codex backend always streams
		"store":        false,
	}

	if tools, ok := chat["tools"].([]interface{}); ok && len(tools) > 0 {
		req["tools"] = normalizeTools(tools)
	}
	if tc, ok := chat["tool_choice"]; ok && tc != nil {
		req["tool_choice"] = normalizeToolChoice(tc)
	}

	if temp, ok := chat["temperature"]; ok && temp != nil && !stripCodexTemperature.MatchString(model) {
		req["temperature"] = temp
	}
	if topP, ok := chat["top_p"]; ok && topP != nil {
		req["top_p"] = topP
	}

	if effort, ok := chat["reasoning_effort"]; ok && effort != nil {
		req["reasoning"] = map[string]interface{}{"effort": effort}
	}
	if reasoning, ok := chat["reasoning"]; ok && reasoning != nil {
		req["reasoning"] = reasoning
	}

	return json.Marshal(req)
}

// normalizeContent converts message content (string or content parts array) to string.
func normalizeContent(content interface{}) string {
	if content == nil {
		return ""
	}
	if s, ok := content.(string); ok {
		return s
	}
	parts, ok := content.([]interface{})
	if !ok {
		s := fmt.Sprintf("%v", content)
		if s == "<nil>" {
			return ""
		}
		return s
	}
	var texts []string
	for _, p := range parts {
		pm, ok := p.(map[string]interface{})
		if !ok {
			continue
		}
		if pm[jsonKeyType] == "text" {
			if text, ok := pm["text"].(string); ok {
				texts = append(texts, text)
			}
		}
	}
	return strings.Join(texts, "")
}

// normalizeTools converts Chat Completions tools format to Responses API format.
func normalizeTools(tools []interface{}) []interface{} {
	var out []interface{}
	for _, t := range tools {
		tm, ok := t.(map[string]interface{})
		if !ok {
			out = append(out, t)
			continue
		}
		fn, hasFn := tm[jsonKeyFunction].(map[string]interface{})
		if tm[jsonKeyType] == jsonTypeFunction && hasFn {
			normalized := map[string]interface{}{
				jsonKeyType: jsonTypeFunction,
				jsonKeyName: fn[jsonKeyName],
			}
			if desc, ok := fn["description"]; ok {
				normalized["description"] = desc
			}
			if params, ok := fn["parameters"]; ok {
				normalized["parameters"] = params
			}
			if strict, ok := fn["strict"]; ok {
				normalized["strict"] = strict
			}
			out = append(out, normalized)
		} else {
			out = append(out, t)
		}
	}
	return out
}

// normalizeToolChoice converts Chat Completions tool_choice to Responses API format.
func normalizeToolChoice(tc interface{}) interface{} {
	tcMap, ok := tc.(map[string]interface{})
	if !ok {
		return tc // "auto", "none", "required" — pass through
	}
	fn, hasFn := tcMap[jsonKeyFunction].(map[string]interface{})
	if tcMap[jsonKeyType] == jsonTypeFunction && hasFn {
		if name, ok := fn[jsonKeyName].(string); ok {
			return map[string]interface{}{jsonKeyType: jsonTypeFunction, jsonKeyName: name}
		}
	}
	return tc
}
