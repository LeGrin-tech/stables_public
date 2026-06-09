package routing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type recordingJudgeClient struct {
	mu        sync.Mutex
	providers []string
	bodies    [][]byte
	responses map[string][]byte
	errors    map[string]error
}

func (r *recordingJudgeClient) Execute(_ context.Context, provider string, body []byte) ([]byte, error) {
	r.mu.Lock()
	r.providers = append(r.providers, provider)
	r.bodies = append(r.bodies, append([]byte(nil), body...))
	resp := r.responses[provider]
	err := r.errors[provider]
	r.mu.Unlock()
	return resp, err
}

func TestStrategyParallelJudge_JudgeParsesWinner(t *testing.T) {
	client := &recordingJudgeClient{
		responses: map[string][]byte{"judge": judgeEnvelope(`{"winner_index":1,"reason":"more complete","better_response":"answer one"}`)},
		errors:    map[string]error{},
	}
	strategy := NewStrategyParallelJudge(client)

	result, err := strategy.Judge(context.Background(), "prompt", "answer zero", "answer one", "judge", "gpt-judge")
	if err != nil {
		t.Fatalf("Judge returned error: %v", err)
	}

	if result.WinnerIndex != 1 || result.Reason != "more complete" || result.BetterResponse != "answer one" {
		t.Fatalf("result = %+v, want winning response details", result)
	}
	if got := client.providers[0]; got != "judge" {
		t.Fatalf("provider = %q, want judge", got)
	}
	assertJudgeRequest(t, client.bodies[0], "gpt-judge", "prompt", "answer zero", "answer one")
}

func TestStrategyParallelJudge_JudgeReturnsClientError(t *testing.T) {
	wantErr := errors.New("judge unavailable")
	strategy := NewStrategyParallelJudge(&recordingJudgeClient{responses: map[string][]byte{}, errors: map[string]error{"judge": wantErr}})

	_, err := strategy.Judge(context.Background(), "prompt", "a", "b", "judge", "gpt-judge")
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}

func TestStrategyParallelJudge_JudgeRejectsInvalidEnvelope(t *testing.T) {
	strategy := NewStrategyParallelJudge(&recordingJudgeClient{responses: map[string][]byte{"judge": []byte(`not-json`)}, errors: map[string]error{}})

	_, err := strategy.Judge(context.Background(), "prompt", "a", "b", "judge", "gpt-judge")
	if err == nil {
		t.Fatal("expected invalid JSON envelope error")
	}
}

func TestStrategyParallelJudge_JudgeRejectsEmptyChoices(t *testing.T) {
	strategy := NewStrategyParallelJudge(&recordingJudgeClient{responses: map[string][]byte{"judge": []byte(`{"choices":[]}`)}, errors: map[string]error{}})

	_, err := strategy.Judge(context.Background(), "prompt", "a", "b", "judge", "gpt-judge")
	if err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("err = %v, want empty response error", err)
	}
}

func TestStrategyParallelJudge_JudgeRejectsInvalidDecisionJSON(t *testing.T) {
	strategy := NewStrategyParallelJudge(&recordingJudgeClient{responses: map[string][]byte{"judge": judgeEnvelope(`not-json`)}, errors: map[string]error{}})

	_, err := strategy.Judge(context.Background(), "prompt", "a", "b", "judge", "gpt-judge")
	if err == nil {
		t.Fatal("expected invalid judge decision JSON error")
	}
}

func TestStrategyParallelJudge_ExecuteParallelPreservesOrder(t *testing.T) {
	client := &recordingJudgeClient{
		responses: map[string][]byte{"first": []byte("first-response"), "second": []byte("second-response")},
		errors:    map[string]error{},
	}
	strategy := NewStrategyParallelJudge(client)

	results, errs := strategy.ExecuteParallel(context.Background(), ProviderEntry{Name: "first"}, ProviderEntry{Name: "second"}, []byte(`{"messages":[]}`))

	if string(results[0]) != "first-response" || string(results[1]) != "second-response" {
		t.Fatalf("results = %q/%q, want provider-indexed responses", results[0], results[1])
	}
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("errs = %+v, want no errors", errs)
	}
	assertProvidersCalled(t, client.providers, "first", "second")
}

func TestStrategyParallelJudge_ExecuteParallelPreservesErrors(t *testing.T) {
	secondErr := errors.New("second failed")
	client := &recordingJudgeClient{
		responses: map[string][]byte{"first": []byte("ok")},
		errors:    map[string]error{"second": secondErr},
	}
	strategy := NewStrategyParallelJudge(client)

	results, errs := strategy.ExecuteParallel(context.Background(), ProviderEntry{Name: "first"}, ProviderEntry{Name: "second"}, []byte(`{}`))

	if string(results[0]) != "ok" {
		t.Fatalf("results[0] = %q, want ok", results[0])
	}
	if !errors.Is(errs[1], secondErr) {
		t.Fatalf("errs[1] = %v, want %v", errs[1], secondErr)
	}
}

func judgeEnvelope(content string) []byte {
	body, _ := json.Marshal(map[string]interface{}{
		"choices": []map[string]interface{}{{
			"message": map[string]string{"content": content},
		}},
	})
	return body
}

func assertJudgeRequest(t *testing.T, body []byte, wantModel, wantPrompt, wantResp0, wantResp1 string) {
	t.Helper()
	var req struct {
		Model          string              `json:"model"`
		Messages       []map[string]string `json:"messages"`
		ResponseFormat map[string]string   `json:"response_format"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("request JSON invalid: %v", err)
	}
	if req.Model != wantModel {
		t.Fatalf("model = %q, want %q", req.Model, wantModel)
	}
	if len(req.Messages) != 2 {
		t.Fatalf("messages length = %d, want 2", len(req.Messages))
	}
	userPrompt := req.Messages[1]["content"]
	for _, want := range []string{wantPrompt, wantResp0, wantResp1} {
		if !strings.Contains(userPrompt, want) {
			t.Fatalf("judge prompt %q missing %q", userPrompt, want)
		}
	}
	if req.ResponseFormat["type"] != "json_object" {
		t.Fatalf("response_format = %+v, want json_object", req.ResponseFormat)
	}
}

func assertProvidersCalled(t *testing.T, got []string, wants ...string) {
	t.Helper()
	seen := map[string]bool{}
	for _, provider := range got {
		seen[provider] = true
	}
	for _, want := range wants {
		if !seen[want] {
			t.Fatalf("providers called = %v, missing %q", got, want)
		}
	}
}
