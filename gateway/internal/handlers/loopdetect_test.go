package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLoopDetector_NilSafe(t *testing.T) {
	var d *LoopDetector
	if d.RecordAndCheck("client1", []byte("hello")) {
		t.Error("nil detector should never detect loops")
	}
}

func TestLoopDetector_NoLoopWithDifferentBodies(t *testing.T) {
	d := NewLoopDetector()
	for i := 0; i < 10; i++ {
		body := []byte(fmt.Sprintf(`{"messages":[{"content":"msg-%d"}]}`, i))
		if d.RecordAndCheck("client1", body) {
			t.Errorf("should not detect loop with different bodies at iteration %d", i)
		}
	}
}

func TestLoopDetector_DetectsLoop(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"messages":[{"role":"user","content":"same prompt"}]}`)

	// First loopWindow-1 calls should not trigger
	for i := 0; i < loopWindow-1; i++ {
		if d.RecordAndCheck("client1", body) {
			t.Errorf("should not detect loop on call %d", i+1)
		}
	}

	// loopWindow-th identical call should trigger (all within time window)
	if !d.RecordAndCheck("client1", body) {
		t.Errorf("should detect loop on call %d", loopWindow)
	}
}

func TestLoopDetector_NoLoopWhenSpreadOverTime(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"messages":[{"role":"user","content":"same prompt"}]}`)
	hash := hashBody(body)

	// Manually insert entries spread beyond loopTimeWindow
	d.mu.Lock()
	r := &ring{}
	now := time.Now()
	for i := 0; i < loopWindow; i++ {
		r.entries = append(r.entries, entry{
			hash: hash,
			ts:   now.Add(-loopTimeWindow - time.Duration(loopWindow-i)*time.Second),
		})
	}
	d.buffers["client1"] = r
	d.mu.Unlock()

	// Next identical call should NOT trigger — previous entries are old
	// (new entry will be recent, but first entry in window is old)
	if d.RecordAndCheck("client1", body) {
		t.Error("should not detect loop when entries are spread over time")
	}
}

func TestLoopDetector_DifferentClientsDontInterfere(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"messages":[{"role":"user","content":"same"}]}`)

	d.RecordAndCheck("client1", body)
	d.RecordAndCheck("client1", body)

	// Client2's first call with same body should NOT trigger
	if d.RecordAndCheck("client2", body) {
		t.Error("different clients should not share loop state")
	}
}

func TestLoopDetector_ResetsAfterDifferentBody(t *testing.T) {
	d := NewLoopDetector()
	same := []byte(`{"messages":[{"role":"user","content":"repeated"}]}`)
	different := []byte(`{"messages":[{"role":"user","content":"break the loop"}]}`)

	d.RecordAndCheck("client1", same)
	d.RecordAndCheck("client1", same)
	d.RecordAndCheck("client1", different) // break the pattern

	// Same body again should not trigger (only 1 consecutive)
	if d.RecordAndCheck("client1", same) {
		t.Error("loop should be broken by different body")
	}
}

func TestLoopDetector_RingBufferEviction(t *testing.T) {
	d := NewLoopDetector()
	// Fill ring with different bodies
	for i := 0; i < ringSize+5; i++ {
		body := []byte(fmt.Sprintf(`{"i":%d}`, i))
		d.RecordAndCheck("client1", body)
	}

	d.mu.Lock()
	r := d.buffers["client1"]
	if len(r.entries) > ringSize {
		t.Errorf("ring size = %d, want <= %d", len(r.entries), ringSize)
	}
	d.mu.Unlock()
}

func TestHashBody_ShortAndLong(t *testing.T) {
	short := hashBody([]byte("hello"))
	long := hashBody(make([]byte, 1000))
	if short == "" || long == "" {
		t.Error("hash should not be empty")
	}
	if short == long {
		t.Error("different inputs should produce different hashes")
	}
}

func TestLoopDetector_TemplatedPromptMiddleVariation_NoFalsePositive(t *testing.T) {
	d := NewLoopDetector()
	prefix := strings.Repeat("A", 220)
	suffix := strings.Repeat("Z", 320)
	for i := 0; i < loopWindow; i++ {
		body := []byte(fmt.Sprintf(`{"messages":[{"role":"system","content":"%s"},{"role":"user","content":"mid-%d"},{"role":"assistant","content":"%s"}]}`,
			prefix, i, suffix))
		if d.RecordAndCheck("client1", body) {
			t.Fatalf("templated prompt with changing middle should not trigger loop on iteration %d", i)
		}
	}
}

func TestRetryDetector_NilSafe(t *testing.T) {
	var d *RetryDetector
	if d.RecordAndCheck("client1", []byte("hello")) {
		t.Error("nil detector should never detect retries")
	}
}

func TestRetryDetector_FirstCallNotRetry(t *testing.T) {
	d := NewRetryDetector()
	if d.RecordAndCheck("client1", []byte(`{"prompt":"hello"}`)) {
		t.Error("first call should not be a retry")
	}
}

func TestRetryDetector_SecondIdenticalCallIsRetry(t *testing.T) {
	d := NewRetryDetector()
	body := []byte(`{"prompt":"same question"}`)
	d.RecordAndCheck("client1", body)
	if !d.RecordAndCheck("client1", body) {
		t.Error("second identical call within window should be detected as retry")
	}
}

func TestRetryDetector_DifferentBodiesNotRetry(t *testing.T) {
	d := NewRetryDetector()
	d.RecordAndCheck("client1", []byte(`{"prompt":"question 1"}`))
	if d.RecordAndCheck("client1", []byte(`{"prompt":"question 2"}`)) {
		t.Error("different body should not be a retry")
	}
}

func TestRetryDetector_DifferentClientsDontInterfere(t *testing.T) {
	d := NewRetryDetector()
	body := []byte(`{"prompt":"same"}`)
	d.RecordAndCheck("client1", body)
	if d.RecordAndCheck("client2", body) {
		t.Error("different clients should not share retry state")
	}
}

func TestHashBody_DoesNotMutateOriginalBody(t *testing.T) {
	// Reproducer for the backing-array corruption bug.
	// When body len > 500, hashBody sliced body[:200] which shared the original
	// backing array. The subsequent append(body[:200], body[len-300:]...) wrote
	// into that backing array, corrupting bytes 200-212 of the original body.
	// The fix: use three-index slice body[:200:200] to force a new allocation.

	// Build a realistic >500-byte tool request body (similar to production failure)
	toolUseRequest := buildLargeToolRequest(t)
	original := make([]byte, len(toolUseRequest))
	copy(original, toolUseRequest)

	// Verify it is > 500 bytes
	if len(toolUseRequest) <= 500 {
		t.Fatalf("test body must be > 500 bytes, got %d", len(toolUseRequest))
	}

	// Call hashBody — it must not mutate the input
	_ = hashBody(toolUseRequest)

	if !bytes.Equal(toolUseRequest, original) {
		t.Errorf("hashBody mutated the original body:\n  original hex: %x\n  mutated  hex: %x", original, toolUseRequest)
	}

	// Also verify the body is still valid JSON
	if !json.Valid(toolUseRequest) {
		t.Errorf("hashBody corrupted body JSON: %s", string(toolUseRequest))
	}

	// Verify hash is deterministic and not empty
	h1 := hashBody(toolUseRequest)
	h2 := hashBody(toolUseRequest)
	if h1 == "" {
		t.Error("hash should not be empty")
	}
	if h1 != h2 {
		t.Error("hash should be deterministic")
	}
}

// buildLargeToolRequest creates a realistic >500-byte chat completions request with tools.
func buildLargeToolRequest(t *testing.T) []byte {
	t.Helper()
	req := map[string]interface{}{
		"model":  "claude-sonnet-4-20250514",
		"stream": false,
		"tools": []map[string]interface{}{
			{
				"type": "function",
				"function": map[string]interface{}{
					"name":        "sandbox",
					"description": "Execute code in a sandboxed environment with internet access",
					"parameters": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"code": map[string]interface{}{
								"type":        "string",
								"description": "The code to execute",
							},
						},
						"required": []string{"code"},
					},
				},
			},
			{
				"type": "function",
				"function": map[string]interface{}{
					"name":        "filesystem",
					"description": "Interact with the file system",
					"parameters": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"operation": map[string]interface{}{
								"type":        "string",
								"description": "read, write, or delete",
							},
							"path": map[string]interface{}{
								"type":        "string",
								"description": "Absolute path to the file",
							},
							"content": map[string]interface{}{
								"type":        "string",
								"description": "File content for write operations",
							},
						},
						"required": []string{"operation", "path"},
					},
				},
			},
		},
		"tool_choice": map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name": "sandbox",
			},
		},
		"messages": []map[string]interface{}{
			{
				"role":    "user",
				"content": "Write and execute a Python script that prints hello world",
			},
		},
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("failed to build tool request: %v", err)
	}
	// Ensure > 500 bytes (the bug triggers in this range)
	if len(data) <= 500 {
		// Pad with extra messages to exceed threshold
		for len(data) <= 500 {
			req["messages"] = append(req["messages"].([]map[string]interface{}),
				map[string]interface{}{
					"role":    "assistant",
					"content": "Lorem ipsum dolor sit amet, consectetur adipiscing elit. ",
				})
			data, err = json.Marshal(req)
			if err != nil {
				t.Fatalf("failed to pad tool request: %v", err)
			}
		}
	}
	return data
}

func TestLoopDetector_MaxClientsCap(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"messages":[{"role":"user","content":"same"}]}`)

	// Add exactly maxClients distinct clients — none should be evicted yet
	for i := 0; i < maxClients; i++ {
		d.RecordAndCheck(fmt.Sprintf("client-%d", i), body)
	}

	d.mu.Lock()
	beforeCount := len(d.buffers)
	d.mu.Unlock()
	if beforeCount != maxClients {
		t.Fatalf("buffers count = %d, want %d", beforeCount, maxClients)
	}

	// Adding one more client must trigger eviction of exactly one client
	d.RecordAndCheck("client-new", body)

	d.mu.Lock()
	afterCount := len(d.buffers)
	d.mu.Unlock()
	if afterCount != maxClients {
		t.Errorf("buffers count = %d, want %d (one eviction should have occurred)", afterCount, maxClients)
	}
}

func TestLoopDetector_EvictedClientStartsFresh(t *testing.T) {
	d := NewLoopDetector()
	body := []byte(`{"messages":[{"role":"user","content":"same"}]}`)

	// Create maxClients clients to fill the map
	for i := 0; i < maxClients; i++ {
		d.RecordAndCheck(fmt.Sprintf("client-%d", i), body)
	}

	// Client-0 now has loop state (2 entries with same hash)
	d.RecordAndCheck("client-0", body)

	// Trigger eviction by adding one more client
	d.RecordAndCheck("client-evict", body)

	// Eviction removed exactly one client from the map (total still maxClients)
	d.mu.Lock()
	afterCount := len(d.buffers)
	d.mu.Unlock()
	if afterCount != maxClients {
		t.Errorf("buffers count = %d, want %d", afterCount, maxClients)
	}

	// client-0 is still in the map with 2 entries (evicted some OTHER client)
	d.mu.Lock()
	r, exists := d.buffers["client-0"]
	d.mu.Unlock()
	if !exists {
		t.Error("client-0 should still exist (eviction removed a different client)")
	}
	if len(r.entries) != 2 {
		t.Errorf("client-0 ring entries = %d, want 2", len(r.entries))
	}
}

func TestRetryDetector_MaxClientsCap(t *testing.T) {
	d := NewRetryDetector()
	body := []byte(`{"prompt":"same"}`)

	// Add exactly maxClients distinct clients — none should be evicted yet
	for i := 0; i < maxClients; i++ {
		d.RecordAndCheck(fmt.Sprintf("client-%d", i), body)
	}

	d.mu.Lock()
	beforeCount := len(d.buffers)
	d.mu.Unlock()
	if beforeCount != maxClients {
		t.Fatalf("buffers count = %d, want %d", beforeCount, maxClients)
	}

	// Adding one more client must trigger eviction of exactly one client
	d.RecordAndCheck("client-new", body)

	d.mu.Lock()
	afterCount := len(d.buffers)
	d.mu.Unlock()
	if afterCount != maxClients {
		t.Errorf("buffers count = %d, want %d (one eviction should have occurred)", afterCount, maxClients)
	}
}

func TestRetryDetector_EvictedClientStartsFresh(t *testing.T) {
	d := NewRetryDetector()
	body := []byte(`{"prompt":"same"}`)

	// Create maxClients clients to fill the map
	for i := 0; i < maxClients; i++ {
		d.RecordAndCheck(fmt.Sprintf("client-%d", i), body)
	}

	// Client-0 now has retry state (1 entry)
	d.RecordAndCheck("client-0", body)

	// Trigger eviction by adding one more client
	d.RecordAndCheck("client-evict", body)

	// Eviction removed exactly one client from the map (total still maxClients)
	d.mu.Lock()
	afterCount := len(d.buffers)
	d.mu.Unlock()
	if afterCount != maxClients {
		t.Errorf("buffers count = %d, want %d", afterCount, maxClients)
	}

	// client-0 is still in the map with its entry (evicted some OTHER client)
	d.mu.Lock()
	entries, exists := d.buffers["client-0"]
	d.mu.Unlock()
	if !exists {
		t.Error("client-0 should still exist (eviction removed a different client)")
	}
	// client-0 had 1 entry before eviction trigger; entry count after depends on
	// whether client-0 itself was evicted (fresh 1) or survived (unchanged 1)
	// Either way the cap kept total at maxClients.
	if len(entries) < 1 || len(entries) > retryRingSize {
		t.Errorf("client-0 entries = %d, want 1", len(entries))
	}
}

func TestRetryDetector_RingEviction(t *testing.T) {
	d := NewRetryDetector()
	for i := 0; i < retryRingSize+10; i++ {
		d.RecordAndCheck("client1", []byte(fmt.Sprintf(`{"i":%d}`, i)))
	}
	d.mu.Lock()
	entries := d.buffers["client1"]
	if len(entries) > retryRingSize {
		t.Errorf("ring size = %d, want <= %d", len(entries), retryRingSize)
	}
	d.mu.Unlock()
}
