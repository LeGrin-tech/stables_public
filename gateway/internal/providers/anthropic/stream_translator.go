package anthropic

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

// SECTION: Anthropic → OpenAI SSE translation (streaming)

// TranslateAnthropicSSE reads Anthropic SSE events from r and writes
// OpenAI-compatible SSE chunks to w.
func TranslateAnthropicSSE(r io.Reader, w io.Writer, requestModel string) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)

	state := &anthropicStreamState{
		model:            requestModel,
		toolIndexByBlock: make(map[int]int),
	}

	var currentEvent string
	var dataLines []string

	for scanner.Scan() {
		line := scanner.Text()

		if line == "" {
			// End of SSE event block.
			if currentEvent != "" && len(dataLines) > 0 {
				dataStr := strings.Join(dataLines, "")
				state.handleStreamEvent(w, currentEvent, dataStr)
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

	// Handle trailing event.
	if currentEvent != "" && len(dataLines) > 0 {
		state.handleStreamEvent(w, currentEvent, strings.Join(dataLines, ""))
	}

	// Emit [DONE].
	fmt.Fprintf(w, "data: [DONE]\n\n")

	return scanner.Err()
}

// anthropicStreamState tracks state while translating Anthropic SSE to OpenAI SSE.
type anthropicStreamState struct {
	id               string
	model            string
	sentRole         bool
	nextToolIndex    int
	toolIndexByBlock map[int]int // Anthropic content_block index → OpenAI tool_call index
	inputTokens      int
}

func (s *anthropicStreamState) handleStreamEvent(w io.Writer, event, dataStr string) {
	var data map[string]interface{}
	if json.Unmarshal([]byte(dataStr), &data) != nil {
		return
	}

	switch event {
	case "message_start":
		msg, _ := data["message"].(map[string]interface{})
		if msg == nil {
			return
		}
		if id, ok := msg["id"].(string); ok && id != "" {
			s.id = id
		}
		if m, ok := msg["model"].(string); ok && m != "" {
			if s.model == "" {
				s.model = m
			}
		}
		if usage, ok := msg["usage"].(map[string]interface{}); ok {
			s.inputTokens = jsonFloat64ToInt(usage, "input_tokens")
		}
		// Emit initial role chunk.
		s.sentRole = true
		writeAnthropicSSEChunk(w, s.buildChunk(
			map[string]interface{}{"role": "assistant", "content": ""},
			nil,
		))

	case "content_block_start":
		block, _ := data["content_block"].(map[string]interface{})
		if block == nil {
			return
		}
		blockType, _ := block["type"].(string)
		blockIndex := jsonFloat64ToInt(data, "index")

		if blockType == "tool_use" {
			// Emit tool_call start chunk.
			toolID, _ := block["id"].(string)
			name, _ := block["name"].(string)
			idx := s.nextToolIndex
			s.toolIndexByBlock[blockIndex] = idx
			s.nextToolIndex++

			tc := map[string]interface{}{
				"index": idx,
				"id":    toolID,
				"type":  "function",
				"function": map[string]interface{}{
					"name":      name,
					"arguments": "",
				},
			}
			writeAnthropicSSEChunk(w, s.buildChunk(nil, []interface{}{tc}))
		}
		// "text" and "thinking" block starts don't need a separate chunk.

	case "content_block_delta":
		delta, _ := data["delta"].(map[string]interface{})
		if delta == nil {
			return
		}
		deltaType, _ := delta["type"].(string)
		blockIndex := jsonFloat64ToInt(data, "index")

		switch deltaType {
		case "text_delta":
			text, _ := delta["text"].(string)
			if text == "" {
				return
			}
			writeAnthropicSSEChunk(w, s.buildChunk(
				map[string]interface{}{"content": text},
				nil,
			))

		case "input_json_delta":
			partialJSON, _ := delta["partial_json"].(string)
			if partialJSON == "" {
				return
			}
			idx, ok := s.toolIndexByBlock[blockIndex]
			if !ok {
				return
			}
			tc := map[string]interface{}{
				"index": idx,
				"function": map[string]interface{}{
					"arguments": partialJSON,
				},
			}
			writeAnthropicSSEChunk(w, s.buildChunk(nil, []interface{}{tc}))

			// "thinking_delta" blocks are skipped.
		}

	case "content_block_stop":
		// No output needed.

	case "message_delta":
		delta, _ := data["delta"].(map[string]interface{})
		stopReason, _ := delta["stop_reason"].(string)
		usageMap, _ := data["usage"].(map[string]interface{})

		finishReason := mapStopReason(stopReason)

		chunk := s.buildChunkRaw(finishReason)
		if usageMap != nil {
			outputTokens := jsonFloat64ToInt(usageMap, "output_tokens")
			chunk["usage"] = map[string]interface{}{
				"prompt_tokens":     s.inputTokens,
				"completion_tokens": outputTokens,
				"total_tokens":      s.inputTokens + outputTokens,
			}
		}
		writeAnthropicSSEChunk(w, chunk)

	case "message_stop":
		// [DONE] is emitted by the caller after the loop.
	}
}

// buildChunk creates an OpenAI streaming chunk with delta content.
func (s *anthropicStreamState) buildChunk(delta map[string]interface{}, toolCalls []interface{}) map[string]interface{} {
	if delta == nil {
		delta = make(map[string]interface{})
	}
	if len(toolCalls) > 0 {
		delta[jsonKeyToolCalls] = toolCalls
	}
	id := s.id
	if id != "" && !strings.HasPrefix(id, "chatcmpl-") {
		id = "chatcmpl-" + id
	}
	return map[string]interface{}{
		"id":      id,
		"object":  objectChatCompletionChunk,
		"created": time.Now().Unix(),
		"model":   s.model,
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         delta,
				"finish_reason": nil,
			},
		},
	}
}

// buildChunkRaw creates a final chunk with finish_reason set.
func (s *anthropicStreamState) buildChunkRaw(finishReason string) map[string]interface{} {
	id := s.id
	if id != "" && !strings.HasPrefix(id, "chatcmpl-") {
		id = "chatcmpl-" + id
	}
	return map[string]interface{}{
		"id":      id,
		"object":  objectChatCompletionChunk,
		"created": time.Now().Unix(),
		"model":   s.model,
		"choices": []interface{}{
			map[string]interface{}{
				"index":         0,
				"delta":         map[string]interface{}{},
				"finish_reason": finishReason,
			},
		},
	}
}

// writeAnthropicSSEChunk writes a single SSE data line.
func writeAnthropicSSEChunk(w io.Writer, chunk map[string]interface{}) {
	data, err := json.Marshal(chunk)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
}
