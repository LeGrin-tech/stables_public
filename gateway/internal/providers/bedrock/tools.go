package bedrock

// SECTION: OpenAI → Bedrock Converse tool-call translation
//
// Policy: strict/full — no silent degradation.
//   - tool_choice "none" is rejected (Bedrock has no equivalent; omitting toolConfig
//     when tools are present is not semantically equivalent to "none").
//   - Nova models reject tools entirely (Converse API does not support them).
//   - tool_use response blocks are translated to OpenAI tool_calls format.
//   - "tool" role messages are translated to Bedrock ToolResultBlock in user messages.

import (
	"encoding/json"
	"fmt"
	"strings"

	brdocument "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// openAITool is the OpenAI function-tool wire format.
type openAITool struct {
	Type     string         `json:"type"`
	Function openAIFunction `json:"function"`
}

type openAIFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

// translateToolConfig converts an OpenAI tools array and optional tool_choice into
// a Bedrock ToolConfiguration. Returns nil if tools is empty or nil.
func translateToolConfig(toolsJSON json.RawMessage, toolChoice interface{}) (*brtypes.ToolConfiguration, error) {
	if len(toolsJSON) == 0 {
		return nil, nil
	}

	var rawTools []openAITool
	if err := json.Unmarshal(toolsJSON, &rawTools); err != nil {
		return nil, fmt.Errorf("bedrock: parse tools: %w", err)
	}
	if len(rawTools) == 0 {
		return nil, nil
	}

	tools := make([]brtypes.Tool, 0, len(rawTools))
	for _, t := range rawTools {
		if t.Type != "function" {
			return nil, fmt.Errorf("bedrock: unsupported tool type %q (only 'function' is supported)", t.Type)
		}
		spec, err := buildToolSpec(t.Function)
		if err != nil {
			return nil, err
		}
		tools = append(tools, spec)
	}

	cfg := &brtypes.ToolConfiguration{Tools: tools}

	if toolChoice != nil {
		choice, err := parseToolChoice(toolChoice)
		if err != nil {
			return nil, err
		}
		cfg.ToolChoice = choice
	}

	return cfg, nil
}

// buildToolSpec converts an OpenAI function definition to a Bedrock ToolMemberToolSpec.
func buildToolSpec(fn openAIFunction) (*brtypes.ToolMemberToolSpec, error) {
	if fn.Name == "" {
		return nil, fmt.Errorf("bedrock: tool function missing name")
	}

	// Default to empty object schema if parameters are absent.
	params := fn.Parameters
	if len(params) == 0 {
		params = json.RawMessage(`{"type":"object"}`)
	}

	var schemaDoc interface{}
	if err := json.Unmarshal(params, &schemaDoc); err != nil {
		return nil, fmt.Errorf("bedrock: parse tool parameters for %q: %w", fn.Name, err)
	}

	spec := &brtypes.ToolMemberToolSpec{
		Value: brtypes.ToolSpecification{
			Name:        &fn.Name,
			InputSchema: &brtypes.ToolInputSchemaMemberJson{Value: brdocument.NewLazyDocument(schemaDoc)},
		},
	}
	if fn.Description != "" {
		spec.Value.Description = &fn.Description
	}
	return spec, nil
}

// parseToolChoice converts an OpenAI tool_choice value (string or object) to a
// Bedrock ToolChoice. Strict policy: "none" is rejected.
func parseToolChoice(tc interface{}) (brtypes.ToolChoice, error) {
	switch v := tc.(type) {
	case string:
		return translateToolChoice(v)
	case map[string]interface{}:
		return translateToolChoiceObject(v)
	default:
		return nil, fmt.Errorf("bedrock: unsupported tool_choice type %T", tc)
	}
}

// translateToolChoice converts a string tool_choice to Bedrock ToolChoice.
func translateToolChoice(tc string) (brtypes.ToolChoice, error) {
	switch tc {
	case "auto":
		return &brtypes.ToolChoiceMemberAuto{Value: brtypes.AutoToolChoice{}}, nil
	case "required":
		return &brtypes.ToolChoiceMemberAny{Value: brtypes.AnyToolChoice{}}, nil
	case "none":
		// Strict policy: Bedrock has no "none" equivalent. Sending no toolConfig
		// when tools are present is ambiguous. Reject explicitly.
		return nil, fmt.Errorf("bedrock: tool_choice=none is not supported; Bedrock has no equivalent — omit tools from the request instead")
	default:
		return nil, fmt.Errorf("bedrock: unsupported tool_choice string %q", tc)
	}
}

// translateToolChoiceObject converts an OpenAI object tool_choice ({"type":"function","function":{"name":"..."}})
// to a Bedrock ToolChoiceMemberTool.
func translateToolChoiceObject(tc map[string]interface{}) (brtypes.ToolChoice, error) {
	tcType, _ := tc["type"].(string)
	if tcType != "function" {
		return nil, fmt.Errorf("bedrock: unsupported tool_choice object type %q", tcType)
	}
	fn, _ := tc["function"].(map[string]interface{})
	name, _ := fn["name"].(string)
	if name == "" {
		return nil, fmt.Errorf("bedrock: tool_choice object missing function.name")
	}
	nameCopy := name
	return &brtypes.ToolChoiceMemberTool{Value: brtypes.SpecificToolChoice{Name: &nameCopy}}, nil
}

// SECTION: Response translation — ToolUse blocks → OpenAI tool_calls

// extractToolCalls scans Bedrock content blocks and returns OpenAI-format tool_calls
// if any ToolUse blocks are present.
func extractToolCalls(content []brtypes.ContentBlock) ([]map[string]interface{}, error) {
	var calls []map[string]interface{}
	for _, block := range content {
		tu, ok := block.(*brtypes.ContentBlockMemberToolUse)
		if !ok {
			continue
		}
		call, err := toolUseToOpenAI(tu.Value)
		if err != nil {
			return nil, err
		}
		calls = append(calls, call)
	}
	return calls, nil
}

// toolUseToOpenAI converts a single Bedrock ToolUseBlock to an OpenAI tool_call object.
func toolUseToOpenAI(tu brtypes.ToolUseBlock) (map[string]interface{}, error) {
	id := ""
	if tu.ToolUseId != nil {
		id = *tu.ToolUseId
	}
	name := ""
	if tu.Name != nil {
		name = *tu.Name
	}

	// Marshal the document.Interface input directly to JSON bytes for the arguments string.
	// We use MarshalSmithyDocument() directly to avoid the UnmarshalSmithyDocument round-trip
	// which fails when the underlying value is an interface{} type.
	var argsBytes []byte
	if tu.Input != nil {
		var err error
		argsBytes, err = tu.Input.MarshalSmithyDocument()
		if err != nil {
			return nil, fmt.Errorf("bedrock: marshal tool input for %q: %w", name, err)
		}
	} else {
		argsBytes = []byte("{}")
	}

	return map[string]interface{}{
		"id":   id,
		"type": "function",
		"function": map[string]interface{}{
			"name":      name,
			"arguments": string(argsBytes),
		},
	}, nil
}

// SECTION: Message conversion — "tool" role → Bedrock ToolResultBlock

// buildToolResultBlock converts an OpenAI "tool" role message to a Bedrock
// ContentBlockMemberToolResult. The toolCallID is required by Bedrock.
func buildToolResultBlock(content interface{}, toolCallID string) (*brtypes.ContentBlockMemberToolResult, error) {
	text, err := messageText(content)
	if err != nil {
		return nil, err
	}
	text = strings.TrimSpace(text)

	resultContent := []brtypes.ToolResultContentBlock{
		&brtypes.ToolResultContentBlockMemberText{Value: text},
	}
	return &brtypes.ContentBlockMemberToolResult{
		Value: brtypes.ToolResultBlock{
			ToolUseId: &toolCallID,
			Content:   resultContent,
		},
	}, nil
}

// SECTION: Assistant message with tool_use content blocks

// buildAssistantToolUseContent converts an OpenAI assistant message that contains
// tool_use content blocks (array form) into Bedrock ContentBlocks.
func buildAssistantToolUseContent(items []interface{}) ([]brtypes.ContentBlock, error) {
	var blocks []brtypes.ContentBlock
	for _, item := range items {
		block, ok := item.(map[string]interface{})
		if !ok {
			return nil, fmt.Errorf("bedrock: unsupported assistant content block type")
		}
		typeName, _ := block["type"].(string)
		switch typeName {
		case "text":
			text, _ := block["text"].(string)
			if text = strings.TrimSpace(text); text != "" {
				blocks = append(blocks, &brtypes.ContentBlockMemberText{Value: text})
			}
		case "tool_use":
			tu, err := buildToolUseBlock(block)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, tu)
		default:
			return nil, fmt.Errorf("bedrock: unsupported assistant content block type %q", typeName)
		}
	}
	return blocks, nil
}

// buildToolUseBlock converts an OpenAI tool_use content block to a Bedrock
// ContentBlockMemberToolUse.
func buildToolUseBlock(block map[string]interface{}) (*brtypes.ContentBlockMemberToolUse, error) {
	id, _ := block["id"].(string)
	name, _ := block["name"].(string)
	if name == "" {
		return nil, fmt.Errorf("bedrock: tool_use block missing name")
	}

	var inputDoc interface{}
	if input, ok := block["input"]; ok {
		inputDoc = input
	} else {
		inputDoc = map[string]interface{}{}
	}

	return &brtypes.ContentBlockMemberToolUse{
		Value: brtypes.ToolUseBlock{
			ToolUseId: &id,
			Name:      &name,
			Input:     brdocument.NewLazyDocument(inputDoc),
		},
	}, nil
}

// isNovaModelWithoutToolSupport returns true if the resolved model ID is an Amazon Nova
// model that does NOT support tool calls via Bedrock Converse API.
// Nova Pro supports tool calls; Nova Micro, Nova Lite, and Nova 2 Lite do not.
func isNovaModelWithoutToolSupport(modelID string) bool {
	lower := strings.ToLower(modelID)
	if !strings.Contains(lower, "nova") {
		return false
	}
	// Nova Pro supports tool calls via Bedrock Converse API.
	return !strings.Contains(lower, "nova-pro") && !strings.Contains(lower, "nova-pro-v1")
}
