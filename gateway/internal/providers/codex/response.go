package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// collectCodexResponse reads Codex backend SSE events and builds a Chat Completions response.
func collectCodexResponse(r io.Reader, model string) (map[string]interface{}, error) {
	state := &codexState{
		model:                 model,
		toolCallIndexByItemID: make(map[string]int),
	}

	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	var currentEvent string
	var dataLines []string

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			if currentEvent != "" && len(dataLines) > 0 {
				state.handleEvent(currentEvent, strings.Join(dataLines, ""))
			}
			currentEvent = ""
			dataLines = nil
			continue
		}

		if strings.HasPrefix(line, "event: ") {
			currentEvent = strings.TrimSpace(line[7:])
		} else if strings.HasPrefix(line, "data: ") {
			dataLines = append(dataLines, line[6:])
		}
	}

	if currentEvent != "" && len(dataLines) > 0 {
		state.handleEvent(currentEvent, strings.Join(dataLines, ""))
	}

	return state.buildResponse(), nil
}

type codexState struct {
	id                    string
	model                 string
	status                string
	text                  string
	toolCalls             []map[string]interface{}
	toolCallIndexByItemID map[string]int
	usage                 map[string]interface{}
}

func (s *codexState) handleEvent(event, dataStr string) {
	var data map[string]interface{}
	if json.Unmarshal([]byte(dataStr), &data) != nil {
		return
	}

	switch event {
	case "response.created", "response.completed":
		response := data
		if r, ok := data["response"].(map[string]interface{}); ok {
			response = r
		}
		if id, ok := response["id"].(string); ok && id != "" {
			s.id = id
		}
		if m, ok := response["model"].(string); ok && m != "" {
			s.model = m
		}
		if st, ok := response["status"].(string); ok {
			s.status = st
		}
		if u, ok := response["usage"].(map[string]interface{}); ok {
			s.usage = u
		}

	case "response.output_text.delta":
		if delta, ok := data["delta"].(string); ok {
			s.text += delta
		}

	case "response.output_item.added":
		item, ok := data["item"].(map[string]interface{})
		if !ok {
			return
		}
		if item["type"] != "function_call" {
			return
		}
		callID, _ := item["call_id"].(string)
		if callID == "" {
			callID, _ = item["id"].(string)
		}
		name, _ := item["name"].(string)
		args, _ := item["arguments"].(string)
		tc := map[string]interface{}{
			"id":   callID,
			"type": "function",
			"function": map[string]interface{}{
				"name":      name,
				"arguments": args,
			},
		}
		s.toolCalls = append(s.toolCalls, tc)
		if itemID, ok := item["id"].(string); ok && itemID != "" {
			s.toolCallIndexByItemID[itemID] = len(s.toolCalls) - 1
		}

	case "response.function_call_arguments.delta":
		delta, _ := data["delta"].(string)
		if delta == "" {
			return
		}
		itemID, _ := data["item_id"].(string)
		idx, ok := s.toolCallIndexByItemID[itemID]
		if !ok && len(s.toolCalls) > 0 {
			idx = len(s.toolCalls) - 1
		} else if !ok {
			return
		}
		fn, _ := s.toolCalls[idx]["function"].(map[string]interface{})
		if fn != nil {
			existing, _ := fn["arguments"].(string)
			fn["arguments"] = existing + delta
		}
	}
}

func (s *codexState) buildResponse() map[string]interface{} {
	for _, tc := range s.toolCalls {
		fn, _ := tc["function"].(map[string]interface{})
		if fn != nil {
			if args, _ := fn["arguments"].(string); args == "" {
				fn["arguments"] = "{}"
			}
		}
	}

	message := map[string]interface{}{"role": "assistant"}
	finishReason := "stop"

	if len(s.toolCalls) > 0 {
		message["content"] = nil
		if s.text != "" {
			message["content"] = s.text
		}
		message[jsonKeyToolCalls] = s.toolCalls
		finishReason = finishReasonToolCalls
	} else {
		message["content"] = s.text
		if s.status == "incomplete" {
			finishReason = "length"
		}
	}

	id := s.id
	if id == "" {
		id = fmt.Sprintf("codex-%d", time.Now().UnixMilli())
	}

	promptTokens := jsonInt(s.usage, "input_tokens")
	completionTokens := jsonInt(s.usage, "output_tokens")
	totalTokens := jsonInt(s.usage, "total_tokens")
	if totalTokens == 0 {
		totalTokens = promptTokens + completionTokens
	}

	return map[string]interface{}{
		"id":     id,
		"object": objectChatCompletion,
		"model":  s.model,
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
			"total_tokens":      totalTokens,
		},
	}
}
