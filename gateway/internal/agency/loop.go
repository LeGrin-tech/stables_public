package agency

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Message represents a conversation message in the agent loop.
type Message struct {
	Role       string      `json:"role"`
	Content    interface{} `json:"content"` // string or []ContentBlock
	ToolCallID string      `json:"tool_call_id,omitempty"`
}

// ToolCall represents a tool invocation requested by the LLM.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// ToolResult is the output from executing a tool.
type ToolResult struct {
	ToolCallID string `json:"tool_call_id"`
	Content    string `json:"content"`
	IsError    bool   `json:"is_error,omitempty"`
}

// StepEvent is emitted during streaming to notify the caller of loop progress.
type StepEvent struct {
	Type      string      `json:"type"` // "tool_call", "tool_result", "thinking", "final_answer", "error", "max_steps"
	Step      int         `json:"step"`
	Data      interface{} `json:"data,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
}

// LLMResponse is the parsed response from an LLM call.
type LLMResponse struct {
	Content   string     `json:"content,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}

// LLMCaller abstracts the LLM call (allows stubbing in tests).
type LLMCaller interface {
	Call(ctx context.Context, messages []Message) (*LLMResponse, error)
}

// ToolExecutor abstracts tool execution (allows stubbing in tests).
type ToolExecutor interface {
	Execute(ctx context.Context, call ToolCall) ToolResult
}

// LoopConfig controls the agent loop behavior.
type LoopConfig struct {
	MaxSteps int
	Timeout  time.Duration
}

// Result is the final output of an agent loop execution.
type Result struct {
	Status        string      `json:"status"` // "completed", "max_steps", "error", "timeout"
	Answer        string      `json:"result,omitempty"`
	StepsExecuted int         `json:"steps_executed"`
	Events        []StepEvent `json:"events,omitempty"`
	Error         string      `json:"error,omitempty"`
}

// Run executes the agent loop: prompt → LLM → tool call → execute → repeat → final answer.
func Run(ctx context.Context, cfg LoopConfig, llm LLMCaller, tools ToolExecutor, systemPrompt string, task string) *Result {
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = 10
	}
	if cfg.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
	}

	conversation := []Message{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: task},
	}

	result := &Result{}

	for step := 0; step < cfg.MaxSteps; step++ {
		// Check timeout
		if err := ctx.Err(); err != nil {
			result.Status = "timeout"
			result.Error = "execution timed out"
			result.StepsExecuted = step
			return result
		}

		resp, err := llm.Call(ctx, conversation)
		if err != nil {
			result.Status = "error"
			result.Error = fmt.Sprintf("llm error at step %d: %v", step, err)
			result.StepsExecuted = step
			result.Events = append(result.Events, StepEvent{
				Type: "error", Step: step, Data: err.Error(), Timestamp: time.Now(),
			})
			return result
		}

		// No tool calls → final answer
		if len(resp.ToolCalls) == 0 {
			result.Status = "completed"
			result.Answer = resp.Content
			result.StepsExecuted = step + 1
			result.Events = append(result.Events, StepEvent{
				Type: "final_answer", Step: step, Data: resp.Content, Timestamp: time.Now(),
			})
			return result
		}

		// Append assistant message with tool calls
		conversation = append(conversation, Message{Role: "assistant", Content: resp.Content})

		// Execute tool calls and append results
		for _, tc := range resp.ToolCalls {
			result.Events = append(result.Events, StepEvent{
				Type: "tool_call", Step: step, Data: tc, Timestamp: time.Now(),
			})

			tr := tools.Execute(ctx, tc)
			result.Events = append(result.Events, StepEvent{
				Type: "tool_result", Step: step, Data: tr, Timestamp: time.Now(),
			})

			conversation = append(conversation, Message{
				Role:       "tool",
				Content:    tr.Content,
				ToolCallID: tr.ToolCallID,
			})
		}
	}

	// Reached max steps without final answer
	result.Status = "max_steps"
	result.Error = fmt.Sprintf("reached max steps (%d) without final answer", cfg.MaxSteps)
	result.StepsExecuted = cfg.MaxSteps
	result.Events = append(result.Events, StepEvent{
		Type: "max_steps", Step: cfg.MaxSteps, Timestamp: time.Now(),
	})
	return result
}
