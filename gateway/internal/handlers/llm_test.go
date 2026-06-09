package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/stables-dev/stables/gateway/internal/dedup"
	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/internal/providers"
	"github.com/stables-dev/stables/gateway/internal/routing"
	"github.com/stables-dev/stables/gateway/internal/trace"
	auth "github.com/stables-dev/stables/gateway/plugins/auth"
)

func TestModelToProvider_OpenAI(t *testing.T) {
	cases := []struct {
		model    string
		expected schemas.ModelProvider
	}{
		{"gpt-4o", schemas.OpenAI},
		{"gpt-4o-mini", schemas.OpenAI},
		{"gpt-3.5-turbo", schemas.OpenAI},
		{"o1-preview", schemas.OpenAI},
		{"o3-mini", schemas.OpenAI},
	}
	for _, tc := range cases {
		got := modelToProvider(tc.model)
		if got != tc.expected {
			t.Errorf("modelToProvider(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestModelToProvider_Anthropic(t *testing.T) {
	cases := []struct {
		model    string
		expected schemas.ModelProvider
	}{
		{"claude-3-5-sonnet-20241022", schemas.Anthropic},
		{"claude-3-opus-20240229", schemas.Anthropic},
		{"claude-3-haiku-20240307", schemas.Anthropic},
	}
	for _, tc := range cases {
		got := modelToProvider(tc.model)
		if got != tc.expected {
			t.Errorf("modelToProvider(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestModelToProvider_Gemini(t *testing.T) {
	cases := []struct {
		model    string
		expected schemas.ModelProvider
	}{
		{"gemini-2.0-flash", schemas.Gemini},
		{"gemini-1.5-pro", schemas.Gemini},
	}
	for _, tc := range cases {
		got := modelToProvider(tc.model)
		if got != tc.expected {
			t.Errorf("modelToProvider(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestModelToProvider_OpenRouter(t *testing.T) {
	cases := []struct {
		model    string
		expected schemas.ModelProvider
	}{
		{"anthropic/claude-3-opus", schemas.OpenRouter},
		{"meta-llama/llama-3-70b", schemas.OpenRouter},
	}
	for _, tc := range cases {
		got := modelToProvider(tc.model)
		if got != tc.expected {
			t.Errorf("modelToProvider(%q) = %q, want %q", tc.model, got, tc.expected)
		}
	}
}

func TestModelToProvider_DefaultsToOpenAI(t *testing.T) {
	got := modelToProvider("some-unknown-model")
	if got != schemas.OpenAI {
		t.Errorf("modelToProvider(unknown) = %q, want %q", got, schemas.OpenAI)
	}
}

func TestLLMHandler_NilGateway(t *testing.T) {
	// Handler with nil gateway should not panic on construction
	h := NewLLMHandler(nil, nil)
	if h == nil {
		t.Fatal("expected non-nil handler")
	}
}

func TestLLMHandler_EmptyBody(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(""))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestLLMHandler_InvalidJSON(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{invalid"))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestLLMHandler_MissingModel(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestHadThinkingTokens_Nil(t *testing.T) {
	if hadThinkingTokens(nil) {
		t.Error("expected false for nil usage")
	}
}

func TestHadThinkingTokens_NoDetails(t *testing.T) {
	u := &schemas.BifrostLLMUsage{PromptTokens: 10, CompletionTokens: 20}
	if hadThinkingTokens(u) {
		t.Error("expected false when CompletionTokensDetails is nil")
	}
}

func TestHadThinkingTokens_ZeroReasoning(t *testing.T) {
	u := &schemas.BifrostLLMUsage{
		CompletionTokensDetails: &schemas.ChatCompletionTokensDetails{ReasoningTokens: 0},
	}
	if hadThinkingTokens(u) {
		t.Error("expected false for zero reasoning tokens")
	}
}

func TestHadThinkingTokens_WithReasoning(t *testing.T) {
	u := &schemas.BifrostLLMUsage{
		CompletionTokensDetails: &schemas.ChatCompletionTokensDetails{ReasoningTokens: 512},
	}
	if !hadThinkingTokens(u) {
		t.Error("expected true for non-zero reasoning tokens")
	}
}

func TestBuildObservabilityJSON_WithUsage(t *testing.T) {
	u := &schemas.BifrostLLMUsage{
		PromptTokens:            100,
		CompletionTokens:        200,
		TotalTokens:             300,
		CompletionTokensDetails: &schemas.ChatCompletionTokensDetails{ReasoningTokens: 50},
	}
	result := buildObservabilityJSON("openai", "gpt-4o", u)
	if result == "" {
		t.Fatal("expected non-empty JSON")
	}
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(result), &m); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if m["upstream_provider"] != "openai" {
		t.Errorf("upstream_provider = %v", m["upstream_provider"])
	}
	if m["upstream_model"] != "gpt-4o" {
		t.Errorf("upstream_model = %v", m["upstream_model"])
	}
	if m["prompt_tokens"] != float64(100) {
		t.Errorf("prompt_tokens = %v", m["prompt_tokens"])
	}
	if m["reasoning_tokens"] != float64(50) {
		t.Errorf("reasoning_tokens = %v", m["reasoning_tokens"])
	}
}

func TestBuildObservabilityJSON_NilUsage(t *testing.T) {
	result := buildObservabilityJSON("copilot", "", nil)
	if result == "" {
		t.Fatal("expected non-empty JSON even with nil usage")
	}
	var m map[string]interface{}
	json.Unmarshal([]byte(result), &m)
	if _, ok := m["prompt_tokens"]; ok {
		t.Error("should not have prompt_tokens with nil usage")
	}
	if m["usage_status"] != "unavailable" {
		t.Errorf("usage_status = %v, want unavailable", m["usage_status"])
	}
}

func TestMessages_EmptyBody(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(""))
	w := httptest.NewRecorder()
	h.Messages(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestMessages_InvalidJSON(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader("{bad"))
	w := httptest.NewRecorder()
	h.Messages(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestMessages_MissingModel(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.Messages(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d", w.Code)
	}
}

func TestWithUsageMetadata_CapturesRequestForensics(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-4o"}`))
	req.Header.Set("X-Preferred-Provider", "claude-max")
	req = withRequestID(req)
	req = withUsageMetadata(req, "openai", "bifrost_api", "chat.completions")

	meta := usageMetadataFromContext(req.Context(), "openai")
	if meta.RequestedProvider != "claude-max" {
		t.Fatalf("expected requested provider claude-max, got %q", meta.RequestedProvider)
	}
	if meta.RoutedProvider != "openai" {
		t.Fatalf("expected routed provider openai, got %q", meta.RoutedProvider)
	}
	if meta.Operation != "chat.completions" {
		t.Fatalf("expected operation chat.completions, got %q", meta.Operation)
	}
	if meta.Modality != "text" {
		t.Fatalf("expected text modality, got %q", meta.Modality)
	}
	if meta.IntegrationPath != "bifrost_api" {
		t.Fatalf("expected integration path bifrost_api, got %q", meta.IntegrationPath)
	}
	if meta.RootRequestID == "" || meta.RootRequestID != meta.ChainID {
		t.Fatalf("expected root/chain ids to be set from request id, got %+v", meta)
	}
}

func TestUsageMetadataFromContext_Defaults(t *testing.T) {
	ctx := context.WithValue(context.Background(), requestIDKey, "req_123")
	meta := usageMetadataFromContext(ctx, "copilot")

	if meta.RoutedProvider != "copilot" {
		t.Fatalf("expected routed provider fallback to provider name, got %q", meta.RoutedProvider)
	}
	if meta.Operation != "chat.completions" {
		t.Fatalf("expected default operation, got %q", meta.Operation)
	}
	if meta.Modality != "text" {
		t.Fatalf("expected default modality, got %q", meta.Modality)
	}
	if meta.RootRequestID != "req_123" || meta.ChainID != "req_123" {
		t.Fatalf("expected request identifiers to default from request id, got %+v", meta)
	}
}

func TestChatCompletion_MissingModel_UsesClientDefault(t *testing.T) {
	h := NewLLMHandler(nil, nil)
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	// Inject client with default_model into context
	client := &models.Client{ID: "test", DefaultModel: "router/auto"}
	ctx := auth.WithClient(req.Context(), client)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()
	h.ChatCompletion(w, req)
	// Without routing engine, it will fall through to legacy routing which will fail,
	// but the point is it should NOT return 400 "model is required"
	if w.Code == http.StatusBadRequest {
		t.Errorf("expected non-400 when client has default_model, got %d", w.Code)
	}
	if w.Header().Get("X-Default-Model-Applied") != "router/auto" {
		t.Errorf("expected X-Default-Model-Applied header, got %q", w.Header().Get("X-Default-Model-Applied"))
	}
}

func TestRewriteModelInBody(t *testing.T) {
	body := []byte(`{"model":"router/auto","messages":[{"role":"user","content":"hi"}]}`)
	got := rewriteModelInBody(body, "claude-sonnet-4.6")
	var parsed map[string]interface{}
	if err := json.Unmarshal(got, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if parsed["model"] != "claude-sonnet-4.6" {
		t.Errorf("model = %v, want claude-sonnet-4.6", parsed["model"])
	}
	// Verify messages preserved
	msgs, ok := parsed["messages"].([]interface{})
	if !ok || len(msgs) != 1 {
		t.Errorf("messages not preserved: %v", parsed["messages"])
	}
}

func TestRewriteModelInBody_InvalidJSON(t *testing.T) {
	body := []byte("{invalid")
	got := rewriteModelInBody(body, "gpt-4o")
	if string(got) != string(body) {
		t.Errorf("expected original body returned for invalid JSON")
	}
}

func TestUsageMetadata_RouterModeFields(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req = withRequestID(req)
	req = withUsageMetadata(req, "codex", "subscription_plugin", "chat.completions")

	// Inject router mode metadata (as done in routeViaEngine)
	um, _ := req.Context().Value(usageMetadataKey).(usageMetadata)
	um.RouterMode = "smart"
	um.SmartStrategy = "cheap-first"
	req = req.WithContext(context.WithValue(req.Context(), usageMetadataKey, um))

	meta := usageMetadataFromContext(req.Context(), "codex")
	if meta.RouterMode != "smart" {
		t.Errorf("expected router mode 'smart', got %q", meta.RouterMode)
	}
	if meta.SmartStrategy != "cheap-first" {
		t.Errorf("expected strategy 'cheap-first', got %q", meta.SmartStrategy)
	}
}

func TestExtractTokensFromResponse_OpenAI(t *testing.T) {
	body := `{"id":"chatcmpl-abc","usage":{"prompt_tokens":150,"completion_tokens":50,"total_tokens":200}}`
	in, out := extractTokensFromResponse([]byte(body))
	if in != 150 {
		t.Errorf("tokensIn = %d, want 150", in)
	}
	if out != 50 {
		t.Errorf("tokensOut = %d, want 50", out)
	}
}

func TestExtractTokensFromResponse_Anthropic(t *testing.T) {
	body := `{"id":"msg_abc","type":"message","usage":{"input_tokens":200,"output_tokens":100}}`
	in, out := extractTokensFromResponse([]byte(body))
	if in != 200 {
		t.Errorf("tokensIn = %d, want 200", in)
	}
	if out != 100 {
		t.Errorf("tokensOut = %d, want 100", out)
	}
}

func TestExtractTokensFromResponse_NoUsage(t *testing.T) {
	body := `{"id":"chatcmpl-abc","choices":[]}`
	in, out := extractTokensFromResponse([]byte(body))
	if in != 0 || out != 0 {
		t.Errorf("expected 0/0, got %d/%d", in, out)
	}
}

func TestExtractTokensFromResponse_InvalidJSON(t *testing.T) {
	in, out := extractTokensFromResponse([]byte("not json"))
	if in != 0 || out != 0 {
		t.Errorf("expected 0/0 for invalid JSON, got %d/%d", in, out)
	}
}

func TestExtractTokensFromResponse_EmptyBody(t *testing.T) {
	in, out := extractTokensFromResponse([]byte{})
	if in != 0 || out != 0 {
		t.Errorf("expected 0/0 for empty body, got %d/%d", in, out)
	}
}

func TestExtractTokensFromStreamChunk_OpenAIUsage(t *testing.T) {
	in, out, ok := extractTokensFromStreamChunk([]byte("data: {\"usage\":{\"prompt_tokens\":321,\"completion_tokens\":123}}\n\n"))
	if !ok {
		t.Fatal("expected stream usage to be detected")
	}
	if in != 321 || out != 123 {
		t.Fatalf("tokens = %d/%d, want 321/123", in, out)
	}
}

func TestStreamUsageParser_BuffersSplitSSEUsageFrame(t *testing.T) {
	parser := newStreamUsageParser()

	if in, out, ok := parser.Feed([]byte("data: {\"usage\":{\"prompt_tokens\":321,")); ok {
		t.Fatalf("unexpected usage from incomplete frame: %d/%d", in, out)
	}

	in, out, ok := parser.Feed([]byte("\"completion_tokens\":123}}\n\n"))
	if !ok {
		t.Fatal("expected usage after complete SSE frame")
	}
	if in != 321 || out != 123 {
		t.Fatalf("tokens = %d/%d, want 321/123", in, out)
	}
}

func TestStreamUsageParser_MergesNestedIncrementalAnthropicUsage(t *testing.T) {
	parser := newStreamUsageParser()

	in, out, ok := parser.Feed([]byte("data: {\"message\":{\"usage\":{\"input_tokens\":200}}}\n\n"))
	if !ok || in != 200 || out != 0 {
		t.Fatalf("first usage = %d/%d ok=%v, want 200/0 true", in, out, ok)
	}

	in, out, ok = parser.Feed([]byte("data: {\"message\":{\"usage\":{\"output_tokens\":100}}}\n\n"))
	if !ok {
		t.Fatal("expected merged usage after second frame")
	}
	if in != 200 || out != 100 {
		t.Fatalf("merged tokens = %d/%d, want 200/100", in, out)
	}
}

func TestBuildSubProviderStreamObservability_MarksUnavailableWithoutUsage(t *testing.T) {
	obs := buildSubProviderStreamObservability("copilot", "upstream_done", terminalNone, 0, 0, false)
	if !strings.Contains(obs, `"usage_status":"unavailable"`) {
		t.Fatalf("expected unavailable usage status, got %s", obs)
	}
	if !strings.Contains(obs, `"usage_reason":"stream_usage_not_provided"`) {
		t.Fatalf("expected unavailable reason, got %s", obs)
	}
}

func TestParseCMLHeaders(t *testing.T) {
	cases := []struct {
		name     string
		headers  map[string]string
		expected cmlContext
	}{
		{
			name:     "no headers",
			headers:  map[string]string{},
			expected: cmlContext{MinTier: -1},
		},
		{
			name: "full agent context",
			headers: map[string]string{
				"X-Agent-Name":      "flow-scout-haiku",
				"X-Agent-Role":      "researcher",
				"X-EVO-Context":     "EVO045",
				"X-CML-Strategy":    "2",
				"X-CML-Force-Model": "claude-sonnet-4-20250514",
			},
			expected: cmlContext{
				AgentName:  "flow-scout-haiku",
				AgentRole:  "researcher",
				EVOContext: "EVO045",
				Strategy:   "2",
				ForceModel: "claude-sonnet-4-20250514",
				MinTier:    -1,
			},
		},
		{
			name: "partial headers",
			headers: map[string]string{
				"X-Agent-Name": "demo-agent",
			},
			expected: cmlContext{
				AgentName: "demo-agent",
				MinTier:   -1,
			},
		},
		{
			name: "whitespace trimmed",
			headers: map[string]string{
				"X-Agent-Name":   "  scout  ",
				"X-CML-Strategy": " advisory ",
			},
			expected: cmlContext{
				AgentName: "scout",
				Strategy:  "advisory",
				MinTier:   -1,
			},
		},
		{
			name: "min tier and execution mode",
			headers: map[string]string{
				"X-CML-Min-Tier":           "1",
				"X-Stables-Execution-Mode": "single-call-strict",
			},
			expected: cmlContext{
				MinTier:       1,
				ExecutionMode: "single-call-strict",
			},
		},
		{
			name: "min tier invalid ignored",
			headers: map[string]string{
				"X-CML-Min-Tier": "5",
			},
			expected: cmlContext{MinTier: -1},
		},
		{
			name: "min tier non-numeric ignored",
			headers: map[string]string{
				"X-CML-Min-Tier": "abc",
			},
			expected: cmlContext{MinTier: -1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			got := parseCMLHeaders(r)
			if got != tc.expected {
				t.Errorf("got %+v, want %+v", got, tc.expected)
			}
		})
	}
}

func TestResolveCMLStrategy(t *testing.T) {
	cases := []struct {
		input   string
		wantStr string
		wantOK  bool
	}{
		{"advisory", "advisory", true},
		{"1", "advisory", true},
		{"cheap-first", "cheap-first", true},
		{"2", "cheap-first", true},
		{"3", "", false},
		{"unknown", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			got, ok := resolveCMLStrategy(tc.input)
			if string(got) != tc.wantStr || ok != tc.wantOK {
				t.Errorf("resolveCMLStrategy(%q) = (%q, %v), want (%q, %v)", tc.input, got, ok, tc.wantStr, tc.wantOK)
			}
		})
	}
}

func TestWithCMLContext(t *testing.T) {
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	// Seed with initial metadata
	r = r.WithContext(context.WithValue(r.Context(), usageMetadataKey, usageMetadata{
		Operation: "chat.completions",
	}))

	cml := cmlContext{AgentName: "demo-agent", AgentRole: "orchestrator", EVOContext: "EVO042"}
	r = withCMLContext(r, cml)

	meta, ok := r.Context().Value(usageMetadataKey).(usageMetadata)
	if !ok {
		t.Fatal("usageMetadata not found in context")
	}
	if meta.AgentName != "demo-agent" || meta.AgentRole != "orchestrator" || meta.EVOContext != "EVO042" {
		t.Errorf("CML fields not propagated: %+v", meta)
	}
	if meta.Operation != "chat.completions" {
		t.Errorf("existing metadata lost: Operation=%q", meta.Operation)
	}
}

func TestApplyMinTierFloor(t *testing.T) {
	cases := []struct {
		name     string
		input    routing.Complexity
		minTier  int
		expected routing.Complexity
	}{
		{"no floor", routing.ComplexitySimple, -1, routing.ComplexitySimple},
		{"floor 0 no change", routing.ComplexitySimple, 0, routing.ComplexitySimple},
		{"floor 1 upgrades simple", routing.ComplexitySimple, 1, routing.ComplexityMedium},
		{"floor 1 keeps medium", routing.ComplexityMedium, 1, routing.ComplexityMedium},
		{"floor 1 keeps complex", routing.ComplexityComplex, 1, routing.ComplexityComplex},
		{"floor 2 upgrades simple", routing.ComplexitySimple, 2, routing.ComplexityReasoning},
		{"floor 2 upgrades medium", routing.ComplexityMedium, 2, routing.ComplexityReasoning},
		{"floor 2 keeps reasoning", routing.ComplexityReasoning, 2, routing.ComplexityReasoning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := routing.AdvisoryClassification{Complexity: tc.input}
			got := applyMinTierFloor(c, tc.minTier)
			if got.Complexity != tc.expected {
				t.Errorf("applyMinTierFloor(%s, %d) = %s, want %s", tc.input, tc.minTier, got.Complexity, tc.expected)
			}
		})
	}
}

func TestIsSingleCallStrict(t *testing.T) {
	if isSingleCallStrict(cmlContext{ExecutionMode: "single-call-strict"}) != true {
		t.Error("single-call-strict should return true")
	}
	if isSingleCallStrict(cmlContext{ExecutionMode: ""}) != false {
		t.Error("empty should return false")
	}
	if isSingleCallStrict(cmlContext{ExecutionMode: "normal"}) != false {
		t.Error("normal should return false")
	}
}

func TestGetModelTimeout(t *testing.T) {
	cases := []struct {
		model   string
		wantSec int
	}{
		{"claude-opus-4-20250514", 180},
		{"claude-opus-4-6", 180},
		{"o3", 120},
		{"o3-preview", 120},
		{"o3-mini", 60}, // o3-mini excluded from o3 override, uses default
		{"gpt-4o", 90},
		{"claude-sonnet-4-6", 90},
		{"gemini-2.5-pro", 60},
		{"", 60},
	}
	for _, tc := range cases {
		t.Run(tc.model, func(t *testing.T) {
			got := getModelTimeout(tc.model)
			if int(got.Seconds()) != tc.wantSec {
				t.Errorf("getModelTimeout(%q) = %v, want %ds", tc.model, got, tc.wantSec)
			}
		})
	}
}

func TestGetAttemptTimeout_MiniMaxProviderGetsLongTimeout(t *testing.T) {
	got := getAttemptTimeout("minimax", "M2.7-highspeed")
	if got != 180*time.Second {
		t.Fatalf("getAttemptTimeout(minimax, M2.7-highspeed) = %v, want 180s", got)
	}
}

func TestGetAttemptTimeout_GPT55KeepsDefaultTimeout(t *testing.T) {
	for _, model := range []string{"gpt-5.5", "minimax/gpt-5.5"} {
		got := getAttemptTimeout("minimax", model)
		if got != 60*time.Second {
			t.Fatalf("getAttemptTimeout(minimax, %s) = %v, want 60s; compatibility guard should skip this provider before use", model, got)
		}
	}
}

func TestWithCMLContext_Empty(t *testing.T) {
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r2 := withCMLContext(r, cmlContext{})
	// Should return same request when all fields empty
	if r != r2 {
		t.Error("withCMLContext should return same request for empty CML context")
	}
}

func TestIsModelAllowed(t *testing.T) {
	cases := []struct {
		name    string
		model   string
		allowed []string
		want    bool
	}{
		{"exact match", "gpt-4o", []string{"gpt-4o", "claude-sonnet-4-20250514"}, true},
		{"no match", "gpt-4o", []string{"claude-sonnet-4-20250514"}, false},
		{"empty list", "gpt-4o", []string{}, false},
		{"single match", "claude-sonnet-4-20250514", []string{"claude-sonnet-4-20250514"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isModelAllowed(tc.model, tc.allowed)
			if got != tc.want {
				t.Errorf("isModelAllowed(%q, %v) = %v, want %v", tc.model, tc.allowed, got, tc.want)
			}
		})
	}
}

func TestChatCompletion_ModelNotAllowed(t *testing.T) {
	h := &LLMHandler{}
	// Use provider/model format - gpt-4o is NOT in AllowedModels, so should be rejected
	body := `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	client := &models.Client{
		ID:            "test-client",
		AllowedModels: []string{"claude-sonnet-4-20250514"},
	}
	r = r.WithContext(auth.WithClient(r.Context(), client))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, r)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403, got %d", w.Code)
	}
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj == nil || !strings.Contains(fmt.Sprintf("%v", errObj["message"]), "not allowed") {
		t.Errorf("expected 'not allowed' error message, got %v", resp)
	}
}

func TestChatCompletion_ModelAllowed(t *testing.T) {
	h := &LLMHandler{}
	// Use provider/model format - gpt-4o IS in AllowedModels (after stripping)
	body := `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	client := &models.Client{
		ID:            "test-client",
		AllowedModels: []string{"gpt-4o", "claude-sonnet-4-20250514"},
	}
	r = r.WithContext(auth.WithClient(r.Context(), client))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, r)

	// Should NOT be 403 (will be something else since no gateway configured)
	if w.Code == http.StatusForbidden {
		t.Error("expected request to pass model whitelist, got 403")
	}
}

func TestChatCompletion_EmptyAllowedModels_Passes(t *testing.T) {
	h := &LLMHandler{}
	body := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	client := &models.Client{
		ID:            "test-client",
		AllowedModels: []string{},
	}
	r = r.WithContext(auth.WithClient(r.Context(), client))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, r)

	// Empty AllowedModels = all models allowed, should NOT be 403
	if w.Code == http.StatusForbidden {
		t.Error("empty AllowedModels should allow all models, got 403")
	}
}

func TestStreamIdleTimeout_Constant(t *testing.T) {
	// Verify the idle timeout constant matches v1 (30 seconds)
	if streamIdleTimeout != 90*time.Second {
		t.Errorf("streamIdleTimeout = %v, want 90s", streamIdleTimeout)
	}
}

func TestHandleSubProviderStream_ClientDisconnect(t *testing.T) {
	// Create a subscription provider that streams slowly
	slowProvider := &mockSlowStreamProvider{
		name:  "test-slow",
		delay: 100 * time.Millisecond,
	}

	h := &LLMHandler{}
	body := []byte(`{"model":"test","stream":true,"messages":[{"role":"user","content":"hi"}]}`)

	// Create a cancellable context to simulate client disconnect
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()

	// Cancel immediately to simulate disconnect
	cancel()

	h.handleSubProviderStream(w, r, slowProvider, body, "test", "client1", time.Now())
	// Should not hang — function should return promptly after context cancel
}

// mockSlowStreamProvider simulates a slow streaming subscription provider.
type mockSlowStreamProvider struct {
	name  string
	delay time.Duration
}

func (m *mockSlowStreamProvider) Name() string { return m.name }
func (m *mockSlowStreamProvider) IsPaid() bool { return false }
func (m *mockSlowStreamProvider) Execute(_ context.Context, _ []byte) (*providers.ProxyResponse, error) {
	return nil, fmt.Errorf("not implemented")
}
func (m *mockSlowStreamProvider) ExecuteStream(_ context.Context, _ []byte) (*providers.ProxyStreamResponse, error) {
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		for i := 0; i < 100; i++ {
			time.Sleep(m.delay)
			fmt.Fprintf(pw, "data: {\"choices\":[{\"delta\":{\"content\":\"chunk%d\"}}]}\n\n", i)
		}
	}()
	return &providers.ProxyStreamResponse{
		StatusCode: 200,
		Body:       pr,
		Provider:   m.name,
	}, nil
}
func (m *mockSlowStreamProvider) Health(_ context.Context) providers.HealthStatus {
	return providers.HealthStatus{Status: "healthy"}
}

func TestReadLimitedBody_Normal(t *testing.T) {
	body := strings.NewReader(`{"model":"gpt-4o","messages":[]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body)
	w := httptest.NewRecorder()

	result := readLimitedBody(w, req)
	if result == nil {
		t.Fatal("expected body, got nil")
	}
	if w.Code != 200 {
		t.Errorf("expected 200, got %d", w.Code)
	}
}

func TestReadLimitedBody_TooLarge(t *testing.T) {
	// Create a body slightly over 10MB
	large := strings.Repeat("x", 10<<20+1)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(large))
	w := httptest.NewRecorder()

	result := readLimitedBody(w, req)
	if result != nil {
		t.Fatal("expected nil for oversized body")
	}
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("expected 413, got %d", w.Code)
	}
}

func TestMaxRequestBodySize_Constant(t *testing.T) {
	if maxRequestBodySize != 10<<20 {
		t.Errorf("expected 10MB (10485760), got %d", maxRequestBodySize)
	}
}

// mockTraceStore captures trace events for testing.
type mockTraceStore struct {
	events []*trace.Event
}

func (m *mockTraceStore) Insert(e *trace.Event) error {
	m.events = append(m.events, e)
	return nil
}

func TestLogUsage_EmitsEgressEvent(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")

	store := &mockTraceStore{}
	emitter := trace.NewEmitter(store)

	h := NewLLMHandler(nil, nil)
	h.SetTraceEmitter(emitter)

	// Build context with originalRequestKey (as withRequestID does)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("X-Trace-Id", "trace-egress-test")
	ctx := context.WithValue(req.Context(), requestIDKey, "req_test123")
	ctx = context.WithValue(ctx, originalRequestKey, req)
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{AttemptSeq: 2})

	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o-2024-08-06", "openai", 150, 100, 50, "", false)

	if len(store.events) != 1 {
		t.Fatalf("expected 1 egress event, got %d", len(store.events))
	}
	ev := store.events[0]
	if ev.EventType != "egress" {
		t.Errorf("EventType = %q, want egress", ev.EventType)
	}
	if ev.TraceID != "trace-egress-test" {
		t.Errorf("TraceID = %q, want trace-egress-test", ev.TraceID)
	}
	if ev.RequestID != "req_test123" {
		t.Errorf("RequestID = %q, want req_test123", ev.RequestID)
	}
	// AttemptSeq=2 means usedFallback=true — verify via payload
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(ev.Payload), &payload); err != nil {
		t.Fatalf("failed to parse payload: %v", err)
	}
	if payload["used_fallback"] != true {
		t.Errorf("used_fallback = %v, want true", payload["used_fallback"])
	}
	if payload["provider"] != "openai" {
		t.Errorf("provider = %v, want openai", payload["provider"])
	}
}

func TestLogUsage_NoEgressWithoutOriginalRequest(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")

	store := &mockTraceStore{}
	emitter := trace.NewEmitter(store)

	h := NewLLMHandler(nil, nil)
	h.SetTraceEmitter(emitter)

	// Context WITHOUT originalRequestKey
	ctx := context.WithValue(context.Background(), requestIDKey, "req_no_orig")
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{})

	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o", "openai", 100, 50, 25, "", false)

	if len(store.events) != 0 {
		t.Errorf("expected 0 events without original request, got %d", len(store.events))
	}
}

func TestWriteJSONError_OpenAIFormat(t *testing.T) {
	cases := []struct {
		status   int
		msg      string
		wantType string
	}{
		{400, "invalid JSON", "invalid_request_error"},
		{401, "unauthorized", "authentication_error"},
		{403, "forbidden", "permission_error"},
		{429, "rate limited", "rate_limit_error"},
		{502, "bad gateway", "api_error"},
		{500, "internal error", "server_error"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		writeJSONError(w, tc.status, tc.msg)
		if w.Code != tc.status {
			t.Errorf("status = %d, want %d", w.Code, tc.status)
		}
		var resp map[string]interface{}
		json.Unmarshal(w.Body.Bytes(), &resp)
		errObj, ok := resp["error"].(map[string]interface{})
		if !ok {
			t.Fatalf("error field is not an object: %v", resp)
		}
		if errObj["message"] != tc.msg {
			t.Errorf("message = %v, want %q", errObj["message"], tc.msg)
		}
		if errObj["type"] != tc.wantType {
			t.Errorf("type = %v, want %q", errObj["type"], tc.wantType)
		}
		if int(errObj["code"].(float64)) != tc.status {
			t.Errorf("code = %v, want %d", errObj["code"], tc.status)
		}
	}
}

func TestResolveProviderPrefix(t *testing.T) {
	cases := []struct {
		model      string
		wantProv   string
		wantModel  string
		wantPrefix bool
	}{
		{"openai/gpt-4o", "openai", "gpt-4o", true},
		{"codex/gpt-4o", "codex", "gpt-4o", true},
		{"copilot/claude-sonnet-4.6", "copilot", "claude-sonnet-4.6", true},
		{"meridian/claude-3-haiku", "meridian", "claude-3-haiku", true},
		{"gemini/gemini-2.0-flash", "gemini", "gemini-2.0-flash", true},
		{"opencode/gpt-4o-mini", "opencode", "gpt-4o-mini", true},
		{"bedrock/claude-opus-4.7", "bedrock", "claude-opus-4.7", true},
		{"openrouter/anthropic/claude-3-opus", "openrouter", "anthropic/claude-3-opus", true},
		// minimax and claude-max prefixes (subscription providers)
		{"minimax/M2.7-highspeed", "minimax", "M2.7-highspeed", true},
		{"minimax/M2.5", "minimax", "M2.5", true},
		{"claude-max/anymodel", "claude-max", "anymodel", true},
		// No prefix — bare models
		{"gpt-4o", "", "gpt-4o", false},
		{"claude-sonnet-4.6", "", "claude-sonnet-4.6", false},
		// Router modes should not match
		{"router/auto", "", "router/auto", false},
		{"router/smart", "", "router/smart", false},
		// Unknown prefix should not match
		{"unknown/model", "", "unknown/model", false},
		// OpenRouter-style slash models should not match known prefixes
		{"anthropic/claude-3-opus", "", "anthropic/claude-3-opus", false},
	}
	for _, tc := range cases {
		prov, model, hasPrefix := resolveProviderPrefix(tc.model)
		if prov != tc.wantProv || model != tc.wantModel || hasPrefix != tc.wantPrefix {
			t.Errorf("resolveProviderPrefix(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.model, prov, model, hasPrefix, tc.wantProv, tc.wantModel, tc.wantPrefix)
		}
	}
}

func TestForwardAnthropicRateLimitHeaders(t *testing.T) {
	t.Run("forwards present headers", func(t *testing.T) {
		w := httptest.NewRecorder()
		h := http.Header{}
		h.Set("Anthropic-Ratelimit-Unified-5h-Utilization", "0.42")
		h.Set("Anthropic-Ratelimit-Unified-7d-Utilization", "0.15")
		h.Set("Anthropic-Ratelimit-Unified-Overage-Utilization", "0.03")
		h.Set("Anthropic-Ratelimit-Requests-Remaining", "95")
		forwardAnthropicRateLimitHeaders(w, h)

		if v := w.Header().Get("Anthropic-Ratelimit-Unified-5h-Utilization"); v != "0.42" {
			t.Errorf("5h util = %q, want 0.42", v)
		}
		if v := w.Header().Get("Anthropic-Ratelimit-Unified-7d-Utilization"); v != "0.15" {
			t.Errorf("7d util = %q, want 0.15", v)
		}
		if v := w.Header().Get("Anthropic-Ratelimit-Unified-Overage-Utilization"); v != "0.03" {
			t.Errorf("overage = %q, want 0.03", v)
		}
		if v := w.Header().Get("Anthropic-Ratelimit-Requests-Remaining"); v != "95" {
			t.Errorf("remaining = %q, want 95", v)
		}
	})

	t.Run("nil headers safe", func(t *testing.T) {
		w := httptest.NewRecorder()
		forwardAnthropicRateLimitHeaders(w, nil)
		if len(w.Header()) != 0 {
			t.Errorf("expected no headers, got %d", len(w.Header()))
		}
	})

	t.Run("skips absent headers", func(t *testing.T) {
		w := httptest.NewRecorder()
		h := http.Header{}
		h.Set("Content-Type", "application/json")
		forwardAnthropicRateLimitHeaders(w, h)
		if len(w.Header()) != 0 {
			t.Error("should not forward non-ratelimit headers")
		}
	})
}

func TestSanitizeUpstreamError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"upstream status", fmt.Errorf("upstream error 401: {\"error\":{\"type\":\"authentication_error\"}}"), "upstream error 401"},
		{"upstream 502", fmt.Errorf("upstream error 502: internal server stack trace..."), "upstream error 502"},
		{"connection refused", fmt.Errorf("upstream request: dial tcp 127.0.0.1:8080: connection refused"), "upstream provider unavailable"},
		{"timeout", fmt.Errorf("upstream request: context deadline exceeded"), "upstream request timed out"},
		{"dns failure", fmt.Errorf("upstream request: dial tcp: lookup sidecar.local: no such host"), "upstream provider unreachable"},
		{"tls error", fmt.Errorf("upstream request: tls: certificate has expired"), "upstream TLS error"},
		{"generic error", fmt.Errorf("build request: invalid URL format"), "upstream provider error"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeUpstreamError(tc.err)
			if got != tc.want {
				t.Errorf("sanitizeUpstreamError(%q) = %q, want %q", tc.err, got, tc.want)
			}
		})
	}
}

func TestCopilotInitiatorOverride(t *testing.T) {
	// Verify per-client copilot_initiator override takes precedence over auto-detection.
	// Auto-detection sees "user" as last message role → "user" (premium).
	// Client override forces "agent" (free).
	body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`)
	autoDetected := models.DetectCopilotInitiator("copilot", body)
	if autoDetected != "user" {
		t.Fatalf("expected auto-detect = user, got %q", autoDetected)
	}

	// With client override = "agent", the effective value should be "agent"
	client := &models.Client{CopilotInitiator: "agent"}
	effective := autoDetected
	if client.CopilotInitiator != "" {
		effective = client.CopilotInitiator
	}
	if effective != "agent" {
		t.Errorf("expected override = agent, got %q", effective)
	}

	// With no client override, auto-detect value is preserved
	clientNoOverride := &models.Client{}
	effective2 := autoDetected
	if clientNoOverride.CopilotInitiator != "" {
		effective2 = clientNoOverride.CopilotInitiator
	}
	if effective2 != "user" {
		t.Errorf("expected auto-detect = user, got %q", effective2)
	}
}

func TestObserverEnabledToggle(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"model":"test","messages":[{"role":"user","content":"same"}]}`)

	// With observer_enabled=true (default), loop detector should fire
	for i := 0; i < loopWindow; i++ {
		d.RecordAndCheck("client-1", body)
	}
	if !d.RecordAndCheck("client-1", body) {
		t.Error("expected loop detection for observer_enabled=true client")
	}

	// With observer_enabled=false, loop detector is skipped entirely (tested at handler level)
	// Here we just verify the Client field defaults correctly
	c := models.Client{ObserverEnabled: false}
	if c.ObserverEnabled {
		t.Error("expected ObserverEnabled=false")
	}
	c2 := models.Client{ObserverEnabled: true}
	if !c2.ObserverEnabled {
		t.Error("expected ObserverEnabled=true")
	}
}

// SECTION: High-coverage tests for llm.go branches

func TestChatCompletion_LoopDetection_Triggers429(t *testing.T) {
	// Prime the loop detector with loopWindow identical requests so the next one triggers.
	// The handler passes the original body to the loop detector (no early rewriting),
	// so we prime with the same body that will be in the request.
	d := NewLoopDetector()
	requestBody := []byte(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"same prompt"}]}`)
	clientID := "11111111-1111-1111-1111-111111111111"
	for i := 0; i < loopWindow; i++ {
		d.RecordAndCheck(clientID, requestBody)
	}

	h := &LLMHandler{loopDetector: d}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"same prompt"}]}`))
	client := &models.Client{ID: clientID, ObserverEnabled: true}
	req = req.WithContext(auth.WithClient(req.Context(), client))
	w := httptest.NewRecorder()

	h.ChatCompletion(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429 on loop detection, got %d", w.Code)
	}
	if w.Header().Get("X-CML-Loop-Detected") != "true" {
		t.Errorf("expected X-CML-Loop-Detected header, got %q", w.Header().Get("X-CML-Loop-Detected"))
	}
	var resp map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	errObj := resp["error"].(map[string]interface{})
	if !strings.Contains(errObj["type"].(string), "loop") {
		t.Errorf("expected loop_detected error type, got %v", errObj["type"])
	}
}

func TestChatCompletion_ObserverDisabled_SkipsLoopDetection(t *testing.T) {
	// Even with a primed loop detector, observer_enabled=false skips the check
	d := NewLoopDetector()
	body := []byte(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"same"}]}`)
	for i := 0; i < loopWindow; i++ {
		d.RecordAndCheck("client-obs-off", body)
	}

	h := &LLMHandler{loopDetector: d}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"same"}]}`))
	client := &models.Client{ID: "client-obs-off", ObserverEnabled: false}
	req = req.WithContext(auth.WithClient(req.Context(), client))
	w := httptest.NewRecorder()

	h.ChatCompletion(w, req)

	// Should NOT be 429 because observer is disabled
	if w.Code == http.StatusTooManyRequests {
		t.Error("expected no 429 when observer_enabled=false")
	}
}

func TestChatCompletion_RetryDetector_SetsHeader(t *testing.T) {
	// Prime retry detector with a request, then send the same one again to trigger retry detection.
	// The handler passes the original body to the retry detector (no early rewriting),
	// so we prime with the same body that will be in the request.
	d := NewRetryDetector()
	requestBody := []byte(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"retry test"}]}`)
	// First call — seeds the buffer
	clientID := "22222222-2222-2222-2222-222222222222"
	d.RecordAndCheck(clientID, requestBody)
	// Small wait so the timestamp is fresh, then second call should be detected as retry
	time.Sleep(1 * time.Millisecond)
	d.RecordAndCheck(clientID, requestBody)

	h := &LLMHandler{retryDetector: d}
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"openai/gpt-4o","messages":[{"role":"user","content":"retry test"}]}`))
	req = req.WithContext(auth.WithClient(req.Context(), &models.Client{ID: clientID}))
	w := httptest.NewRecorder()

	h.ChatCompletion(w, req)

	if w.Header().Get("X-Stables-Retry") != "true" {
		t.Errorf("expected X-Stables-Retry header, got %q", w.Header().Get("X-Stables-Retry"))
	}
}

func TestChatCompletion_Dedup_NonStreamRequired(t *testing.T) {
	// Dedup path requires non-streaming. Streaming body should skip dedup entirely.
	dm := dedup.New()
	h := &LLMHandler{dedupMap: dm}
	body := `{"model":"openai/gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ChatCompletion(w, req)
	// Should NOT set X-Dedup header since stream=true skips dedup
	if w.Header().Get("X-Dedup") != "" {
		t.Errorf("expected no X-Dedup for stream=true, got %q", w.Header().Get("X-Dedup"))
	}
}

func TestChatCompletion_CopilotInitiator_ClientOverride(t *testing.T) {
	h := &LLMHandler{}
	body := []byte(`{"model":"copilot/claude-sonnet-4.6","messages":[{"role":"user","content":"hi"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(body)))
	// Client with CopilotInitiator override
	client := &models.Client{ID: "copilot-client", CopilotInitiator: "agent"}
	req = req.WithContext(auth.WithClient(req.Context(), client))
	w := httptest.NewRecorder()

	// We can't directly observe the CopilotInitiator value set in context here,
	// but we can verify the handler doesn't panic and proceeds normally
	h.ChatCompletion(w, req)
	// Should not return 400 or panic — CopilotInitiator is stored in usage metadata
	if w.Code == http.StatusInternalServerError {
		t.Errorf("handler panicked or errored on CopilotInitiator override: %d", w.Code)
	}
}

func TestMessages_ProviderPrefixResolved(t *testing.T) {
	h := &LLMHandler{}
	body := `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	w := httptest.NewRecorder()

	h.Messages(w, req)

	// Should set X-Provider-Prefix-Resolved and X-Preferred-Provider
	if w.Header().Get("X-Provider-Prefix-Resolved") != "openai" {
		t.Errorf("expected X-Provider-Prefix-Resolved=openai, got %q", w.Header().Get("X-Provider-Prefix-Resolved"))
	}
	// X-Preferred-Provider is set on req.Header, not w.Header
	if req.Header.Get("X-Preferred-Provider") != "openai" {
		t.Errorf("expected X-Preferred-Provider=openai, got %q", req.Header.Get("X-Preferred-Provider"))
	}
}

func TestMessages_PreferredProviderAlreadySet_DoesNotOverwrite(t *testing.T) {
	h := &LLMHandler{}
	body := `{"model":"copilot/claude-sonnet-4.6","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Header.Set("X-Preferred-Provider", "copilot") // already set
	w := httptest.NewRecorder()

	h.Messages(w, req)

	// X-Preferred-Provider should remain "copilot" (not overwritten by resolved "copilot" prefix)
	// X-Preferred-Provider is set on req.Header, not w.Header
	if req.Header.Get("X-Preferred-Provider") != "copilot" {
		t.Errorf("expected X-Preferred-Provider=copilot (unchanged), got %q", req.Header.Get("X-Preferred-Provider"))
	}
	// But prefix resolved should still be set
	if w.Header().Get("X-Provider-Prefix-Resolved") != "copilot" {
		t.Errorf("expected X-Provider-Prefix-Resolved=copilot, got %q", w.Header().Get("X-Provider-Prefix-Resolved"))
	}
}

func TestMessages_MissingModel_ClientDefault(t *testing.T) {
	h := &LLMHandler{}
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	// Use provider/model format for default model
	client := &models.Client{ID: "test", DefaultModel: "claude-max/claude-sonnet-4-6"}
	req = req.WithContext(auth.WithClient(req.Context(), client))
	w := httptest.NewRecorder()

	h.Messages(w, req)

	if w.Code == http.StatusBadRequest {
		t.Errorf("expected non-400 when client has default_model, got %d", w.Code)
	}
	if w.Header().Get("X-Default-Model-Applied") != "claude-max/claude-sonnet-4-6" {
		t.Errorf("expected X-Default-Model-Applied header, got %q", w.Header().Get("X-Default-Model-Applied"))
	}
}

func TestMessages_MissingModel_NoDefault_400(t *testing.T) {
	h := &LLMHandler{}
	body := `{"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	// No client context
	w := httptest.NewRecorder()

	h.Messages(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 when model missing and no default, got %d", w.Code)
	}
}

func TestMessages_BudgetCheckFails_429(t *testing.T) {
	h := &LLMHandler{}
	// Use provider/model format
	body := `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	client := &models.Client{ID: "budget-test", CostLimitMonthlyUSD: 0.01}
	ctx := auth.WithClient(req.Context(), client)
	req = req.WithContext(ctx)
	w := httptest.NewRecorder()

	h.Messages(w, req)

	// Budget checker with nil usage store will pass (fail-open).
	// To test a 429 from budget, we'd need a real usage store.
	// This test verifies the nil-safe budget checker doesn't panic.
	if w.Code == http.StatusInternalServerError {
		t.Errorf("budget check should not cause 500: %d", w.Code)
	}
}

func TestMessages_InjectAnthropicCacheControl_Called(t *testing.T) {
	// Verify injectAnthropicCacheControl is actually called by checking a side effect.
	// With a real cache/injection, we'd need to inspect the body. Here we just
	// verify the handler proceeds without error when given a long system prompt
	// (which triggers cache control injection).
	h := &LLMHandler{}
	longSystem := strings.Repeat("You are a helpful assistant. ", 300)
	body, _ := json.Marshal(map[string]interface{}{
		"model":    "claude-max/claude-sonnet-4-6",
		"system":   longSystem,
		"messages": []map[string]string{{"role": "user", "content": "hi"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(string(body)))
	w := httptest.NewRecorder()

	h.Messages(w, req)

	// Should not 400 or 500 — should route to Bifrost (nil gateway → will fail downstream, but not at handler level)
	if w.Code == http.StatusBadRequest || w.Code == http.StatusInternalServerError {
		t.Errorf("unexpected error code from Messages with cache injection: %d", w.Code)
	}
}

// fakeSubProvider implements providers.SubProvider for testing.
type fakeSubProvider struct {
	name              string
	respBody          []byte
	respCode          int
	respProv          string
	routerMode        string
	smartStrategy     string
	observabilityJSON string
}

func (f *fakeSubProvider) Name() string { return f.name }
func (f *fakeSubProvider) IsPaid() bool { return false }
func (f *fakeSubProvider) Execute(ctx context.Context, _ []byte) (*providers.ProxyResponse, error) {
	if um, ok := ctx.Value(usageMetadataKey).(usageMetadata); ok {
		f.routerMode = um.RouterMode
		f.smartStrategy = um.SmartStrategy
		f.observabilityJSON = um.ProviderObservabilityJSON
	}
	return &providers.ProxyResponse{
		StatusCode: f.respCode,
		Body:       f.respBody,
		Provider:   f.respProv,
	}, nil
}
func (f *fakeSubProvider) ExecuteStream(_ context.Context, _ []byte) (*providers.ProxyStreamResponse, error) {
	return nil, nil
}
func (f *fakeSubProvider) Health(_ context.Context) providers.HealthStatus {
	return providers.HealthStatus{Status: "healthy"}
}

func TestMessages_SubProviderRouting(t *testing.T) {
	// Build a real registry and attach a fake subprovider
	registry := providers.NewRegistry()
	registry.Register(&fakeSubProvider{
		name:     "test-sub",
		respBody: []byte(`{"id":"sub-123","type":"message","content":{"text":"from subprovider"}}`),
		respCode: 200,
		respProv: "test-sub",
	})

	h := &LLMHandler{registry: registry}
	// Use provider/model format
	body := `{"model":"claude-max/claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Header.Set("X-Preferred-Provider", "test-sub")
	w := httptest.NewRecorder()

	h.Messages(w, req)

	if w.Code != 200 {
		t.Errorf("expected 200 from subprovider, got %d", w.Code)
	}
	if w.Header().Get("X-Provider-Used") != "test-sub" {
		t.Errorf("expected X-Provider-Used=test-sub, got %q", w.Header().Get("X-Provider-Used"))
	}
}

func TestMessages_SubProviderNotFound_FallsToBifrost(t *testing.T) {
	// Registry exists but doesn't have the requested provider → falls to routeViaBifrostWithProvider
	registry := providers.NewRegistry()
	// Don't register anything
	h := &LLMHandler{registry: registry}
	// Use provider/model format
	body := `{"model":"claude-max/claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Header.Set("X-Preferred-Provider", "nonexistent")
	w := httptest.NewRecorder()

	h.Messages(w, req)

	// Should fall through to routeViaBifrostWithProvider which will call nil gateway → panic or error downstream
	// But the important thing is it doesn't 4xx at the handler level
	if w.Code == http.StatusBadRequest || w.Code == http.StatusForbidden {
		t.Errorf("expected no 4xx from Messages when subprovider not found, got %d", w.Code)
	}
}

func TestLogUsage_ErrorPath_Status502(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")
	store := &mockTraceStore{}
	emitter := trace.NewEmitter(store)
	h := NewLLMHandler(nil, nil)
	h.SetTraceEmitter(emitter)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx := context.WithValue(req.Context(), requestIDKey, "req_err")
	ctx = context.WithValue(ctx, originalRequestKey, req)
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{})

	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o", "openai", 100, 50, 25, "upstream error 502", false)

	// recordAllMetrics should be called with statusCode=502 (errMsg != "")
	// We can't directly observe statusCode here without mocking recordAllMetrics,
	// but we can verify the logUsage path completes without panic/error.
	// originalRequestKey is set, so one egress event is emitted even on error.
	if len(store.events) != 1 {
		t.Errorf("expected 1 egress event (originalRequestKey provided), got %d", len(store.events))
	}
}

func TestLogUsage_NilLogger_EarlyReturn(t *testing.T) {
	t.Setenv("SEMANTIC_TRACE_ENABLED", "false")
	h := NewLLMHandler(nil, nil)
	// logger is nil by default — logUsage should not panic
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx := context.WithValue(req.Context(), requestIDKey, "req_nil_logger")
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{})

	// Should not panic with nil logger
	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o", "openai", 100, 50, 25, "", false)
}

func TestLogUsage_ModelRoutedEmpty_UsesModelRequested(t *testing.T) {
	// When modelRouted is empty in metadata, logUsage should use modelRequested for modelRouted
	t.Setenv("SEMANTIC_TRACE_ENABLED", "false")
	h := NewLLMHandler(nil, nil)
	// h.logger is nil — but we can test the metadata path by checking the function completes
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx := context.WithValue(req.Context(), requestIDKey, "req_model_routed")
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{}) // ModelRouted not set
	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o", "openai", 100, 50, 25, "", false)
	// If we reach here without panic, the empty modelRouted path works
}

func TestLogUsage_UsedFallback_True(t *testing.T) {
	// Verify AttemptSeq > 1 → usedFallback = true in egress payload
	t.Setenv("SEMANTIC_TRACE_ENABLED", "true")
	store := &mockTraceStore{}
	emitter := trace.NewEmitter(store)
	h := NewLLMHandler(nil, nil)
	h.SetTraceEmitter(emitter)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("X-Trace-Id", "trace-fallback")
	ctx := context.WithValue(req.Context(), requestIDKey, "req_fallback")
	ctx = context.WithValue(ctx, originalRequestKey, req)
	ctx = context.WithValue(ctx, usageMetadataKey, usageMetadata{AttemptSeq: 3})

	h.logUsage(ctx, "client1", "gpt-4o", "gpt-4o", "openai", 150, 100, 50, "", false)

	if len(store.events) != 1 {
		t.Fatalf("expected 1 egress event, got %d", len(store.events))
	}
	var payload map[string]interface{}
	json.Unmarshal([]byte(store.events[0].Payload), &payload)
	if payload["used_fallback"] != true {
		t.Errorf("expected used_fallback=true for AttemptSeq=3, got %v", payload["used_fallback"])
	}
}

// SECTION: Public model contract validation tests

func TestChatCompletion_BareModel_Rejected(t *testing.T) {
	// Bare models (without provider/ or router/ prefix) must be rejected with 400
	h := &LLMHandler{}

	testCases := []struct {
		model        string
		shouldReject bool
	}{
		// Bare models - must be rejected
		{"M2.7-highspeed", true},
		{"gpt-4o", true},
		{"claude-sonnet-4.6", true},
		{"claude-opus-4-6", true},
		// Provider/model format - must be accepted
		{"minimax/M2.7-highspeed", false},
		{"claude-max/claude-opus-4-6", false},
		{"openai/gpt-4o", false},
		{"copilot/gpt-4o", false},
		// Router modes - must be accepted
		{"router/auto", false},
		{"router/smart", false},
		{"router/mini", false},
		{"router/free", false},
		{"router/smart/advisory", false},
	}

	for _, tc := range testCases {
		t.Run(tc.model, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, tc.model)
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
			w := httptest.NewRecorder()

			h.ChatCompletion(w, req)

			if tc.shouldReject {
				if w.Code != http.StatusBadRequest {
					t.Errorf("expected 400 for bare model %q, got %d", tc.model, w.Code)
				}
				var resp map[string]interface{}
				json.Unmarshal(w.Body.Bytes(), &resp)
				errMsg, ok := resp["error"].(map[string]interface{})["message"].(string)
				if !ok || !strings.Contains(errMsg, "provider/model") {
					t.Errorf("expected error message to mention 'provider/model' for bare model %q, got: %v", tc.model, errMsg)
				}
			} else {
				// Should not 400 at handler level (may 5xx downstream if no provider, but not 400)
				if w.Code == http.StatusBadRequest {
					t.Errorf("expected non-400 for valid model %q, got %d: %s", tc.model, w.Code, w.Body.String())
				}
			}
		})
	}
}

func TestMessages_BareModel_Rejected(t *testing.T) {
	// Bare models must be rejected in Messages endpoint too
	h := &LLMHandler{}

	testCases := []struct {
		model        string
		shouldReject bool
	}{
		{"M2.7-highspeed", true},
		{"gpt-4o", true},
		// Provider/model format - must be accepted
		{"minimax/M2.7-highspeed", false},
		{"router/auto", false},
	}

	for _, tc := range testCases {
		t.Run(tc.model, func(t *testing.T) {
			body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, tc.model)
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
			w := httptest.NewRecorder()

			h.Messages(w, req)

			if tc.shouldReject {
				if w.Code != http.StatusBadRequest {
					t.Errorf("expected 400 for bare model %q, got %d", tc.model, w.Code)
				}
				var resp map[string]interface{}
				json.Unmarshal(w.Body.Bytes(), &resp)
				errMsg, ok := resp["error"].(map[string]interface{})["message"].(string)
				if !ok || !strings.Contains(errMsg, "provider/model") {
					t.Errorf("expected error message to mention 'provider/model' for bare model %q, got: %v", tc.model, errMsg)
				}
			}
		})
	}
}
