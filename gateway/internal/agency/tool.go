package agency

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ToolDef defines an MCP-style tool available to the agent loop.
type ToolDef struct {
	Name        string          `json:"name" yaml:"name"`
	Description string          `json:"description" yaml:"description"`
	Endpoint    string          `json:"endpoint" yaml:"endpoint"`
	Method      string          `json:"method" yaml:"method"`
	InputSchema json.RawMessage `json:"input_schema,omitempty" yaml:"input_schema,omitempty"`
	Timeout     time.Duration   `json:"timeout,omitempty" yaml:"timeout,omitempty"`
}

// HTTPToolExecutor executes tools via HTTP calls to their defined endpoints.
type HTTPToolExecutor struct {
	tools  map[string]ToolDef
	client *http.Client
}

// NewHTTPToolExecutor creates a tool executor from a set of tool definitions.
func NewHTTPToolExecutor(defs []ToolDef) *HTTPToolExecutor {
	m := make(map[string]ToolDef, len(defs))
	for _, d := range defs {
		if d.Method == "" {
			d.Method = "POST"
		}
		if d.Timeout == 0 {
			d.Timeout = 30 * time.Second
		}
		m[d.Name] = d
	}
	return &HTTPToolExecutor{
		tools:  m,
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// Execute runs a tool call by making an HTTP request to the tool's endpoint.
func (e *HTTPToolExecutor) Execute(ctx context.Context, call ToolCall) ToolResult {
	def, ok := e.tools[call.Name]
	if !ok {
		return ToolResult{
			ToolCallID: call.ID,
			Content:    fmt.Sprintf("unknown tool: %s", call.Name),
			IsError:    true,
		}
	}

	endpoint := expandEndpoint(def.Endpoint, call.Input)

	toolCtx, cancel := context.WithTimeout(ctx, def.Timeout)
	defer cancel()

	var body io.Reader
	if def.Method == "POST" || def.Method == "PUT" || def.Method == "PATCH" {
		body = bytes.NewReader(call.Input)
	}

	req, err := http.NewRequestWithContext(toolCtx, def.Method, endpoint, body)
	if err != nil {
		return ToolResult{ToolCallID: call.ID, Content: fmt.Sprintf("build request: %v", err), IsError: true}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return ToolResult{ToolCallID: call.ID, Content: fmt.Sprintf("tool request failed: %v", err), IsError: true}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return ToolResult{ToolCallID: call.ID, Content: fmt.Sprintf("read response: %v", err), IsError: true}
	}

	if resp.StatusCode >= 400 {
		return ToolResult{
			ToolCallID: call.ID,
			Content:    fmt.Sprintf("tool error (HTTP %d): %s", resp.StatusCode, string(respBody)),
			IsError:    true,
		}
	}

	return ToolResult{ToolCallID: call.ID, Content: string(respBody)}
}

// expandEndpoint replaces {param} placeholders in the endpoint URL with values from the input JSON.
func expandEndpoint(endpoint string, input json.RawMessage) string {
	if !strings.Contains(endpoint, "{") {
		return endpoint
	}

	var params map[string]interface{}
	if err := json.Unmarshal(input, &params); err != nil {
		return endpoint
	}

	for k, v := range params {
		placeholder := "{" + k + "}"
		if strings.Contains(endpoint, placeholder) {
			endpoint = strings.ReplaceAll(endpoint, placeholder, fmt.Sprintf("%v", v))
		}
	}
	return endpoint
}
