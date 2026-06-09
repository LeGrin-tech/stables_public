package handlers

import (
	"encoding/json"
	"testing"
)

func TestSanitizeGeminiToolSchemas_NoTools(t *testing.T) {
	body := []byte(`{"model":"gemini-pro","messages":[{"role":"user","content":"hi"}]}`)
	result := sanitizeGeminiToolSchemas(body)
	if string(result) != string(body) {
		t.Error("body without tools should be returned unchanged")
	}
}

func TestSanitizeGeminiToolSchemas_StripsFields(t *testing.T) {
	body := []byte(`{
		"model":"gemini-pro",
		"tools":[{
			"type":"function",
			"function":{
				"name":"get_weather",
				"parameters":{
					"type":"object",
					"$schema":"http://json-schema.org/draft-07/schema#",
					"additionalProperties":false,
					"properties":{
						"location":{
							"type":"string",
							"default":"NYC",
							"description":"city name"
						}
					},
					"patternProperties":{"^x-":{"type":"string"}}
				}
			}
		}]
	}`)

	result := sanitizeGeminiToolSchemas(body)

	var parsed map[string]interface{}
	if err := json.Unmarshal(result, &parsed); err != nil {
		t.Fatalf("failed to parse result: %v", err)
	}

	tools := parsed["tools"].([]interface{})
	fn := tools[0].(map[string]interface{})["function"].(map[string]interface{})
	params := fn["parameters"].(map[string]interface{})

	for _, key := range []string{"additionalProperties", "patternProperties", "$schema"} {
		if _, ok := params[key]; ok {
			t.Errorf("expected %q to be stripped from parameters", key)
		}
	}

	// Nested default in properties.location should also be stripped
	props := params["properties"].(map[string]interface{})
	loc := props["location"].(map[string]interface{})
	if _, ok := loc["default"]; ok {
		t.Error("expected 'default' to be stripped from nested property")
	}

	// Non-stripped fields should remain
	if loc["type"] != "string" {
		t.Error("'type' should be preserved")
	}
	if loc["description"] != "city name" {
		t.Error("'description' should be preserved")
	}
}

func TestSanitizeGeminiToolSchemas_NoStrippableFields(t *testing.T) {
	body := []byte(`{"model":"gemini-pro","tools":[{"type":"function","function":{"name":"calc","parameters":{"type":"object","properties":{"a":{"type":"number"}}}}}]}`)
	result := sanitizeGeminiToolSchemas(body)

	// Should return body unchanged (no fields to strip)
	var orig, res map[string]interface{}
	json.Unmarshal(body, &orig)
	json.Unmarshal(result, &res)

	origJSON, _ := json.Marshal(orig)
	resJSON, _ := json.Marshal(res)
	if string(origJSON) != string(resJSON) {
		t.Error("body without strippable fields should be semantically unchanged")
	}
}

func TestSanitizeGeminiToolSchemas_InvalidJSON(t *testing.T) {
	body := []byte(`not json`)
	result := sanitizeGeminiToolSchemas(body)
	if string(result) != string(body) {
		t.Error("invalid JSON should be returned unchanged")
	}
}

func TestStripSchemaKeys_DeepNested(t *testing.T) {
	schema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"inner": map[string]interface{}{
				"type":                 "object",
				"additionalProperties": true,
				"properties": map[string]interface{}{
					"deep": map[string]interface{}{
						"type":    "string",
						"default": "val",
					},
				},
			},
		},
	}

	if !stripSchemaKeys(schema) {
		t.Error("should report changes")
	}

	inner := schema["properties"].(map[string]interface{})["inner"].(map[string]interface{})
	if _, ok := inner["additionalProperties"]; ok {
		t.Error("additionalProperties should be stripped at nested level")
	}

	deep := inner["properties"].(map[string]interface{})["deep"].(map[string]interface{})
	if _, ok := deep["default"]; ok {
		t.Error("default should be stripped at deep nested level")
	}
}

func TestStripSchemaKeys_Array(t *testing.T) {
	schema := []interface{}{
		map[string]interface{}{
			"$schema": "draft-07",
			"type":    "string",
		},
	}

	if !stripSchemaKeys(schema) {
		t.Error("should report changes in array items")
	}

	item := schema[0].(map[string]interface{})
	if _, ok := item["$schema"]; ok {
		t.Error("$schema should be stripped from array items")
	}
}
