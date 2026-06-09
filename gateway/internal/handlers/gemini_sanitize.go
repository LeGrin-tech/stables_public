package handlers

import "encoding/json"

// geminiStripKeys are JSON Schema fields that Gemini's native API rejects.
// v1 parity: sanitizeSchemaForGemini() in providers/google.js.
var geminiStripKeys = map[string]bool{
	"additionalProperties": true,
	"patternProperties":    true,
	"$schema":              true,
	"default":              true,
}

// sanitizeGeminiToolSchemas strips Gemini-incompatible JSON Schema fields
// from the tools[].function.parameters subtree in an OpenAI-format request body.
// Returns the original body unchanged if no tools are present or on any error.
func sanitizeGeminiToolSchemas(body []byte) []byte {
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(body, &parsed); err != nil {
		return body
	}

	toolsRaw, ok := parsed["tools"]
	if !ok {
		return body
	}

	var tools []map[string]json.RawMessage
	if err := json.Unmarshal(toolsRaw, &tools); err != nil {
		return body
	}

	changed := false
	for i, tool := range tools {
		fnRaw, ok := tool["function"]
		if !ok {
			continue
		}
		var fn map[string]json.RawMessage
		if err := json.Unmarshal(fnRaw, &fn); err != nil {
			continue
		}
		paramsRaw, ok := fn["parameters"]
		if !ok {
			continue
		}
		var params interface{}
		if err := json.Unmarshal(paramsRaw, &params); err != nil {
			continue
		}
		if stripSchemaKeys(params) {
			changed = true
			newParams, _ := json.Marshal(params)
			fn["parameters"] = newParams
			newFn, _ := json.Marshal(fn)
			tools[i]["function"] = newFn
		}
	}

	if !changed {
		return body
	}

	newTools, _ := json.Marshal(tools)
	parsed["tools"] = newTools
	result, err := json.Marshal(parsed)
	if err != nil {
		return body
	}
	return result
}

// stripSchemaKeys recursively removes geminiStripKeys from a JSON Schema tree.
// Returns true if any key was removed.
func stripSchemaKeys(v interface{}) bool {
	switch val := v.(type) {
	case map[string]interface{}:
		removed := false
		for k := range val {
			if geminiStripKeys[k] {
				delete(val, k)
				removed = true
			}
		}
		for _, child := range val {
			if stripSchemaKeys(child) {
				removed = true
			}
		}
		return removed
	case []interface{}:
		removed := false
		for _, item := range val {
			if stripSchemaKeys(item) {
				removed = true
			}
		}
		return removed
	}
	return false
}
