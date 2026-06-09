package codex

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// translateCodexSSE reads Codex backend SSE from r and writes standard OpenAI SSE to w.
func translateCodexSSE(r io.Reader, w io.Writer, model string) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	sentRole := false
	toolCallIndexByItemID := make(map[string]int)
	nextToolIndex := 0
	// streamID is generated once and shared across all chunks in the stream (OpenAI spec).
	streamID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())

	var currentEvent string
	var dataLines []string

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			if currentEvent != "" && len(dataLines) > 0 {
				emitOpenAIChunks(w, currentEvent, strings.Join(dataLines, ""), model, streamID, &sentRole, toolCallIndexByItemID, &nextToolIndex)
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
		emitOpenAIChunks(w, currentEvent, strings.Join(dataLines, ""), model, streamID, &sentRole, toolCallIndexByItemID, &nextToolIndex)
	}

	fmt.Fprintf(w, "data: [DONE]\n\n")

	return scanner.Err()
}

// emitOpenAIChunks translates a single Codex backend SSE event into standard OpenAI SSE chunk(s).
func emitOpenAIChunks(w io.Writer, event, dataStr, model, streamID string, sentRole *bool, toolIndexMap map[string]int, nextIdx *int) {
	var data map[string]interface{}
	if json.Unmarshal([]byte(dataStr), &data) != nil {
		return
	}

	if !*sentRole && (event == "response.created" || event == "response.output_text.delta" || event == "response.output_item.added") {
		writeSSEChunk(w, buildDeltaChunk(model, streamID, map[string]interface{}{"role": "assistant"}, nil))
		*sentRole = true
	}

	switch event {
	case "response.output_text.delta":
		delta, _ := data["delta"].(string)
		if delta == "" {
			return
		}
		writeSSEChunk(w, buildDeltaChunk(model, streamID, map[string]interface{}{"content": delta}, nil))

	case "response.output_item.added":
		item, ok := data["item"].(map[string]interface{})
		if !ok || item[jsonKeyType] != jsonTypeFunctionCall {
			return
		}
		callID, _ := item["call_id"].(string)
		if callID == "" {
			callID, _ = item["id"].(string)
		}
		name, _ := item["name"].(string)

		idx := *nextIdx
		if itemID, ok := item["id"].(string); ok && itemID != "" {
			toolIndexMap[itemID] = idx
		}
		*nextIdx = idx + 1

		tc := map[string]interface{}{
			"index": idx,
			"id":    callID,
			"type":  "function",
			"function": map[string]interface{}{
				"name":      name,
				"arguments": "",
			},
		}
		writeSSEChunk(w, buildDeltaChunk(model, streamID, nil, []interface{}{tc}))

	case "response.function_call_arguments.delta":
		argDelta, _ := data["delta"].(string)
		if argDelta == "" {
			return
		}
		itemID, _ := data["item_id"].(string)
		idx, ok := toolIndexMap[itemID]
		if !ok && *nextIdx > 0 {
			idx = *nextIdx - 1
		}
		tc := map[string]interface{}{
			"index": idx,
			"function": map[string]interface{}{
				"arguments": argDelta,
			},
		}
		writeSSEChunk(w, buildDeltaChunk(model, streamID, nil, []interface{}{tc}))

	case "response.completed":
		response := data
		if r, ok := data["response"].(map[string]interface{}); ok {
			response = r
		}
		finishReason := "stop"
		if *nextIdx > 0 {
			finishReason = finishReasonToolCalls
		}
		chunk := map[string]interface{}{
			"id":     streamID,
			"object": objectChatCompletionChunk,
			"model":  model,
			"choices": []interface{}{
				map[string]interface{}{
					"index":         0,
					"delta":         map[string]interface{}{},
					"finish_reason": finishReason,
				},
			},
		}
		if usage, ok := response["usage"].(map[string]interface{}); ok {
			chunk["usage"] = map[string]interface{}{
				"prompt_tokens":     jsonInt(usage, "input_tokens"),
				"completion_tokens": jsonInt(usage, "output_tokens"),
				"total_tokens":      jsonInt(usage, "total_tokens"),
			}
		}
		writeSSEChunk(w, chunk)
	}
}

// buildDeltaChunk creates a standard OpenAI streaming chunk with delta content.
// streamID must be the same value for all chunks in a single stream (OpenAI spec).
// The passed-in delta map is never mutated.
func buildDeltaChunk(model, streamID string, delta map[string]interface{}, toolCalls []interface{}) map[string]interface{} {
	// Copy delta to avoid mutating the caller's map.
	merged := make(map[string]interface{}, len(delta)+1)
	for k, v := range delta {
		merged[k] = v
	}
	if len(toolCalls) > 0 {
		merged[jsonKeyToolCalls] = toolCalls
	}
	return map[string]interface{}{
		"id":     streamID,
		"object": objectChatCompletionChunk,
		"model":  model,
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         merged,
				"finish_reason": nil,
			},
		},
	}
}

// writeSSEChunk writes a single SSE data line.
func writeSSEChunk(w io.Writer, chunk map[string]interface{}) {
	data, err := json.Marshal(chunk)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
}
