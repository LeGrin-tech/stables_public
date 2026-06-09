package copilot

import (
	"encoding/json"
	"strings"
)

// SECTION: Request parsing and transformation

// detectInitiator returns "agent" if the last message is tool/assistant, "user" otherwise.
func detectInitiator(messages []chatMessage) string {
	if len(messages) == 0 {
		return "user"
	}
	last := messages[len(messages)-1].Role
	if last == "tool" || last == "assistant" {
		return "agent"
	}
	return "user"
}

// hasVisionContent checks if any message contains an image_url content part.
func hasVisionContent(messages []chatMessage) bool {
	for _, msg := range messages {
		parts, ok := msg.Content.([]interface{})
		if !ok {
			continue
		}
		for _, part := range parts {
			m, ok := part.(map[string]interface{})
			if !ok {
				continue
			}
			if m["type"] == "image_url" {
				return true
			}
		}
	}
	return false
}

// copilotModelAliases maps stables internal SKUs to the names GitHub Copilot
// actually exposes. Only add an entry when upstream rejects the internal name
// with a 400 "model_not_supported" error.
//
// Native models (verified 2026-05-10 against api.githubcopilot.com/models) — pass through verbatim:
//   - claude-sonnet-4.6 → native
//   - claude-opus-4.5   → native
//   - claude-opus-4.7   → native
//   - claude-haiku-4.5  → native
//   - gpt-5.4           → native (requires max_completion_tokens, handled by rewriteMaxTokens)
//   - gpt-5-mini        → native (requires max_completion_tokens)
//
// Not in upstream catalog — do not alias or route:
//   - claude-opus-4.6   → absent; hidden substitution is not desired; fix fallback chains explicitly
//   - gpt-5             → absent
var copilotModelAliases = map[string]string{}

// rewriteCopilotModel strips the `copilot/` provider prefix and maps internal
// Claude SKUs onto the names Copilot actually accepts. Non-matching names pass
// through verbatim so new Copilot models start working without a code change.
func rewriteCopilotModel(body []byte) ([]byte, string) {
	var m map[string]interface{}
	if json.Unmarshal(body, &m) != nil {
		return body, ""
	}
	raw, _ := m["model"].(string)
	if raw == "" {
		return body, ""
	}
	name := strings.TrimPrefix(raw, "copilot/")
	if alias, ok := copilotModelAliases[name]; ok {
		name = alias
	}
	if name == raw {
		return body, raw
	}
	m["model"] = name
	out, err := json.Marshal(m)
	if err != nil {
		return body, raw
	}
	return out, name
}

// rewriteMaxTokens replaces max_tokens with max_completion_tokens in the request body.
// gpt-5-mini and newer models reject max_tokens, require max_completion_tokens.
// It also removes OpenAI-specific fields that Copilot/GitHub Models might reject.
func rewriteMaxTokens(body []byte) []byte {
	var m map[string]interface{}
	if json.Unmarshal(body, &m) != nil {
		return body
	}

	if v, ok := m["max_tokens"]; ok {
		m["max_completion_tokens"] = v
		delete(m, "max_tokens")
	} else if _, ok := m["max_completion_tokens"]; !ok {
		m["max_completion_tokens"] = 16384
	}

	// Remove only fields confirmed to be rejected by GitHub's proxy/filters.
	// We keep fields like 'logit_bias' or 'logprobs' to see if they work on modern models,
	// only stripping known-incompatible structural fields.
	delete(m, "service_tier")
	delete(m, "parallel_tool_calls")
	delete(m, "store")
	delete(m, "metadata")

	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// parseBody extracts a minimal chat request from the body.
func (p *Provider) parseBody(body []byte) chatRequest {
	var cr chatRequest
	_ = json.Unmarshal(body, &cr)
	return cr
}

// isModelNotFoundError checks if a 400 response body indicates a model-not-found error.
func isModelNotFoundError(body []byte) bool {
	var resp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return false
	}
	msg := strings.ToLower(resp.Error.Message)
	return strings.Contains(msg, "model") && (strings.Contains(msg, "not") || strings.Contains(msg, "unavailable"))
}
