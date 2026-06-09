package codex

import (
	"encoding/json"
	"strconv"
	"strings"
)

// extractModel gets the model from a Chat Completions request body.
func extractModel(body []byte) (string, bool) {
	var req struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &req) != nil {
		return "", false
	}
	return strings.TrimPrefix(req.Model, "codex/"), req.Model != ""
}

// jsonInt extracts an integer from a JSON map (handles float64 from encoding/json).
func jsonInt(m map[string]interface{}, key string) int {
	if m == nil {
		return 0
	}
	v, ok := m[key]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case json.Number:
		i, _ := strconv.Atoi(n.String())
		return i
	}
	return 0
}
