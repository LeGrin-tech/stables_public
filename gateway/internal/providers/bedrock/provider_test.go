package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	awsbedrock "github.com/aws/aws-sdk-go-v2/service/bedrock"
	bedrocktypes "github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	bedrockruntime "github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	brdocument "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/document"
	brtypes "github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

type stubConverseClient struct {
	converse       func(context.Context, *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error)
	converseStream func(context.Context, *bedrockruntime.ConverseStreamInput) (*bedrockruntime.ConverseStreamOutput, error)
}

func (s *stubConverseClient) Converse(ctx context.Context, params *bedrockruntime.ConverseInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseOutput, error) {
	return s.converse(ctx, params)
}

func (s *stubConverseClient) ConverseStream(ctx context.Context, params *bedrockruntime.ConverseStreamInput, _ ...func(*bedrockruntime.Options)) (*bedrockruntime.ConverseStreamOutput, error) {
	return s.converseStream(ctx, params)
}

type stubModelsClient struct {
	list         func(context.Context, *awsbedrock.ListFoundationModelsInput) (*awsbedrock.ListFoundationModelsOutput, error)
	listProfiles func(context.Context, *awsbedrock.ListInferenceProfilesInput) (*awsbedrock.ListInferenceProfilesOutput, error)
}

func (s *stubModelsClient) ListFoundationModels(ctx context.Context, params *awsbedrock.ListFoundationModelsInput, _ ...func(*awsbedrock.Options)) (*awsbedrock.ListFoundationModelsOutput, error) {
	return s.list(ctx, params)
}

func (s *stubModelsClient) ListInferenceProfiles(ctx context.Context, params *awsbedrock.ListInferenceProfilesInput, _ ...func(*awsbedrock.Options)) (*awsbedrock.ListInferenceProfilesOutput, error) {
	if s.listProfiles == nil {
		return &awsbedrock.ListInferenceProfilesOutput{}, nil
	}
	return s.listProfiles(ctx, params)
}

func TestResolveModelID(t *testing.T) {
	// Claude models now use cross-region inference profile IDs (us.*) because
	// bare model IDs are rejected with "on-demand throughput isn't supported".
	got, err := resolveModelID("claude-opus-4.7")
	if err != nil {
		t.Fatalf("resolveModelID: %v", err)
	}
	if got != "us.anthropic.claude-opus-4-7" {
		t.Fatalf("got %q, want us.anthropic.claude-opus-4-7", got)
	}
}

func TestResolveModelID_ClaudeSonnet(t *testing.T) {
	got, err := resolveModelID("claude-sonnet-4.6")
	if err != nil {
		t.Fatalf("resolveModelID claude-sonnet-4.6: %v", err)
	}
	if got != "us.anthropic.claude-sonnet-4-6" {
		t.Fatalf("got %q, want us.anthropic.claude-sonnet-4-6", got)
	}
}

func TestResolveModelID_ClaudeHaiku(t *testing.T) {
	got, err := resolveModelID("claude-haiku-4.5")
	if err != nil {
		t.Fatalf("resolveModelID claude-haiku-4.5: %v", err)
	}
	if got != "us.anthropic.claude-haiku-4-5-20251001-v1:0" {
		t.Fatalf("got %q, want us.anthropic.claude-haiku-4-5-20251001-v1:0", got)
	}
}

func TestResolveModelID_Nova2Lite(t *testing.T) {
	got, err := resolveModelID("nova-2-lite")
	if err != nil {
		t.Fatalf("resolveModelID nova-2-lite: %v", err)
	}
	if got != "us.amazon.nova-2-lite-v1:0" {
		t.Fatalf("got %q, want us.amazon.nova-2-lite-v1:0", got)
	}
}

func TestResolveModelID_NovaMicro(t *testing.T) {
	got, err := resolveModelID("nova-micro")
	if err != nil {
		t.Fatalf("resolveModelID nova-micro: %v", err)
	}
	if got != "amazon.nova-micro-v1:0" {
		t.Fatalf("got %q, want amazon.nova-micro-v1:0", got)
	}
}

func TestResolveModelID_NovaLite(t *testing.T) {
	got, err := resolveModelID("nova-lite")
	if err != nil {
		t.Fatalf("resolveModelID nova-lite: %v", err)
	}
	if got != "amazon.nova-lite-v1:0" {
		t.Fatalf("got %q, want amazon.nova-lite-v1:0", got)
	}
}

func TestResolveModelID_NovaPro(t *testing.T) {
	got, err := resolveModelID("nova-pro")
	if err != nil {
		t.Fatalf("resolveModelID nova-pro: %v", err)
	}
	if got != "amazon.nova-pro-v1:0" {
		t.Fatalf("got %q, want amazon.nova-pro-v1:0", got)
	}
}

// Nova models do NOT support tool calls via Bedrock Converse API in this slice.
// Explicit rejection is required so callers get a clear error rather than silent failure.
func TestExecute_NovaRejectsTools(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"bedrock/nova-micro","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function"}]}`))
	if err == nil || !strings.Contains(err.Error(), "does not support tool calls") {
		t.Fatalf("expected tool-call rejection, got: %v", err)
	}
}

func TestResolveModelID_BedrockPrefixedNova(t *testing.T) {
	// bedrock/ prefix is stripped before alias lookup
	got, err := resolveModelID("bedrock/nova-micro")
	if err != nil {
		t.Fatalf("resolveModelID bedrock/nova-micro: %v", err)
	}
	if got != "amazon.nova-micro-v1:0" {
		t.Fatalf("got %q, want amazon.nova-micro-v1:0", got)
	}
}

func TestExecute_BuildsOpenAICompatibleResponse(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	p.client = &stubConverseClient{
		converse: func(_ context.Context, input *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			if input.ModelId == nil || *input.ModelId != "us.anthropic.claude-opus-4-7" {
				t.Fatalf("unexpected model id: %#v", input.ModelId)
			}
			if len(input.Messages) != 1 {
				t.Fatalf("messages = %d, want 1", len(input.Messages))
			}
			return &bedrockruntime.ConverseOutput{
				Output: &brtypes.ConverseOutputMemberMessage{Value: brtypes.Message{
					Role: brtypes.ConversationRoleAssistant,
					Content: []brtypes.ContentBlock{
						&brtypes.ContentBlockMemberText{Value: "bedrock-ok"},
					},
				}},
				StopReason: brtypes.StopReasonEndTurn,
				Usage:      &brtypes.TokenUsage{InputTokens: int32Ptr(11), OutputTokens: int32Ptr(7), TotalTokens: int32Ptr(18)},
				Metrics:    &brtypes.ConverseMetrics{},
			}, nil
		},
		converseStream: func(context.Context, *bedrockruntime.ConverseStreamInput) (*bedrockruntime.ConverseStreamOutput, error) {
			return nil, errors.New("unused")
		},
	}
	p.models = &stubModelsClient{list: func(context.Context, *awsbedrock.ListFoundationModelsInput) (*awsbedrock.ListFoundationModelsOutput, error) {
		return &awsbedrock.ListFoundationModelsOutput{}, nil
	}}

	body := []byte(`{"model":"bedrock/claude-opus-4.7","messages":[{"role":"user","content":"hi"}],"max_tokens":32}`)
	resp, err := p.Execute(context.Background(), body)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Provider != "bedrock" {
		t.Fatalf("provider = %q", resp.Provider)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(resp.Body, &decoded); err != nil {
		t.Fatalf("invalid response json: %v", err)
	}
	if decoded["model"] != "us.anthropic.claude-opus-4-7" {
		t.Fatalf("model = %v", decoded["model"])
	}
}

func TestExecute_RejectsTools(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	_, err := p.Execute(context.Background(), []byte(`{"model":"bedrock/claude-opus-4.7","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function"}]}`))
	// Malformed tool (missing function name) must be rejected with a validation error.
	if err == nil || !strings.Contains(err.Error(), "tool function missing name") {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestHealth_DegradedWhenPreferredModelsMissing(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	p.client = &stubConverseClient{}
	p.models = &stubModelsClient{list: func(context.Context, *awsbedrock.ListFoundationModelsInput) (*awsbedrock.ListFoundationModelsOutput, error) {
		return &awsbedrock.ListFoundationModelsOutput{ModelSummaries: []bedrocktypes.FoundationModelSummary{{ModelId: stringPtr("anthropic.claude-opus-4-7")}}}, nil
	}}
	t.Setenv("BEDROCK_AWS_PROFILE", "test")
	status := p.Health(context.Background())
	if status.Status != "degraded" {
		t.Fatalf("status = %q, want degraded", status.Status)
	}
}

func TestResolveInferenceProfileID(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	p.models = &stubModelsClient{
		list: func(context.Context, *awsbedrock.ListFoundationModelsInput) (*awsbedrock.ListFoundationModelsOutput, error) {
			return &awsbedrock.ListFoundationModelsOutput{}, nil
		},
		listProfiles: func(context.Context, *awsbedrock.ListInferenceProfilesInput) (*awsbedrock.ListInferenceProfilesOutput, error) {
			return &awsbedrock.ListInferenceProfilesOutput{InferenceProfileSummaries: []bedrocktypes.InferenceProfileSummary{{InferenceProfileId: stringPtr("us.anthropic.claude-opus-4-7")}}}, nil
		},
	}
	got, err := p.resolveInferenceProfileID(context.Background(), "anthropic.claude-opus-4-7", errors.New("Invocation with on-demand throughput isn't supported. Retry your request with the ID or ARN of an inference profile that contains this model."))
	if err != nil {
		t.Fatalf("resolveInferenceProfileID: %v", err)
	}
	if got != "us.anthropic.claude-opus-4-7" {
		t.Fatalf("got %q", got)
	}
}

func stringPtr(v string) *string { return &v }

// SECTION: Tool-call translation tests (RED phase — these must fail before implementation)

// TestTranslateToolConfig_BasicFunction verifies that a single OpenAI function tool
// is translated into a Bedrock ToolSpecification with the correct name and JSON schema.
func TestTranslateToolConfig_BasicFunction(t *testing.T) {
	toolsJSON := json.RawMessage(`[{"type":"function","function":{"name":"get_weather","description":"Get weather","parameters":{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}}}]`)
	cfg, err := translateToolConfig(toolsJSON, nil)
	if err != nil {
		t.Fatalf("translateToolConfig: %v", err)
	}
	if cfg == nil {
		t.Fatal("expected non-nil ToolConfiguration")
	}
	if len(cfg.Tools) != 1 {
		t.Fatalf("tools len = %d, want 1", len(cfg.Tools))
	}
	spec, ok := cfg.Tools[0].(*brtypes.ToolMemberToolSpec)
	if !ok {
		t.Fatalf("tool[0] is %T, want *brtypes.ToolMemberToolSpec", cfg.Tools[0])
	}
	if spec.Value.Name == nil || *spec.Value.Name != "get_weather" {
		t.Fatalf("tool name = %v, want get_weather", spec.Value.Name)
	}
	if spec.Value.Description == nil || *spec.Value.Description != "Get weather" {
		t.Fatalf("tool description = %v, want 'Get weather'", spec.Value.Description)
	}
}

// TestTranslateToolConfig_MultipleTools verifies multiple tools are all translated.
func TestTranslateToolConfig_MultipleTools(t *testing.T) {
	toolsJSON := json.RawMessage(`[
		{"type":"function","function":{"name":"tool_a","parameters":{"type":"object"}}},
		{"type":"function","function":{"name":"tool_b","parameters":{"type":"object"}}}
	]`)
	cfg, err := translateToolConfig(toolsJSON, nil)
	if err != nil {
		t.Fatalf("translateToolConfig: %v", err)
	}
	if len(cfg.Tools) != 2 {
		t.Fatalf("tools len = %d, want 2", len(cfg.Tools))
	}
}

// TestTranslateToolConfig_EmptyTools verifies that an empty tools array returns nil config.
func TestTranslateToolConfig_EmptyTools(t *testing.T) {
	cfg, err := translateToolConfig(json.RawMessage(`[]`), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg != nil {
		t.Fatalf("expected nil config for empty tools, got %+v", cfg)
	}
}

// TestTranslateToolChoice_Auto verifies "auto" maps to ToolChoiceMemberAuto.
func TestTranslateToolChoice_Auto(t *testing.T) {
	choice, err := translateToolChoice("auto")
	if err != nil {
		t.Fatalf("translateToolChoice auto: %v", err)
	}
	if _, ok := choice.(*brtypes.ToolChoiceMemberAuto); !ok {
		t.Fatalf("got %T, want *brtypes.ToolChoiceMemberAuto", choice)
	}
}

// TestTranslateToolChoice_Required verifies "required" maps to ToolChoiceMemberAny.
func TestTranslateToolChoice_Required(t *testing.T) {
	choice, err := translateToolChoice("required")
	if err != nil {
		t.Fatalf("translateToolChoice required: %v", err)
	}
	if _, ok := choice.(*brtypes.ToolChoiceMemberAny); !ok {
		t.Fatalf("got %T, want *brtypes.ToolChoiceMemberAny", choice)
	}
}

// TestTranslateToolChoice_None verifies "none" is rejected with a clear error (strict policy).
func TestTranslateToolChoice_None(t *testing.T) {
	_, err := translateToolChoice("none")
	if err == nil {
		t.Fatal("expected error for tool_choice=none, got nil")
	}
	if !strings.Contains(err.Error(), "none") {
		t.Fatalf("error should mention 'none', got: %v", err)
	}
}

// TestTranslateToolChoice_SpecificTool verifies {"type":"function","function":{"name":"..."}}
// maps to ToolChoiceMemberTool with the correct name.
func TestTranslateToolChoice_SpecificTool(t *testing.T) {
	choice, err := translateToolChoiceObject(map[string]interface{}{
		"type": "function",
		"function": map[string]interface{}{
			"name": "get_weather",
		},
	})
	if err != nil {
		t.Fatalf("translateToolChoiceObject: %v", err)
	}
	specific, ok := choice.(*brtypes.ToolChoiceMemberTool)
	if !ok {
		t.Fatalf("got %T, want *brtypes.ToolChoiceMemberTool", choice)
	}
	if specific.Value.Name == nil || *specific.Value.Name != "get_weather" {
		t.Fatalf("tool name = %v, want get_weather", specific.Value.Name)
	}
}

// TestBuildConverseInput_WithTools verifies that buildConverseInput populates ToolConfig
// on the ConverseInput when tools are present in the request.
func TestBuildConverseInput_WithTools(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	body := []byte(`{
		"model": "bedrock/claude-sonnet-4.6",
		"messages": [{"role":"user","content":"What is the weather?"}],
		"tools": [{"type":"function","function":{"name":"get_weather","description":"Get weather","parameters":{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}}}],
		"tool_choice": "auto"
	}`)
	_, input, err := p.buildConverseInput(body)
	if err != nil {
		t.Fatalf("buildConverseInput with tools: %v", err)
	}
	if input.ToolConfig == nil {
		t.Fatal("ToolConfig is nil, expected it to be populated")
	}
	if len(input.ToolConfig.Tools) != 1 {
		t.Fatalf("ToolConfig.Tools len = %d, want 1", len(input.ToolConfig.Tools))
	}
	if _, ok := input.ToolConfig.ToolChoice.(*brtypes.ToolChoiceMemberAuto); !ok {
		t.Fatalf("ToolConfig.ToolChoice = %T, want *brtypes.ToolChoiceMemberAuto", input.ToolConfig.ToolChoice)
	}
}

// TestBuildConverseInput_NovaRejectsToolsStrictly verifies Nova Lite still rejects tools.
func TestBuildConverseInput_NovaRejectsToolsStrictly(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	body := []byte(`{
		"model": "bedrock/nova-lite",
		"messages": [{"role":"user","content":"hi"}],
		"tools": [{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}]
	}`)
	_, _, err := p.buildConverseInput(body)
	if err == nil {
		t.Fatal("expected error for Nova Lite with tools, got nil")
	}
	if !strings.Contains(err.Error(), "tool") {
		t.Fatalf("error should mention tools, got: %v", err)
	}
}

// TestExtractToolUseBlocks verifies that a Bedrock ConverseOutput containing a ToolUse
// block is translated into an OpenAI-compatible tool_calls response.
func TestExtractToolUseBlocks(t *testing.T) {
	inputJSON := `{"location":"Paris"}`
	toolUseBlock := &brtypes.ContentBlockMemberToolUse{
		Value: brtypes.ToolUseBlock{
			ToolUseId: stringPtr("call_abc123"),
			Name:      stringPtr("get_weather"),
			Input:     bedrockDocumentFromRaw(t, inputJSON),
		},
	}
	out := &bedrockruntime.ConverseOutput{
		Output: &brtypes.ConverseOutputMemberMessage{Value: brtypes.Message{
			Role:    brtypes.ConversationRoleAssistant,
			Content: []brtypes.ContentBlock{toolUseBlock},
		}},
		StopReason: brtypes.StopReasonToolUse,
		Usage:      &brtypes.TokenUsage{InputTokens: int32Ptr(10), OutputTokens: int32Ptr(5), TotalTokens: int32Ptr(15)},
		Metrics:    &brtypes.ConverseMetrics{},
	}

	body, _, _, err := buildChatCompletionResponse("us.anthropic.claude-sonnet-4-6", out)
	if err != nil {
		t.Fatalf("buildChatCompletionResponse: %v", err)
	}

	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	choices, _ := decoded["choices"].([]interface{})
	if len(choices) == 0 {
		t.Fatal("no choices in response")
	}
	choice := choices[0].(map[string]interface{})
	msg := choice["message"].(map[string]interface{})

	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("finish_reason = %v, want tool_calls", choice["finish_reason"])
	}
	toolCalls, ok := msg["tool_calls"].([]interface{})
	if !ok || len(toolCalls) == 0 {
		t.Fatalf("tool_calls missing or empty: %v", msg["tool_calls"])
	}
	tc := toolCalls[0].(map[string]interface{})
	if tc["id"] != "call_abc123" {
		t.Fatalf("tool_call id = %v, want call_abc123", tc["id"])
	}
	fn := tc["function"].(map[string]interface{})
	if fn["name"] != "get_weather" {
		t.Fatalf("function name = %v, want get_weather", fn["name"])
	}
	if !strings.Contains(fn["arguments"].(string), "Paris") {
		t.Fatalf("arguments = %v, expected to contain Paris", fn["arguments"])
	}
}

// TestConvertMessages_ToolRole verifies that a "tool" role message is converted
// to a Bedrock user message containing a ToolResultBlock.
func TestConvertMessages_ToolRole(t *testing.T) {
	messages := []chatMessage{
		{Role: "user", Content: "What is the weather?"},
		{Role: "assistant", Content: []interface{}{
			map[string]interface{}{
				"type":  "tool_use",
				"id":    "call_abc123",
				"name":  "get_weather",
				"input": map[string]interface{}{"location": "Paris"},
			},
		}},
		{Role: "tool", Content: "Sunny, 22°C", ToolCallID: "call_abc123"},
	}
	msgs, _, err := convertMessages(messages)
	if err != nil {
		t.Fatalf("convertMessages with tool role: %v", err)
	}
	// Expect: user msg, assistant msg with tool_use, user msg with tool_result
	if len(msgs) != 3 {
		t.Fatalf("messages len = %d, want 3", len(msgs))
	}
	// Last message should be a user message containing a ToolResultBlock
	lastMsg := msgs[2]
	if lastMsg.Role != brtypes.ConversationRoleUser {
		t.Fatalf("last message role = %v, want user", lastMsg.Role)
	}
	if len(lastMsg.Content) == 0 {
		t.Fatal("last message has no content blocks")
	}
	if _, ok := lastMsg.Content[0].(*brtypes.ContentBlockMemberToolResult); !ok {
		t.Fatalf("last message content[0] = %T, want *brtypes.ContentBlockMemberToolResult", lastMsg.Content[0])
	}
}

// bedrockDocumentFromRaw is a test helper that creates a document.Interface from raw JSON.
func bedrockDocumentFromRaw(t *testing.T, raw string) brdocument.Interface {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("bedrockDocumentFromRaw: %v", err)
	}
	return brdocument.NewLazyDocument(v)
}

func TestIntegrationBedrockLive(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") != "1" {
		t.Skip("set BEDROCK_LIVE=1 to run live Bedrock test")
	}

	p := New(Config{})
	body := []byte(`{"model":"bedrock/claude-sonnet-4.6","messages":[{"role":"user","content":"Reply with exactly: bedrock-ok"}],"max_tokens":64,"temperature":0}`)
	resp, err := p.Execute(context.Background(), body)
	if err != nil {
		t.Fatalf("live Execute: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(string(resp.Body), "bedrock-ok") {
		t.Fatalf("unexpected live response: %s", string(resp.Body))
	}
}

// TestIntegrationBedrockLiveToolUse validates that Claude-on-Bedrock tool-use
// works end-to-end through the Go provider: OpenAI tool definition → Bedrock
// ConverseInput → response with tool_calls in OpenAI format.
// Run with: BEDROCK_LIVE=1 go test ./gateway/internal/providers/bedrock/... -run TestIntegrationBedrockLiveToolUse -v
func TestIntegrationBedrockLiveToolUse(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") != "1" {
		t.Skip("set BEDROCK_LIVE=1 to run live Bedrock tool-use test")
	}

	p := New(Config{})
	body := []byte(`{
		"model": "bedrock/claude-haiku-4.5",
		"messages": [{"role":"user","content":"Get weather for London. Use the get_weather tool."}],
		"max_tokens": 100,
		"tools": [{
			"type": "function",
			"function": {
				"name": "get_weather",
				"description": "Get current weather for a city",
				"parameters": {
					"type": "object",
					"properties": {"city": {"type": "string"}},
					"required": ["city"]
				}
			}
		}],
		"tool_choice": "auto"
	}`)
	resp, err := p.Execute(context.Background(), body)
	if err != nil {
		t.Fatalf("live tool-use Execute: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var result map[string]interface{}
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	choices, _ := result["choices"].([]interface{})
	if len(choices) == 0 {
		t.Fatalf("no choices in response: %s", string(resp.Body))
	}
	choice := choices[0].(map[string]interface{})
	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("finish_reason = %v, want tool_calls; body=%s", choice["finish_reason"], string(resp.Body))
	}
	msg := choice["message"].(map[string]interface{})
	toolCalls, _ := msg["tool_calls"].([]interface{})
	if len(toolCalls) == 0 {
		t.Fatalf("no tool_calls in response message: %s", string(resp.Body))
	}
	tc := toolCalls[0].(map[string]interface{})
	fn := tc["function"].(map[string]interface{})
	if fn["name"] != "get_weather" {
		t.Errorf("tool name = %v, want get_weather", fn["name"])
	}
}

// TestIntegrationBedrockLiveVision validates that a base64 data-URL image is
// correctly decoded and sent to Bedrock Converse as raw bytes.
// Uses an 8×8 red PNG (75 bytes) — the minimum size Bedrock accepts.
// Run with: BEDROCK_LIVE=1 go test ./gateway/internal/providers/bedrock/... -run TestIntegrationBedrockLiveVision -v
func TestIntegrationBedrockLiveVision(t *testing.T) {
	if os.Getenv("BEDROCK_LIVE") != "1" {
		t.Skip("set BEDROCK_LIVE=1 to run live Bedrock vision test")
	}

	// 8×8 red PNG, base64-encoded (standard encoding with padding).
	// Bedrock rejects 1×1 PNGs; 8×8 is the smallest that passes validation.
	dataURL := "data:image/png;base64," + red8x8PNGBase64

	bodyStr := `{
		"model": "bedrock/claude-haiku-4.5",
		"messages": [{
			"role": "user",
			"content": [
				{"type": "image_url", "image_url": {"url": "` + dataURL + `"}},
				{"type": "text", "text": "What color is this image? One word only."}
			]
		}],
		"max_tokens": 20
	}`

	p := New(Config{})
	resp, err := p.Execute(context.Background(), []byte(bodyStr))
	if err != nil {
		t.Fatalf("live vision Execute: %v", err)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body := strings.ToLower(string(resp.Body))
	if !strings.Contains(body, "red") {
		t.Errorf("expected 'red' in vision response, got: %s", string(resp.Body))
	}
}

// red8x8PNGBase64 is a pre-computed 8×8 red PNG encoded as standard base64.
// Generated with Python: struct/zlib PNG construction, base64.b64encode.
// Bedrock Converse API rejects images smaller than 8×8 pixels.
const red8x8PNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAEklEQVR4nGP4z8CAFWEXHbQSACj/P8Fu7N9hAAAAAElFTkSuQmCC"

// SECTION: Vision / image_url content block tests

func TestConvertMessages_BedrockImageURL(t *testing.T) {
	// OpenAI image_url content part → Bedrock ContentBlockMemberImage (base64 bytes)
	msgs := []chatMessage{
		{
			Role: "user",
			Content: []interface{}{
				map[string]interface{}{
					"type": "text",
					"text": "What is this?",
				},
				map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "data:image/png;base64,iVBORw0KGgo=",
					},
				},
			},
		},
	}
	messages, _, err := convertMessages(msgs)
	if err != nil {
		t.Fatalf("convertMessages: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages len = %d, want 1", len(messages))
	}
	content := messages[0].Content
	if len(content) != 2 {
		t.Fatalf("content blocks len = %d, want 2", len(content))
	}
	// Second block should be an image block
	_, isImage := content[1].(*brtypes.ContentBlockMemberImage)
	if !isImage {
		t.Errorf("second content block type = %T, want *brtypes.ContentBlockMemberImage", content[1])
	}
}

func TestConvertMessages_BedrockImageURLOnly(t *testing.T) {
	// Message with only an image_url (no text)
	msgs := []chatMessage{
		{
			Role: "user",
			Content: []interface{}{
				map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "data:image/jpeg;base64,/9j/4AAQ==",
					},
				},
			},
		},
	}
	messages, _, err := convertMessages(msgs)
	if err != nil {
		t.Fatalf("convertMessages: %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages len = %d, want 1", len(messages))
	}
	content := messages[0].Content
	if len(content) != 1 {
		t.Fatalf("content blocks len = %d, want 1", len(content))
	}
	imgBlock, isImage := content[0].(*brtypes.ContentBlockMemberImage)
	if !isImage {
		t.Fatalf("content block type = %T, want *brtypes.ContentBlockMemberImage", content[0])
	}
	if imgBlock.Value.Format != brtypes.ImageFormatJpeg {
		t.Errorf("format = %v, want jpeg", imgBlock.Value.Format)
	}
}

// SECTION: Regression tests — Bedrock hardening gaps

// TestExecute_NovaRejectsWellFormedToolCall locks in that a fully well-formed
// Nova Lite tool call (with name, description, parameters) is still rejected.
// This is the canonical regression test for Nova Micro/Lite tool-call rejection.
// Note: Nova Pro is NOT tested here — it supports tool calls (P10.78).
func TestExecute_NovaRejectsWellFormedToolCall(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	body := []byte(`{
		"model": "bedrock/nova-lite",
		"messages": [{"role":"user","content":"What is the weather in Paris?"}],
		"tools": [{
			"type": "function",
			"function": {
				"name": "get_weather",
				"description": "Get current weather for a location",
				"parameters": {
					"type": "object",
					"properties": {
						"location": {"type": "string", "description": "City name"}
					},
					"required": ["location"]
				}
			}
		}],
		"tool_choice": "auto"
	}`)
	_, err := p.Execute(context.Background(), body)
	if err == nil {
		t.Fatal("expected rejection for well-formed Nova Lite tool call, got nil error")
	}
	if !strings.Contains(err.Error(), "does not support tool calls") {
		t.Fatalf("error should mention 'does not support tool calls', got: %v", err)
	}
}

// TestExecute_NovaProAcceptsToolCall verifies that Nova Pro tool calls are NOT rejected
// at the parseChatRequest layer (P10.78). The request must reach the Converse stub.
func TestExecute_NovaProAcceptsToolCall(t *testing.T) {
	p := New(Config{Name: "bedrock", Profile: "test", Region: "us-east-1"})
	converseReached := false
	p.client = &stubConverseClient{
		converse: func(_ context.Context, input *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			converseReached = true
			// Verify tool config was forwarded.
			if input.ToolConfig == nil {
				t.Error("expected ToolConfig to be set for Nova Pro tool call")
			}
			return &bedrockruntime.ConverseOutput{
				Output: &brtypes.ConverseOutputMemberMessage{Value: brtypes.Message{
					Role:    brtypes.ConversationRoleAssistant,
					Content: []brtypes.ContentBlock{&brtypes.ContentBlockMemberText{Value: "ok"}},
				}},
				StopReason: brtypes.StopReasonEndTurn,
				Usage:      &brtypes.TokenUsage{InputTokens: int32Ptr(10), OutputTokens: int32Ptr(2), TotalTokens: int32Ptr(12)},
				Metrics:    &brtypes.ConverseMetrics{},
			}, nil
		},
		converseStream: func(context.Context, *bedrockruntime.ConverseStreamInput) (*bedrockruntime.ConverseStreamOutput, error) {
			return nil, errors.New("unused")
		},
	}
	p.models = &stubModelsClient{list: func(context.Context, *awsbedrock.ListFoundationModelsInput) (*awsbedrock.ListFoundationModelsOutput, error) {
		return &awsbedrock.ListFoundationModelsOutput{}, nil
	}}

	body := []byte(`{
		"model": "bedrock/nova-pro",
		"messages": [{"role":"user","content":"What is the weather in Paris?"}],
		"tools": [{
			"type": "function",
			"function": {
				"name": "get_weather",
				"description": "Get current weather for a location",
				"parameters": {
					"type": "object",
					"properties": {
						"location": {"type": "string", "description": "City name"}
					},
					"required": ["location"]
				}
			}
		}],
		"tool_choice": "auto"
	}`)
	_, err := p.Execute(context.Background(), body)
	if err != nil {
		t.Fatalf("Nova Pro tool call should not be rejected, got: %v", err)
	}
	if !converseReached {
		t.Fatal("Converse was not called — Nova Pro tool call was incorrectly blocked before reaching the client")
	}
}

// TestBuildBedrockImageBlock_RejectsPlainURL locks in that a plain HTTP/HTTPS URL
// is rejected by buildBedrockImageBlock. Bedrock Converse API requires raw bytes;
// plain URLs are not fetched. This is the canonical regression test for gap #2.
func TestBuildBedrockImageBlock_RejectsPlainURL(t *testing.T) {
	cases := []string{
		"https://example.com/photo.png",
		"http://cdn.example.com/img.jpg",
		"//example.com/image.webp",
		"example.com/image.png",
	}
	for _, url := range cases {
		t.Run(url, func(t *testing.T) {
			_, err := buildBedrockImageBlock(url)
			if err == nil {
				t.Fatalf("expected rejection for plain URL %q, got nil error", url)
			}
			if !strings.Contains(err.Error(), "only data: URLs are supported") {
				t.Fatalf("error should mention 'only data: URLs are supported', got: %v", err)
			}
		})
	}
}

// TestConvertMessages_RejectsPlainURLImage locks in that convertMessages rejects
// a user message containing an image_url with a plain HTTP URL (not a data URL).
func TestConvertMessages_RejectsPlainURLImage(t *testing.T) {
	msgs := []chatMessage{
		{
			Role: "user",
			Content: []interface{}{
				map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "https://example.com/photo.png",
					},
				},
			},
		},
	}
	_, _, err := convertMessages(msgs)
	if err == nil {
		t.Fatal("expected error for plain-URL image in convertMessages, got nil")
	}
	if !strings.Contains(err.Error(), "only data: URLs are supported") {
		t.Fatalf("error should mention 'only data: URLs are supported', got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// P10.78 — ThrottlingException retry tests
// ---------------------------------------------------------------------------

// TestConverseWithRetry_ThrottleThenSuccess verifies that a single ThrottlingException
// is retried and the second attempt succeeds.
func TestConverseWithRetry_ThrottleThenSuccess(t *testing.T) {
	calls := 0
	p := &Provider{cfg: Config{Name: "bedrock"}}
	p.client = &stubConverseClient{
		converse: func(_ context.Context, _ *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			calls++
			if calls == 1 {
				return nil, &brtypes.ThrottlingException{Message: strPtr("rate exceeded")}
			}
			return &bedrockruntime.ConverseOutput{
				Output: &brtypes.ConverseOutputMemberMessage{Value: brtypes.Message{
					Role:    brtypes.ConversationRoleAssistant,
					Content: []brtypes.ContentBlock{&brtypes.ContentBlockMemberText{Value: "ok"}},
				}},
				StopReason: brtypes.StopReasonEndTurn,
				Usage:      &brtypes.TokenUsage{InputTokens: int32Ptr(1), OutputTokens: int32Ptr(1), TotalTokens: int32Ptr(2)},
				Metrics:    &brtypes.ConverseMetrics{},
			}, nil
		},
	}

	out, err := p.converseWithRetry(context.Background(), &bedrockruntime.ConverseInput{})
	if err != nil {
		t.Fatalf("expected success after retry, got: %v", err)
	}
	if out == nil {
		t.Fatal("expected non-nil output")
	}
	if calls != 2 {
		t.Fatalf("expected 2 calls (1 throttle + 1 success), got %d", calls)
	}
}

// TestConverseWithRetry_ThrottleExhausted verifies that after throttleMaxAttempts
// consecutive ThrottlingExceptions the last error is returned.
func TestConverseWithRetry_ThrottleExhausted(t *testing.T) {
	calls := 0
	p := &Provider{cfg: Config{Name: "bedrock"}}
	p.client = &stubConverseClient{
		converse: func(_ context.Context, _ *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			calls++
			return nil, &brtypes.ThrottlingException{Message: strPtr("rate exceeded")}
		},
	}

	_, err := p.converseWithRetry(context.Background(), &bedrockruntime.ConverseInput{})
	if err == nil {
		t.Fatal("expected error after exhausted retries, got nil")
	}
	var te *brtypes.ThrottlingException
	if !errors.As(err, &te) {
		t.Fatalf("expected ThrottlingException, got: %T %v", err, err)
	}
	if calls != throttleMaxAttempts {
		t.Fatalf("expected %d calls, got %d", throttleMaxAttempts, calls)
	}
}

// TestConverseWithRetry_NonThrottleNoRetry verifies that a non-throttle error
// (e.g. ValidationException) is returned immediately without retry.
func TestConverseWithRetry_NonThrottleNoRetry(t *testing.T) {
	calls := 0
	p := &Provider{cfg: Config{Name: "bedrock"}}
	p.client = &stubConverseClient{
		converse: func(_ context.Context, _ *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			calls++
			return nil, &brtypes.ValidationException{Message: strPtr("bad input")}
		},
	}

	_, err := p.converseWithRetry(context.Background(), &bedrockruntime.ConverseInput{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 call (no retry), got %d", calls)
	}
}

// TestConverseWithRetry_ContextCancelled verifies that a cancelled context stops
// retries immediately even if the error is a ThrottlingException.
func TestConverseWithRetry_ContextCancelled(t *testing.T) {
	calls := 0
	p := &Provider{cfg: Config{Name: "bedrock"}}
	p.client = &stubConverseClient{
		converse: func(_ context.Context, _ *bedrockruntime.ConverseInput) (*bedrockruntime.ConverseOutput, error) {
			calls++
			return nil, &brtypes.ThrottlingException{Message: strPtr("rate exceeded")}
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	_, err := p.converseWithRetry(ctx, &bedrockruntime.ConverseInput{})
	if err == nil {
		t.Fatal("expected error for cancelled context, got nil")
	}
	// Should have made exactly 1 attempt then stopped on context check.
	if calls > 1 {
		t.Fatalf("expected at most 1 call with cancelled context, got %d", calls)
	}
}

// TestIsThrottlingError verifies the helper correctly identifies ThrottlingException
// and rejects other error types.
func TestIsThrottlingError(t *testing.T) {
	if !isThrottlingError(&brtypes.ThrottlingException{Message: strPtr("x")}) {
		t.Error("expected true for ThrottlingException")
	}
	if isThrottlingError(&brtypes.ValidationException{Message: strPtr("x")}) {
		t.Error("expected false for ValidationException")
	}
	if isThrottlingError(errors.New("generic error")) {
		t.Error("expected false for generic error")
	}
}

func strPtr(s string) *string { return &s }
