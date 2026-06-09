package trace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
)

// Enabled returns true if semantic trace is active (SEMANTIC_TRACE_ENABLED=true).
func Enabled() bool {
	return os.Getenv("SEMANTIC_TRACE_ENABLED") == "true"
}

// PromptShape summarizes the structure of a chat messages array.
type PromptShape struct {
	MessageCount  int            `json:"message_count"`
	RoleCounts    map[string]int `json:"role_counts"`
	TextCharCount int            `json:"text_char_count"`
	ToolCallCount int            `json:"tool_call_count"`
	HasSystem     bool           `json:"has_system"`
	LastUserHash  string         `json:"last_user_hash,omitempty"`
}

// BuildPromptShape analyzes raw request body and extracts prompt shape.
func BuildPromptShape(body []byte) *PromptShape {
	var req struct {
		Messages []struct {
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
			ToolCalls []interface{}   `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) == 0 {
		return nil
	}

	shape := &PromptShape{
		MessageCount: len(req.Messages),
		RoleCounts:   make(map[string]int),
	}

	var lastUserContent string
	for _, m := range req.Messages {
		role := m.Role
		if role == "" {
			role = "unknown"
		}
		shape.RoleCounts[role]++

		text := extractText(m.Content)
		shape.TextCharCount += len(text)
		shape.ToolCallCount += len(m.ToolCalls)

		if role == "system" {
			shape.HasSystem = true
		}
		if role == "user" {
			lastUserContent = text
		}
	}

	if lastUserContent != "" {
		h := sha256.Sum256([]byte(lastUserContent))
		shape.LastUserHash = fmt.Sprintf("%x", h[:8])
	}

	return shape
}

// extractText extracts text content from a message content field.
// Content can be a string or an array of content parts.
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}

	// Try string first
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}

	// Try array of parts
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var result string
		for _, p := range parts {
			if p.Type == "text" {
				result += p.Text
			}
		}
		return result
	}

	return ""
}

// Event is a semantic trace event for persistence.
type Event struct {
	TraceID   string `json:"trace_id"`
	RunID     string `json:"run_id,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	TurnID    string `json:"turn_id,omitempty"`
	EventSeq  int    `json:"event_seq"`
	EventType string `json:"event_type"`
	Arm       string `json:"arm,omitempty"`
	ClientID  string `json:"client_id,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	AgentRole string `json:"agent_role,omitempty"`
	Payload   string `json:"payload_json,omitempty"`
}
