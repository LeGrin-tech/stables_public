package agency

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// stubLLM returns predetermined responses in sequence.
type stubLLM struct {
	responses []*LLMResponse
	errors    []error
	callIdx   int
}

func (s *stubLLM) Call(ctx context.Context, msgs []Message) (*LLMResponse, error) {
	idx := s.callIdx
	s.callIdx++
	if idx < len(s.errors) && s.errors[idx] != nil {
		return nil, s.errors[idx]
	}
	if idx < len(s.responses) {
		return s.responses[idx], nil
	}
	return &LLMResponse{Content: "fallback"}, nil
}

// stubTools records calls and returns a fixed result.
type stubTools struct {
	calls   []ToolCall
	results map[string]string
}

func (s *stubTools) Execute(ctx context.Context, call ToolCall) ToolResult {
	s.calls = append(s.calls, call)
	content := "tool result"
	if r, ok := s.results[call.Name]; ok {
		content = r
	}
	return ToolResult{ToolCallID: call.ID, Content: content}
}

// Test 1: LLM returns final answer immediately (single step)
func TestAgentLoop_SingleStep(t *testing.T) {
	llm := &stubLLM{responses: []*LLMResponse{
		{Content: "The answer is 42"},
	}}
	tools := &stubTools{}

	r := Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "You are helpful.", "What is 42?")

	if r.Status != "completed" {
		t.Errorf("expected completed, got %s", r.Status)
	}
	if r.Answer != "The answer is 42" {
		t.Errorf("expected 'The answer is 42', got %q", r.Answer)
	}
	if r.StepsExecuted != 1 {
		t.Errorf("expected 1 step, got %d", r.StepsExecuted)
	}
	if len(tools.calls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(tools.calls))
	}
}

// Test 2: tool call → result → LLM continues
func TestAgentLoop_ToolCallAndContinue(t *testing.T) {
	llm := &stubLLM{responses: []*LLMResponse{
		{ToolCalls: []ToolCall{{ID: "t1", Name: "lookup", Input: json.RawMessage(`{"id":"42"}`)}}},
		{Content: "Item 42 is a towel"},
	}}
	tools := &stubTools{results: map[string]string{"lookup": "towel"}}

	r := Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "sys", "find item 42")

	if r.Status != "completed" {
		t.Errorf("expected completed, got %s", r.Status)
	}
	if r.StepsExecuted != 2 {
		t.Errorf("expected 2 steps, got %d", r.StepsExecuted)
	}
	if len(tools.calls) != 1 {
		t.Fatalf("expected 1 tool call, got %d", len(tools.calls))
	}
	if tools.calls[0].Name != "lookup" {
		t.Errorf("expected tool 'lookup', got %q", tools.calls[0].Name)
	}
}

// Test 3: multiple tool calls in one response
func TestAgentLoop_MultipleToolCalls(t *testing.T) {
	llm := &stubLLM{responses: []*LLMResponse{
		{ToolCalls: []ToolCall{
			{ID: "t1", Name: "search", Input: json.RawMessage(`{"q":"a"}`)},
			{ID: "t2", Name: "lookup", Input: json.RawMessage(`{"id":"1"}`)},
		}},
		{Content: "done"},
	}}
	tools := &stubTools{results: map[string]string{"search": "found", "lookup": "item"}}

	r := Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "sys", "task")

	if r.Status != "completed" {
		t.Errorf("expected completed, got %s", r.Status)
	}
	if len(tools.calls) != 2 {
		t.Errorf("expected 2 tool calls, got %d", len(tools.calls))
	}
}

// Test 4: stops at max_steps
func TestAgentLoop_MaxStepsLimit(t *testing.T) {
	// LLM always returns tool calls, never a final answer
	llm := &stubLLM{responses: []*LLMResponse{
		{ToolCalls: []ToolCall{{ID: "t1", Name: "loop", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []ToolCall{{ID: "t2", Name: "loop", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []ToolCall{{ID: "t3", Name: "loop", Input: json.RawMessage(`{}`)}}},
	}}
	tools := &stubTools{}

	r := Run(context.Background(), LoopConfig{MaxSteps: 2}, llm, tools, "sys", "task")

	if r.Status != "max_steps" {
		t.Errorf("expected max_steps, got %s", r.Status)
	}
	if r.StepsExecuted != 2 {
		t.Errorf("expected 2 steps, got %d", r.StepsExecuted)
	}
}

// Test 5: respects timeout
func TestAgentLoop_Timeout(t *testing.T) {
	// LLM blocks forever
	llm := &stubLLM{responses: []*LLMResponse{}}
	llm.errors = []error{nil}
	slowLLM := &blockingLLM{}
	tools := &stubTools{}

	ctx := context.Background()
	r := Run(ctx, LoopConfig{MaxSteps: 10, Timeout: 10 * time.Millisecond}, slowLLM, tools, "sys", "task")

	if r.Status != "timeout" && r.Status != "error" {
		t.Errorf("expected timeout or error, got %s", r.Status)
	}
}

type blockingLLM struct{}

func (b *blockingLLM) Call(ctx context.Context, msgs []Message) (*LLMResponse, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(10 * time.Second):
		return &LLMResponse{Content: "should not reach"}, nil
	}
}

// Test 6: conversation grows correctly
func TestAgentLoop_ConversationGrows(t *testing.T) {
	var callMsgs []int
	llm := &countingLLM{
		responses: []*LLMResponse{
			{ToolCalls: []ToolCall{{ID: "t1", Name: "x", Input: json.RawMessage(`{}`)}}},
			{Content: "done"},
		},
		msgCounts: &callMsgs,
	}
	tools := &stubTools{}

	Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "sys", "task")

	// First call: system + user = 2 messages
	// Second call: system + user + assistant + tool_result = 4 messages
	if len(callMsgs) != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", len(callMsgs))
	}
	if callMsgs[0] != 2 {
		t.Errorf("first call: expected 2 messages, got %d", callMsgs[0])
	}
	if callMsgs[1] != 4 {
		t.Errorf("second call: expected 4 messages, got %d", callMsgs[1])
	}
}

type countingLLM struct {
	responses []*LLMResponse
	msgCounts *[]int
	callIdx   int
}

func (c *countingLLM) Call(ctx context.Context, msgs []Message) (*LLMResponse, error) {
	*c.msgCounts = append(*c.msgCounts, len(msgs))
	idx := c.callIdx
	c.callIdx++
	if idx < len(c.responses) {
		return c.responses[idx], nil
	}
	return &LLMResponse{Content: "fallback"}, nil
}

// Test 7: LLM error mid-loop
func TestAgentLoop_LLMError(t *testing.T) {
	llm := &stubLLM{
		responses: []*LLMResponse{
			{ToolCalls: []ToolCall{{ID: "t1", Name: "x", Input: json.RawMessage(`{}`)}}},
		},
		errors: []error{nil, errors.New("rate limited")},
	}
	tools := &stubTools{}

	r := Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "sys", "task")

	if r.Status != "error" {
		t.Errorf("expected error, got %s", r.Status)
	}
	if r.StepsExecuted != 1 {
		t.Errorf("expected 1 step executed before error, got %d", r.StepsExecuted)
	}
}

// Test 8: events emitted correctly
func TestAgentLoop_EventsEmitted(t *testing.T) {
	llm := &stubLLM{responses: []*LLMResponse{
		{ToolCalls: []ToolCall{{ID: "t1", Name: "calc", Input: json.RawMessage(`{"x":1}`)}}},
		{Content: "result is 1"},
	}}
	tools := &stubTools{results: map[string]string{"calc": "1"}}

	r := Run(context.Background(), LoopConfig{MaxSteps: 5}, llm, tools, "sys", "task")

	// Expect: tool_call, tool_result, final_answer = 3 events
	if len(r.Events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(r.Events))
	}
	if r.Events[0].Type != "tool_call" {
		t.Errorf("event[0]: expected tool_call, got %s", r.Events[0].Type)
	}
	if r.Events[1].Type != "tool_result" {
		t.Errorf("event[1]: expected tool_result, got %s", r.Events[1].Type)
	}
	if r.Events[2].Type != "final_answer" {
		t.Errorf("event[2]: expected final_answer, got %s", r.Events[2].Type)
	}
}
