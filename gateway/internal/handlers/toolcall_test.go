package handlers

import (
	"strings"
	"testing"
)

func TestCountToolCalls(t *testing.T) {
	tests := []struct {
		name string
		body string
		want int
	}{
		{"empty body", `{}`, 0},
		{"no tools field", `{"model":"gpt-4"}`, 0},
		{"null tools", `{"tools":null}`, 0},
		{"empty tools array", `{"tools":[]}`, 0},
		{"one tool", `{"tools":[{"type":"function","function":{"name":"a"}}]}`, 1},
		{"three tools", `{"tools":[{"type":"function"},{"type":"function"},{"type":"function"}]}`, 3},
		{"functions field", `{"functions":[{"name":"a"},{"name":"b"}]}`, 2},
		{"invalid json", `not json`, 0},
		{"tools takes precedence", `{"tools":[{"type":"function"}],"functions":[{"name":"a"},{"name":"b"}]}`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := countToolCalls([]byte(tt.body))
			if got != tt.want {
				t.Errorf("countToolCalls(%s) = %d, want %d", tt.name, got, tt.want)
			}
		})
	}
}

func TestExtractToolChoice(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"empty body", `{}`, ""},
		{"no tool_choice", `{"model":"gpt-4"}`, ""},
		{"null tool_choice", `{"tool_choice":null}`, ""},
		{"auto string", `{"tool_choice":"auto"}`, "auto"},
		{"none string", `{"tool_choice":"none"}`, "none"},
		{"required string", `{"tool_choice":"required"}`, "required"},
		{"any string", `{"tool_choice":"any"}`, "any"},
		{"object value", `{"tool_choice":{"type":"function","function":{"name":"get_weather"}}}`, `{"type":"function","function":{"name":"get_weather"}}`},
		{"invalid json", `not json`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractToolChoice([]byte(tt.body))
			if got != tt.want {
				t.Errorf("extractToolChoice(%s) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestHasToolCalls(t *testing.T) {
	tests := []struct {
		name string
		body string
		want bool
	}{
		{"empty body", `{}`, false},
		{"no tools field", `{"model":"gpt-4","messages":[]}`, false},
		{"null tools", `{"tools":null}`, false},
		{"empty tools array", `{"tools":[]}`, false},
		{"one tool definition", `{"tools":[{"type":"function","function":{"name":"get_weather"}}]}`, true},
		{"functions field", `{"functions":[{"name":"get_weather"}]}`, true},
		{"empty functions array", `{"functions":[]}`, false},
		{"invalid json", `not json`, false},
		{"both tools and functions", `{"tools":[{"type":"function"}],"functions":[{"name":"f"}]}`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hasToolCalls([]byte(tt.body))
			if got != tt.want {
				t.Errorf("hasToolCalls(%s) = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestParseToolConformance(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantNil    bool
		wantReq    bool
		wantForced string
	}{
		{"no tools", `{"model":"gpt-4"}`, true, false, ""},
		{"tools with auto", `{"tools":[{"type":"function"}],"tool_choice":"auto"}`, true, false, ""},
		{"tools with none", `{"tools":[{"type":"function"}],"tool_choice":"none"}`, true, false, ""},
		{"tools no choice", `{"tools":[{"type":"function"}]}`, true, false, ""},
		{"required", `{"tools":[{"type":"function"}],"tool_choice":"required"}`, false, true, ""},
		{"any", `{"tools":[{"type":"function"}],"tool_choice":"any"}`, false, true, ""},
		{"forced function", `{"tools":[{"type":"function"}],"tool_choice":{"type":"function","function":{"name":"get_weather"}}}`, false, true, "get_weather"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tc := parseToolConformance([]byte(tt.body))
			if tt.wantNil {
				if tc != nil {
					t.Errorf("expected nil, got %+v", tc)
				}
				return
			}
			if tc == nil {
				t.Fatal("expected non-nil toolConformance")
			}
			if tc.Required != tt.wantReq {
				t.Errorf("Required = %v, want %v", tc.Required, tt.wantReq)
			}
			if tc.ForcedFunctionName != tt.wantForced {
				t.Errorf("ForcedFunctionName = %q, want %q", tc.ForcedFunctionName, tt.wantForced)
			}
		})
	}
}

func TestToolConformance_Validate(t *testing.T) {
	tests := []struct {
		name    string
		tc      *toolConformance
		wantErr string
	}{
		{"nil conformance", nil, ""},
		{"required with calls", &toolConformance{Required: true, ToolNames: []string{"f1"}}, ""},
		{"required no calls", &toolConformance{Required: true}, "requires tool calls but model produced none"},
		{"forced match", &toolConformance{Required: true, ForcedFunctionName: "get_weather", ToolNames: []string{"get_weather"}}, ""},
		{"forced mismatch", &toolConformance{Required: true, ForcedFunctionName: "get_weather", ToolNames: []string{"set_alarm"}}, `requires function "get_weather" but model called "set_alarm"`},
		{"forced no calls", &toolConformance{Required: true, ForcedFunctionName: "get_weather"}, "requires tool calls but model produced none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.tc.validate()
			if tt.wantErr == "" && got != "" {
				t.Errorf("expected no error, got %q", got)
			}
			if tt.wantErr != "" && !strings.Contains(got, tt.wantErr) {
				t.Errorf("expected error containing %q, got %q", tt.wantErr, got)
			}
		})
	}
}

func TestToolConformance_RecordToolCall(t *testing.T) {
	tc := &toolConformance{Required: true}
	tc.recordToolCall("get_weather")
	tc.recordToolCall("set_alarm")
	if len(tc.ToolNames) != 2 {
		t.Errorf("expected 2 tool names, got %d", len(tc.ToolNames))
	}
	// nil-safe
	var nilTc *toolConformance
	nilTc.recordToolCall("test") // should not panic
}

func TestToolConformanceErrorChunk(t *testing.T) {
	data := toolConformanceErrorChunk("test error")
	if !strings.Contains(string(data), "tool_conformance_error") {
		t.Errorf("expected tool_conformance_error type, got %s", data)
	}
	if !strings.Contains(string(data), "test error") {
		t.Errorf("expected error message, got %s", data)
	}
}
