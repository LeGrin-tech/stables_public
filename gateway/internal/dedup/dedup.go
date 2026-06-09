package dedup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"sync"
)

// Result holds the shared outcome of a deduplicated provider call.
type Result struct {
	Body       []byte
	StatusCode int
	Provider   string
	Model      string
	Err        error
}

// call represents a single in-flight request that waiters can join.
type call struct {
	wg  sync.WaitGroup
	res Result
}

// Map deduplicates identical concurrent LLM requests.
// Only used for temperature=0, non-streaming requests.
type Map struct {
	mu    sync.Mutex
	calls map[string]*call
}

// New creates a dedup map.
func New() *Map {
	return &Map{calls: make(map[string]*call)}
}

// Do executes fn once for a given key. Concurrent callers with the same key
// block until the first caller's fn completes, then all receive the same Result.
// Returns (result, shared) where shared=true means this caller waited on another's result.
func (m *Map) Do(key string, fn func() Result) (Result, bool) {
	m.mu.Lock()
	if c, ok := m.calls[key]; ok {
		m.mu.Unlock()
		c.wg.Wait()
		return c.res, true
	}
	c := &call{}
	c.wg.Add(1)
	m.calls[key] = c
	m.mu.Unlock()

	c.res = fn()
	c.wg.Done()

	m.mu.Lock()
	delete(m.calls, key)
	m.mu.Unlock()

	return c.res, false
}

// requestKey is the minimal set of fields that determine request identity.
type requestKey struct {
	Model     string          `json:"model"`
	Messages  json.RawMessage `json:"messages"`
	Temp      float64         `json:"temperature"`
	MaxTokens int             `json:"max_tokens,omitempty"`
	TopP      float64         `json:"top_p,omitempty"`
}

// sortJSON recursively sorts map keys and returns canonical JSON.
// This ensures semantically equivalent JSON with different key ordering
// or whitespace produces identical output.
func sortJSON(v interface{}) (interface{}, error) {
	switch val := v.(type) {
	case map[string]interface{}:
		// Sort keys for deterministic output
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		result := make(map[string]interface{}, len(val))
		for _, k := range keys {
			sortedVal, err := sortJSON(val[k])
			if err != nil {
				return nil, err
			}
			result[k] = sortedVal
		}
		return result, nil
	case []interface{}:
		result := make([]interface{}, len(val))
		for i, elem := range val {
			sortedElem, err := sortJSON(elem)
			if err != nil {
				return nil, err
			}
			result[i] = sortedElem
		}
		return result, nil
	default:
		return v, nil
	}
}

// canonicalizeBody unmarshals JSON, recursively sorts map keys, and remarshals.
// Returns nil on error (preserves fail-open behavior).
func canonicalizeBody(body []byte) []byte {
	var v interface{}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil
	}
	sorted, err := sortJSON(v)
	if err != nil {
		return nil
	}
	out, err := json.Marshal(sorted)
	if err != nil {
		return nil
	}
	return out
}

// HashRequest computes a SHA-256 hash of the dedup-relevant fields in a request body.
// Returns empty string if the request is not dedupable (can't parse, or missing model).
// Uses canonical JSON hashing to ensure semantically equivalent bodies with different
// whitespace or key order produce the same hash.
func HashRequest(body []byte) string {
	var raw struct {
		Model     string          `json:"model"`
		Messages  json.RawMessage `json:"messages"`
		Temp      *float64        `json:"temperature"`
		MaxTokens int             `json:"max_tokens,omitempty"`
		TopP      *float64        `json:"top_p,omitempty"`
		Stream    bool            `json:"stream"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return ""
	}
	if raw.Model == "" || len(raw.Messages) == 0 {
		return ""
	}
	// Only dedup temperature=0, non-streaming
	if raw.Stream {
		return ""
	}
	if raw.Temp != nil && *raw.Temp != 0 {
		return ""
	}

	// Canonicalize the request body to ensure consistent hashing
	canonicalBody := canonicalizeBody(body)
	if canonicalBody == nil {
		return ""
	}

	// Unmarshal canonical body to extract dedup-relevant fields
	var canonical struct {
		Model     string          `json:"model"`
		Messages  json.RawMessage `json:"messages"`
		Temp      *float64        `json:"temperature"`
		MaxTokens int             `json:"max_tokens,omitempty"`
		TopP      *float64        `json:"top_p,omitempty"`
	}
	if err := json.Unmarshal(canonicalBody, &canonical); err != nil {
		return ""
	}

	// Dedup only when Temp is absent or explicitly 0; TopP is irrelevant for dedup
	key := requestKey{
		Model:     canonical.Model,
		Messages:  canonical.Messages,
		Temp:      0.0,
		MaxTokens: canonical.MaxTokens,
		TopP:      0.0,
	}
	b, err := json.Marshal(key)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// IsDedupable checks if a request body is eligible for deduplication
// (temperature=0, non-streaming, valid model+messages).
func IsDedupable(body []byte) bool {
	return HashRequest(body) != ""
}
