package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConvertResponsesAPIToChat_BasicMessage(t *testing.T) {
	req := &responsesRequest{
		Model:        "gpt-4o",
		Instructions: "You are helpful",
		Input: []responsesInputItem{
			{Type: "message", Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
	}
	result := convertResponsesAPIToChat(req)

	msgs := result["messages"].([]map[string]interface{})
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0]["role"] != "system" {
		t.Errorf("first message role = %v, want system", msgs[0]["role"])
	}
	if msgs[1]["role"] != "user" {
		t.Errorf("second message role = %v, want user", msgs[1]["role"])
	}
	if result["model"] != "gpt-4o" {
		t.Errorf("model = %v, want gpt-4o", result["model"])
	}
}

func TestConvertResponsesAPIToChat_FunctionCall(t *testing.T) {
	req := &responsesRequest{
		Model: "gpt-4o",
		Input: []responsesInputItem{
			{Type: "function_call", CallID: "call_1", Name: "get_weather", Arguments: `{"city":"London"}`},
			{Type: "function_call_output", CallID: "call_1", Output: "sunny"},
		},
	}
	result := convertResponsesAPIToChat(req)
	msgs := result["messages"].([]map[string]interface{})

	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0]["role"] != "assistant" {
		t.Errorf("function_call should map to assistant")
	}
	if msgs[1]["role"] != "tool" {
		t.Errorf("function_call_output should map to tool")
	}
}

func TestConvertResponsesAPIToChat_OptionalFields(t *testing.T) {
	temp := 0.5
	topP := 0.9
	maxTokens := 100
	seed := 42
	req := &responsesRequest{
		Model:           "gpt-4o",
		Temperature:     &temp,
		TopP:            &topP,
		MaxOutputTokens: &maxTokens,
		Seed:            &seed,
		Reasoning:       &responsesReasoning{Effort: "medium"},
	}
	result := convertResponsesAPIToChat(req)

	if result["temperature"] != 0.5 {
		t.Errorf("temperature = %v, want 0.5", result["temperature"])
	}
	if result["max_tokens"] != 100 {
		t.Errorf("max_tokens = %v, want 100", result["max_tokens"])
	}
	if result["reasoning_effort"] != "medium" {
		t.Errorf("reasoning_effort = %v, want medium", result["reasoning_effort"])
	}
}

func TestConvertChatToResponsesAPI_TextResponse(t *testing.T) {
	chatResp := &chatCompletionResponse{
		ID:    "chatcmpl-123",
		Model: "gpt-4o",
		Choices: []chatChoice{{
			Message:      chatMessage{Role: "assistant", Content: "Hello!"},
			FinishReason: "stop",
		}},
		Usage: &chatUsage{PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15},
	}
	result := convertChatToResponsesAPI(chatResp, "gpt-4o")

	if result["status"] != "completed" {
		t.Errorf("status = %v, want completed", result["status"])
	}
	if result["object"] != "response" {
		t.Errorf("object = %v, want response", result["object"])
	}
	output := result["output"].([]map[string]interface{})
	if len(output) != 1 || output[0]["type"] != "message" {
		t.Errorf("unexpected output: %v", output)
	}
}

func TestConvertChatToResponsesAPI_ToolCalls(t *testing.T) {
	chatResp := &chatCompletionResponse{
		ID:    "chatcmpl-456",
		Model: "gpt-4o",
		Choices: []chatChoice{{
			Message: chatMessage{
				Role: "assistant",
				ToolCalls: []chatToolCall{{
					ID:       "call_1",
					Type:     "function",
					Function: chatToolFunction{Name: "get_weather", Arguments: `{"city":"NYC"}`},
				}},
			},
			FinishReason: "tool_calls",
		}},
	}
	result := convertChatToResponsesAPI(chatResp, "gpt-4o")
	output := result["output"].([]map[string]interface{})
	if len(output) != 1 || output[0]["type"] != "function_call" {
		t.Errorf("expected function_call output, got %v", output)
	}
	if output[0]["name"] != "get_weather" {
		t.Errorf("name = %v, want get_weather", output[0]["name"])
	}
}

func TestConvertChatToResponsesAPI_IncompleteStatus(t *testing.T) {
	chatResp := &chatCompletionResponse{
		Choices: []chatChoice{{
			Message:      chatMessage{Content: "partial"},
			FinishReason: "length",
		}},
	}
	result := convertChatToResponsesAPI(chatResp, "gpt-4o")
	if result["status"] != "incomplete" {
		t.Errorf("status = %v, want incomplete", result["status"])
	}
}

func TestResponsesHandler_StreamNotSupported(t *testing.T) {
	// Streaming is now supported. This test verifies that a streaming request
	// with a valid upstream handler does NOT return 501.
	chatHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: {\"id\":\"chatcmpl-x\",\"model\":\"gpt-4o\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	h := NewResponsesHandler(chatHandler)
	body := `{"model":"gpt-4o","input":[{"type":"message","role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Handle(w, req)
	if w.Code == http.StatusNotImplemented {
		t.Errorf("streaming is now supported; got 501 Not Implemented")
	}
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 for valid streaming request", w.Code)
	}
}

func TestResponsesHandler_InvalidJSON(t *testing.T) {
	h := NewResponsesHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader("{bad"))
	w := httptest.NewRecorder()

	h.Handle(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestResponsesHandler_EndToEnd(t *testing.T) {
	// Mock chat handler that returns a fixed response
	mockChat := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"id":    "chatcmpl-test",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{{
				"message":       map[string]interface{}{"role": "assistant", "content": "Hi there!"},
				"finish_reason": "stop",
			}},
			"usage": map[string]interface{}{
				"prompt_tokens": 5, "completion_tokens": 3, "total_tokens": 8,
			},
		})
	})

	h := NewResponsesHandler(mockChat)
	body := `{"model":"gpt-4o","input":[{"type":"message","role":"user","content":"Hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Handle(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if resp["object"] != "response" {
		t.Errorf("object = %v, want response", resp["object"])
	}
	if resp["status"] != "completed" {
		t.Errorf("status = %v, want completed", resp["status"])
	}
	output := resp["output"].([]interface{})
	if len(output) != 1 {
		t.Fatalf("expected 1 output item, got %d", len(output))
	}
}

func TestNormalizeResponsesTools_FlatFormat(t *testing.T) {
	flat := `{"type":"function","name":"get_weather","parameters":{"type":"object"}}`
	tools := []json.RawMessage{json.RawMessage(flat)}
	result := normalizeResponsesTools(tools)

	var parsed map[string]interface{}
	json.Unmarshal(result[0], &parsed)
	fn, ok := parsed["function"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected function key, got %v", parsed)
	}
	if fn["name"] != "get_weather" {
		t.Errorf("name = %v, want get_weather", fn["name"])
	}
}
