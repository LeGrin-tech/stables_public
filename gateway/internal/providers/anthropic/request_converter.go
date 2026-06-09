package anthropic

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"
)

// SECTION: OpenAI Chat Completions → Anthropic Messages format conversion

// ConvertToAnthropicRequest converts an OpenAI Chat Completions request body
// to Anthropic Messages API format. Detects OpenAI-format tools and messages
// and converts them; passes through already-native Anthropic requests as-is.
func ConvertToAnthropicRequest(body []byte) ([]byte, error) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		preview := string(body)
		if len(preview) > 500 {
			preview = preview[:500] + "..."
		}
		log.Printf("[anthropic] PARSE ERROR: body len=%d err=%v preview=%q", len(body), err, preview)
		return nil, fmt.Errorf("parse request: %w", err)
	}

	changed := false

	// Convert tools: [{type:"function", function:{name,description,parameters}}]
	// → [{name, description, input_schema: parameters}]
	if tools, ok := req["tools"].([]interface{}); ok && len(tools) > 0 {
		if converted, didConvert := convertTools(tools); didConvert {
			req["tools"] = converted
			changed = true
		}
	}

	// Convert tool_choice from OpenAI format to Anthropic format
	if tc, ok := req["tool_choice"]; ok && tc != nil {
		if converted, didConvert := convertToolChoice(tc); didConvert {
			req["tool_choice"] = converted
			changed = true
		}
	}

	// Extract system messages and convert message formats
	if msgs, ok := req["messages"].([]interface{}); ok {
		system, converted, didConvert := convertMessages(msgs)
		if didConvert {
			req["messages"] = converted
			changed = true
		}
		if system != "" {
			req["system"] = system
			changed = true
		}
	}

	if !changed {
		return body, nil
	}
	return json.Marshal(req)
}

// convertTools converts OpenAI-format tools to Anthropic format.
// Returns the converted tools and whether any conversion was performed.
func convertTools(tools []interface{}) ([]interface{}, bool) {
	didConvert := false
	out := make([]interface{}, 0, len(tools))
	for _, t := range tools {
		tm, ok := t.(map[string]interface{})
		if !ok {
			out = append(out, t)
			continue
		}
		fn, hasFn := tm[jsonKeyFunction].(map[string]interface{})
		if tm[jsonKeyType] == jsonTypeFunction && hasFn {
			// OpenAI format → Anthropic format
			anthropicTool := map[string]interface{}{
				jsonKeyName: fn[jsonKeyName],
			}
			if desc, ok := fn["description"]; ok {
				anthropicTool["description"] = desc
			}
			if params, ok := fn["parameters"]; ok {
				anthropicTool["input_schema"] = params
			} else {
				anthropicTool["input_schema"] = map[string]interface{}{"type": "object"}
			}
			out = append(out, anthropicTool)
			didConvert = true
		} else {
			out = append(out, t) // already Anthropic format
		}
	}
	return out, didConvert
}

// convertToolChoice converts OpenAI tool_choice to Anthropic format.
// OpenAI: "auto" | "none" | "required" | {type:"function", function:{name:"x"}}
// Anthropic: {type:"auto"} | {type:"none"} | {type:"any"} | {type:"tool", name:"x"}
func convertToolChoice(tc interface{}) (interface{}, bool) {
	switch v := tc.(type) {
	case string:
		switch v {
		case toolChoiceAuto:
			return map[string]interface{}{jsonKeyType: toolChoiceAuto}, true
		case toolChoiceNone:
			return map[string]interface{}{jsonKeyType: toolChoiceNone}, true
		case "required":
			return map[string]interface{}{jsonKeyType: toolChoiceAny}, true
		}
	case map[string]interface{}:
		if v[jsonKeyType] == jsonTypeFunction {
			if fn, ok := v[jsonKeyFunction].(map[string]interface{}); ok {
				if name, ok := fn[jsonKeyName].(string); ok {
					return map[string]interface{}{jsonKeyType: jsonTypeTool, jsonKeyName: name}, true
				}
			}
		}
	}
	return tc, false
}

// convertMessages extracts system messages and converts OpenAI tool_calls/tool messages
// to Anthropic tool_use/tool_result content blocks.
// Returns: system prompt, converted messages, and whether conversion was needed.
func convertMessages(msgs []interface{}) (string, []interface{}, bool) {
	var systemParts []string
	var out []interface{}
	didConvert := false

	for _, m := range msgs {
		msg, ok := m.(map[string]interface{})
		if !ok {
			out = append(out, m)
			continue
		}
		role, _ := msg[jsonKeyRole].(string)

		switch role {
		case roleSystem:
			content, _ := msg[jsonKeyContent].(string)
			if content != "" {
				systemParts = append(systemParts, content)
			}
			didConvert = true

		case roleAssistant:
			toolCalls, hasToolCalls := msg[jsonKeyToolCalls].([]interface{})
			if hasToolCalls && len(toolCalls) > 0 {
				contentBlocks := buildAssistantContentBlocks(msg, toolCalls)
				out = append(out, map[string]interface{}{
					jsonKeyRole:    roleAssistant,
					jsonKeyContent: contentBlocks,
				})
				didConvert = true
			} else {
				out = append(out, msg)
			}

		case "tool":
			out = append(out, convertToolMessage(msg))
			didConvert = true

		default:
			// Translate image_url content parts for user (and other) messages.
			if converted, ok := convertImageURLContent(msg); ok {
				out = append(out, converted)
				didConvert = true
			} else {
				out = append(out, msg)
			}
		}
	}

	return strings.Join(systemParts, "\n"), out, didConvert
}

// convertImageURLContent translates OpenAI image_url content parts in a message
// to Anthropic image content blocks. Returns (converted, true) if any translation
// was performed; (nil, false) if the message needs no change.
func convertImageURLContent(msg map[string]interface{}) (map[string]interface{}, bool) {
	parts, ok := msg[jsonKeyContent].([]interface{})
	if !ok {
		return nil, false // string content or nil — no translation needed
	}
	hasImageURL := false
	for _, p := range parts {
		if m, ok := p.(map[string]interface{}); ok && m["type"] == "image_url" {
			hasImageURL = true
			break
		}
	}
	if !hasImageURL {
		return nil, false
	}

	converted := make([]interface{}, 0, len(parts))
	for _, p := range parts {
		m, ok := p.(map[string]interface{})
		if !ok || m["type"] != "image_url" {
			converted = append(converted, p)
			continue
		}
		imgURL, _ := m["image_url"].(map[string]interface{})
		url, _ := imgURL["url"].(string)
		converted = append(converted, buildAnthropicImageBlock(url))
	}

	out := make(map[string]interface{}, len(msg))
	for k, v := range msg {
		out[k] = v
	}
	out[jsonKeyContent] = converted
	return out, true
}

// buildAnthropicImageBlock converts an OpenAI image URL string to an Anthropic
// image content block. Supports:
//   - data URLs: "data:image/png;base64,<data>" → base64 source
//   - plain URLs: "https://..." → url source
func buildAnthropicImageBlock(url string) map[string]interface{} {
	if strings.HasPrefix(url, "data:") {
		// data:<mediaType>;base64,<data>
		rest := strings.TrimPrefix(url, "data:")
		semi := strings.Index(rest, ";")
		if semi > 0 && strings.HasPrefix(rest[semi+1:], "base64,") {
			mediaType := rest[:semi]
			data := rest[semi+1+len("base64,"):]
			return map[string]interface{}{
				"type": "image",
				"source": map[string]interface{}{
					"type":       "base64",
					"media_type": mediaType,
					"data":       data,
				},
			}
		}
	}
	// Plain URL
	return map[string]interface{}{
		"type": "image",
		"source": map[string]interface{}{
			"type": "url",
			"url":  url,
		},
	}
}

// buildAssistantContentBlocks constructs Anthropic content blocks from an assistant
// message that may contain text and/or tool_calls.
func buildAssistantContentBlocks(msg map[string]interface{}, toolCalls []interface{}) []interface{} {
	var contentBlocks []interface{}
	if text, ok := msg[jsonKeyContent].(string); ok && text != "" {
		contentBlocks = append(contentBlocks, map[string]interface{}{
			jsonKeyType: contentBlockTypeText,
			"text":      text,
		})
	}
	for _, tc := range toolCalls {
		if cb := buildToolUseContentBlock(tc); cb != nil {
			contentBlocks = append(contentBlocks, cb)
		}
	}
	return contentBlocks
}

// buildToolUseContentBlock converts a single OpenAI tool_call to an Anthropic
// tool_use content block. Returns nil if the tool_call cannot be parsed.
func buildToolUseContentBlock(tc interface{}) interface{} {
	tcMap, ok := tc.(map[string]interface{})
	if !ok {
		return nil
	}
	fn, _ := tcMap[jsonKeyFunction].(map[string]interface{})
	callID, _ := tcMap[jsonKeyID].(string)
	name, _ := fn[jsonKeyName].(string)
	argsStr, _ := fn[jsonKeyArguments].(string)
	var input interface{}
	if json.Unmarshal([]byte(argsStr), &input) != nil {
		input = map[string]interface{}{}
	}
	return map[string]interface{}{
		jsonKeyType: jsonTypeToolUse,
		jsonKeyID:   callID,
		jsonKeyName: name,
		"input":     input,
	}
}

// convertToolMessage converts an OpenAI tool message to an Anthropic user message
// containing a tool_result content block.
func convertToolMessage(msg map[string]interface{}) map[string]interface{} {
	callID, _ := msg["tool_call_id"].(string)
	content, _ := msg[jsonKeyContent].(string)
	return map[string]interface{}{
		jsonKeyRole: roleUser,
		jsonKeyContent: []interface{}{
			map[string]interface{}{
				jsonKeyType:    contentBlockTypeToolResult,
				toolUseIDField: callID,
				jsonKeyContent: content,
			},
		},
	}
}
