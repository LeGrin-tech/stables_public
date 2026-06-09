package routing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type recordingTinyClient struct {
	provider string
	body     []byte
	resp     []byte
	err      error
}

func (r *recordingTinyClient) Execute(_ context.Context, provider string, body []byte) ([]byte, error) {
	r.provider = provider
	r.body = body
	return r.resp, r.err
}

func TestStrategyTinyModel_ClassifyJSONResponse(t *testing.T) {
	client := &recordingTinyClient{resp: []byte(`{"choices":[{"message":{"content":"{\"complexity\":\"medium\",\"reason\":\"needs steps\",\"model_hint\":\"fast\"}"}}]}`)}
	strategy := NewStrategyTinyModel(client, "router-mini", "gpt-5-nano")

	result, err := strategy.Classify(context.Background(), "write a short plan")
	if err != nil {
		t.Fatalf("Classify returned error: %v", err)
	}

	if result.Complexity != ComplexityMedium {
		t.Fatalf("Complexity = %q, want %q", result.Complexity, ComplexityMedium)
	}
	if result.Reason != "needs steps" || result.ModelHint != "fast" {
		t.Fatalf("result = %+v, want reason and model hint from classifier", result)
	}
	if client.provider != "router-mini" {
		t.Fatalf("provider = %q, want router-mini", client.provider)
	}
	assertTinyRequest(t, client.body, "gpt-5-nano", "write a short plan")
}

func TestStrategyTinyModel_ClassifyReturnsClientError(t *testing.T) {
	wantErr := errors.New("classifier unavailable")
	strategy := NewStrategyTinyModel(&recordingTinyClient{err: wantErr}, "router-mini", "gpt-5-nano")

	_, err := strategy.Classify(context.Background(), "hello")
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
}

func TestStrategyTinyModel_ClassifyRejectsInvalidEnvelope(t *testing.T) {
	strategy := NewStrategyTinyModel(&recordingTinyClient{resp: []byte(`not-json`)}, "router-mini", "gpt-5-nano")

	_, err := strategy.Classify(context.Background(), "hello")
	if err == nil {
		t.Fatal("expected invalid JSON envelope error")
	}
}

func TestStrategyTinyModel_ClassifyRejectsEmptyChoices(t *testing.T) {
	strategy := NewStrategyTinyModel(&recordingTinyClient{resp: []byte(`{"choices":[]}`)}, "router-mini", "gpt-5-nano")

	_, err := strategy.Classify(context.Background(), "hello")
	if err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("err = %v, want empty response error", err)
	}
}

func TestStrategyTinyModel_ClassifyFallsBackFromTextContent(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    Complexity
	}{
		{name: "simple", content: "this is simple", want: ComplexitySimple},
		{name: "medium", content: "medium effort", want: ComplexityMedium},
		{name: "reasoning", content: "requires reasoning", want: ComplexityReasoning},
		{name: "default_complex", content: "needs architecture", want: ComplexityComplex},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			strategy := NewStrategyTinyModel(&recordingTinyClient{resp: tinyEnvelope(tt.content)}, "router-mini", "gpt-5-nano")

			result, err := strategy.Classify(context.Background(), "classify me")
			if err != nil {
				t.Fatalf("Classify returned error: %v", err)
			}
			if result.Complexity != tt.want {
				t.Fatalf("Complexity = %q, want %q", result.Complexity, tt.want)
			}
			if !strings.Contains(result.Reason, tt.content) {
				t.Fatalf("Reason = %q, want parsed text reason", result.Reason)
			}
		})
	}
}

func tinyEnvelope(content string) []byte {
	body, _ := json.Marshal(map[string]interface{}{
		"choices": []map[string]interface{}{{
			"message": map[string]string{"content": content},
		}},
	})
	return body
}

func assertTinyRequest(t *testing.T, body []byte, wantModel, wantUser string) {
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
	if len(req.Messages) != 2 || req.Messages[1]["content"] != wantUser {
		t.Fatalf("messages = %+v, want classifier system plus user message", req.Messages)
	}
	if req.ResponseFormat["type"] != "json_object" {
		t.Fatalf("response_format = %+v, want json_object", req.ResponseFormat)
	}
}
