package dedup

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHashRequest_Deterministic(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	h1 := HashRequest(body)
	h2 := HashRequest(body)
	if h1 == "" {
		t.Fatal("expected non-empty hash")
	}
	if h1 != h2 {
		t.Errorf("hash not deterministic: %s != %s", h1, h2)
	}
}

func TestHashRequest_DifferentMessages(t *testing.T) {
	b1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	b2 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"world"}],"temperature":0}`)
	h1 := HashRequest(b1)
	h2 := HashRequest(b2)
	if h1 == h2 {
		t.Error("different messages should produce different hashes")
	}
}

func TestHashRequest_StreamingReturnsEmpty(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0,"stream":true}`)
	if h := HashRequest(body); h != "" {
		t.Errorf("streaming requests should not be dedupable, got %s", h)
	}
}

func TestHashRequest_NonZeroTempReturnsEmpty(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0.7}`)
	if h := HashRequest(body); h != "" {
		t.Errorf("temp>0 should not be dedupable, got %s", h)
	}
}

func TestHashRequest_NoTempFieldIsDedupable(t *testing.T) {
	// No temperature field means default (0) — should be dedupable
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	if h := HashRequest(body); h == "" {
		t.Error("missing temperature should default to 0 and be dedupable")
	}
}

func TestHashRequest_InvalidJSON(t *testing.T) {
	if h := HashRequest([]byte(`not json`)); h != "" {
		t.Error("invalid JSON should return empty hash")
	}
}

func TestHashRequest_NoModel(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"hi"}],"temperature":0}`)
	if h := HashRequest(body); h != "" {
		t.Error("missing model should return empty hash")
	}
}

func TestHashRequest_NoMessages(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","temperature":0}`)
	if h := HashRequest(body); h != "" {
		t.Error("missing messages should return empty hash")
	}
}

func TestIsDedupable(t *testing.T) {
	if !IsDedupable([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`)) {
		t.Error("should be dedupable")
	}
	if IsDedupable([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`)) {
		t.Error("streaming should not be dedupable")
	}
}

func TestMap_SingleCaller(t *testing.T) {
	m := New()
	res, shared := m.Do("key1", func() Result {
		return Result{Body: []byte("ok"), StatusCode: 200}
	})
	if shared {
		t.Error("first caller should not be shared")
	}
	if string(res.Body) != "ok" {
		t.Errorf("body = %q, want ok", string(res.Body))
	}
}

func TestMap_ConcurrentCallersShareResult(t *testing.T) {
	m := New()
	var callCount atomic.Int32
	var wg sync.WaitGroup

	const n = 10
	results := make([]Result, n)
	shared := make([]bool, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], shared[idx] = m.Do("same-key", func() Result {
				callCount.Add(1)
				time.Sleep(50 * time.Millisecond) // simulate provider call
				return Result{Body: []byte("shared-result"), StatusCode: 200, Provider: "test"}
			})
		}(i)
	}
	wg.Wait()

	if callCount.Load() != 1 {
		t.Errorf("fn called %d times, want 1", callCount.Load())
	}

	sharedCount := 0
	for i := 0; i < n; i++ {
		if string(results[i].Body) != "shared-result" {
			t.Errorf("goroutine %d got %q, want shared-result", i, string(results[i].Body))
		}
		if shared[i] {
			sharedCount++
		}
	}
	if sharedCount != n-1 {
		t.Errorf("shared count = %d, want %d", sharedCount, n-1)
	}
}

func TestMap_DifferentKeysRunSeparately(t *testing.T) {
	m := New()
	var callCount atomic.Int32
	var wg sync.WaitGroup

	for i := 0; i < 3; i++ {
		wg.Add(1)
		key := string(rune('a' + i))
		go func(k string) {
			defer wg.Done()
			m.Do(k, func() Result {
				callCount.Add(1)
				return Result{Body: []byte(k)}
			})
		}(key)
	}
	wg.Wait()

	if callCount.Load() != 3 {
		t.Errorf("fn called %d times for 3 different keys, want 3", callCount.Load())
	}
}

func TestMap_CleanupAfterCompletion(t *testing.T) {
	m := New()
	m.Do("key1", func() Result { return Result{} })

	// After completion, same key should run fn again (not reuse old result)
	var callCount atomic.Int32
	m.Do("key1", func() Result {
		callCount.Add(1)
		return Result{Body: []byte("fresh")}
	})
	if callCount.Load() != 1 {
		t.Error("fn should run again after previous call completed")
	}
}

func TestMap_ErrorPropagation(t *testing.T) {
	m := New()
	var wg sync.WaitGroup

	const n = 5
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, _ := m.Do("err-key", func() Result {
				time.Sleep(20 * time.Millisecond)
				return Result{Err: errTest}
			})
			if res.Err != errTest {
				t.Errorf("expected error to propagate")
			}
		}()
	}
	wg.Wait()
}

var errTest = &testError{}

type testError struct{}

func (e *testError) Error() string { return "test error" }

// TestHashRequest_CanonicalJSON tests that semantically equivalent JSON bodies
// with different whitespace and key order produce the same hash.
func TestHashRequest_CanonicalJSON(t *testing.T) {
	// Different whitespace, same content
	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	body2 := []byte(`{"model": "gpt-4o", "messages": [{"role": "user", "content": "hello"}], "temperature": 0}`)
	h1 := HashRequest(body1)
	h2 := HashRequest(body2)
	if h1 == "" || h2 == "" {
		t.Fatal("expected non-empty hash")
	}
	if h1 != h2 {
		t.Errorf("different whitespace should produce same hash: %s != %s", h1, h2)
	}
}

// TestHashRequest_CanonicalJSON_KeyOrder tests that different key order produces same hash.
func TestHashRequest_CanonicalJSON_KeyOrder(t *testing.T) {
	// Keys in different order
	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0}`)
	body2 := []byte(`{"temperature":0,"model":"gpt-4o","messages":[{"role":"user","content":"hello"}]}`)
	h1 := HashRequest(body1)
	h2 := HashRequest(body2)
	if h1 == "" || h2 == "" {
		t.Fatal("expected non-empty hash")
	}
	if h1 != h2 {
		t.Errorf("different key order should produce same hash: %s != %s", h1, h2)
	}
}

// TestHashRequest_CanonicalJSON_NestedObject tests that nested objects with
// different key order produce the same hash.
func TestHashRequest_CanonicalJSON_NestedObject(t *testing.T) {
	// Message content differs but semantically equivalent
	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello","foo":"bar"}],"temperature":0}`)
	body2 := []byte(`{"model":"gpt-4o","messages":[{"foo":"bar","role":"user","content":"hello"}],"temperature":0}`)
	h1 := HashRequest(body1)
	h2 := HashRequest(body2)
	if h1 == "" || h2 == "" {
		t.Fatal("expected non-empty hash")
	}
	if h1 != h2 {
		t.Errorf("different nested key order should produce same hash: %s != %s", h1, h2)
	}
}

// TestHashRequest_CanonicalJSON_WhitespaceVariations tests various whitespace scenarios.
func TestHashRequest_CanonicalJSON_WhitespaceVariations(t *testing.T) {
	bodies := [][]byte{
		[]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`),
		[]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`),
		[]byte(`{ "model" : "gpt-4o" , "messages" : [ { "role" : "user" , "content" : "hi" } ] , "temperature" : 0 }`),
		[]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"temperature":0}`),
	}
	var hashes []string
	for _, body := range bodies {
		h := HashRequest(body)
		if h == "" {
			t.Fatal("expected non-empty hash")
		}
		hashes = append(hashes, h)
	}
	for i := 1; i < len(hashes); i++ {
		if hashes[i] != hashes[0] {
			t.Errorf("body %d hash %s != body 0 hash %s", i, hashes[i], hashes[0])
		}
	}
}
