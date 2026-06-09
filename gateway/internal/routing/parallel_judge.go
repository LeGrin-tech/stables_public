package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// ParallelJudgeClient defines the interface for executing multiple calls in parallel.
type ParallelJudgeClient interface {
	Execute(ctx context.Context, provider string, body []byte) ([]byte, error)
}

type StrategyParallelJudgeImpl struct {
	client ParallelJudgeClient
}

func NewStrategyParallelJudge(client ParallelJudgeClient) *StrategyParallelJudgeImpl {
	return &StrategyParallelJudgeImpl{client: client}
}

type JudgeResult struct {
	WinnerIndex    int    `json:"winner_index"`
	Reason         string `json:"reason"`
	BetterResponse string `json:"better_response"`
}

const judgeSystemPrompt = `You are a judge evaluating two LLM responses to the same prompt.
Select the better response based on accuracy, completeness, and tone.

Return ONLY a JSON object:
{"winner_index": 0|1, "reason": "brief explanation", "better_response": "the full text of the winning response"}
`

func (s *StrategyParallelJudgeImpl) Judge(ctx context.Context, originalPrompt string, resp0, resp1 string, judgeProvider, judgeModel string) (JudgeResult, error) {
	prompt := fmt.Sprintf("Original Prompt: %s\n\nResponse 0: %s\n\nResponse 1: %s", originalPrompt, resp0, resp1)

	reqBody, _ := json.Marshal(map[string]interface{}{
		"model": judgeModel,
		"messages": []map[string]string{
			{"role": "system", "content": judgeSystemPrompt},
			{"role": "user", "content": prompt},
		},
		"response_format": map[string]string{"type": "json_object"},
	})

	respBody, err := s.client.Execute(ctx, judgeProvider, reqBody)
	if err != nil {
		return JudgeResult{}, err
	}

	var openAIResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &openAIResp); err != nil {
		return JudgeResult{}, err
	}
	if len(openAIResp.Choices) == 0 {
		return JudgeResult{}, fmt.Errorf("empty response from judge")
	}

	var result JudgeResult
	if err := json.Unmarshal([]byte(openAIResp.Choices[0].Message.Content), &result); err != nil {
		return JudgeResult{}, err
	}

	return result, nil
}

// ExecuteParallel runs two provider attempts in parallel.
func (s *StrategyParallelJudgeImpl) ExecuteParallel(ctx context.Context, p1, p2 ProviderEntry, body []byte) ([][]byte, []error) {
	results := make([][]byte, 2)
	errors := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)

	run := func(idx int, p ProviderEntry) {
		defer wg.Done()
		res, err := s.client.Execute(ctx, p.Name, body)
		results[idx] = res
		errors[idx] = err
	}

	go run(0, p1)
	go run(1, p2)

	wg.Wait()
	return results, errors
}
