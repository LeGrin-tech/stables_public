package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ClassifierResult is the expected output from the tiny-model classifier.
type ClassifierResult struct {
	Complexity Complexity `json:"complexity"`
	Reason     string     `json:"reason"`
	ModelHint  string     `json:"model_hint"`
}

// TinyModelClient defines the interface for the router to call an LLM during routing.
type TinyModelClient interface {
	Execute(ctx context.Context, provider string, body []byte) ([]byte, error)
}

// StrategyTinyModelImpl implements the tiny-model intent assessment strategy.
type StrategyTinyModelImpl struct {
	client   TinyModelClient
	provider string
	model    string
}

func NewStrategyTinyModel(client TinyModelClient, provider, model string) *StrategyTinyModelImpl {
	return &StrategyTinyModelImpl{
		client:   client,
		provider: provider,
		model:    model,
	}
}

const classifierSystemPrompt = `You are a request classifier for an LLM router.
Your job is to analyze the user request and categorize its complexity.

Complexity Tiers:
- "simple": Greeting, short question, simple definition, or basic information retrieval.
- "medium": Multi-step instructions, creative writing, or moderate technical questions.
- "complex": Deep technical analysis, code refactoring, complex logic, or long context.
- "reasoning": Requests explicitly asking for step-by-step thinking or extremely high-stakes logic.

Return ONLY a JSON object:
{"complexity": "simple|medium|complex|reasoning", "reason": "brief explanation", "model_hint": "optional suggested model family"}
`

func (s *StrategyTinyModelImpl) Classify(ctx context.Context, userMessage string) (ClassifierResult, error) {
	reqBody, _ := json.Marshal(map[string]interface{}{
		"model": s.model,
		"messages": []map[string]string{
			{"role": "system", "content": classifierSystemPrompt},
			{"role": "user", "content": userMessage},
		},
		"response_format": map[string]string{"type": "json_object"},
	})

	respBody, err := s.client.Execute(ctx, s.provider, reqBody)
	if err != nil {
		return ClassifierResult{}, err
	}

	var openAIResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.Unmarshal(respBody, &openAIResp); err != nil {
		return ClassifierResult{}, err
	}

	if len(openAIResp.Choices) == 0 {
		return ClassifierResult{}, fmt.Errorf("empty response from classifier")
	}

	content := openAIResp.Choices[0].Message.Content
	var result ClassifierResult
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		// Fallback for non-JSON or partial JSON
		if strings.Contains(content, "simple") {
			result.Complexity = ComplexitySimple
		} else if strings.Contains(content, "medium") {
			result.Complexity = ComplexityMedium
		} else if strings.Contains(content, "reasoning") {
			result.Complexity = ComplexityReasoning
		} else {
			result.Complexity = ComplexityComplex
		}
		result.Reason = "parsed from text: " + content
	}

	return result, nil
}
