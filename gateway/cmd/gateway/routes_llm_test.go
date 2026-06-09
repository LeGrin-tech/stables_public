package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/cache"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/usage"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// SECTION: setupResponseCache tests

func TestSetupResponseCache_EmptyRedisURL(t *testing.T) {
	t.Setenv("REDIS_URL", "")
	t.Setenv("CACHE_TTL", "")

	llm := &handlers.LLMHandler{}
	result := setupResponseCache("", llm)

	if result != nil {
		t.Error("expected nil cache when REDIS_URL is empty")
	}
}

func TestSetupResponseCache_InvalidRedisURL(t *testing.T) {
	t.Setenv("REDIS_URL", "redis://invalid: malformed")
	t.Setenv("CACHE_TTL", "")

	llm := &handlers.LLMHandler{}
	result := setupResponseCache("redis://invalid: malformed", llm)

	if result != nil {
		t.Error("expected nil cache for invalid REDIS_URL")
	}
}

func TestSetupResponseCache_CacheTTLEnvVar(t *testing.T) {
	// This will fail to connect but tests the TTL parsing branch before the connection check.
	t.Setenv("REDIS_URL", "redis://127.0.0.1:59999") // unreachable port
	t.Setenv("CACHE_TTL", "10m")

	llm := &handlers.LLMHandler{}
	result := setupResponseCache("redis://127.0.0.1:59999", llm)

	// Redis unavailable so returns nil, but the CACHE_TTL parsing is exercised.
	if result != nil {
		t.Error("expected nil cache when Redis unavailable")
	}
}

func TestSetupResponseCache_InvalidCacheTTL(t *testing.T) {
	// Invalid TTL env var should fall back to default.
	t.Setenv("REDIS_URL", "redis://127.0.0.1:59999")
	t.Setenv("CACHE_TTL", "not-a-duration")

	llm := &handlers.LLMHandler{}
	result := setupResponseCache("redis://127.0.0.1:59999", llm)

	if result != nil {
		t.Error("expected nil cache when Redis unavailable")
	}
}

// SECTION: makeCacheMetricsHandler tests

func TestMakeCacheMetricsHandler_NilCache(t *testing.T) {
	handler := makeCacheMetricsHandler(nil)

	req := httptest.NewRequest(http.MethodGet, "/metrics/cache", nil)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %s", ct)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if enabled, ok := resp["enabled"].(bool); !ok || enabled {
		t.Error("expected enabled=false")
	}
}

func TestMakeCacheMetricsHandler_WithCache(t *testing.T) {
	// Build a minimal in-process cache (nil redis client skips actual caching
	// but GetStats still works).
	c := &cache.ResponseCache{}
	stats := c.GetStats()

	handler := makeCacheMetricsHandler(c)

	req := httptest.NewRequest(http.MethodGet, "/metrics/cache", nil)
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if enabled, ok := resp["enabled"].(bool); !ok || !enabled {
		t.Error("expected enabled=true")
	}
	if _, ok := resp["hits"]; !ok {
		t.Error("expected hits field")
	}
	if _, ok := resp["misses"]; !ok {
		t.Error("expected misses field")
	}
	if _, ok := resp["sets"]; !ok {
		t.Error("expected sets field")
	}
	if _, ok := resp["ttl"]; !ok {
		t.Error("expected ttl field")
	}
	_ = stats // suppress unused warning
}

// SECTION: serveDashboardSPA tests

func TestServeDashboardSPA_RootPath(t *testing.T) {
	// Create a temp dir with index.html
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.html")
	if err := os.WriteFile(indexPath, []byte("<html>test</html>"), 0644); err != nil {
		t.Fatalf("failed to write index: %v", err)
	}

	mux := http.NewServeMux()
	serveDashboardSPA(mux, dir)

	// Request to /dashboard/ (with trailing slash) should serve index.html directly.
	// Using trailing slash avoids the 307 redirect from the mux's redirect behavior.
	req := httptest.NewRequest(http.MethodGet, "/dashboard/", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "test") {
		t.Error("expected index.html content")
	}
}

func TestServeDashboardSPA_NonExistentFile(t *testing.T) {
	// Serve index.html for non-existent paths.
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.html")
	if err := os.WriteFile(indexPath, []byte("<html>not-found</html>"), 0644); err != nil {
		t.Fatalf("failed to write index: %v", err)
	}

	mux := http.NewServeMux()
	serveDashboardSPA(mux, dir)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/nonexistent/page.js", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for nonexistent path (serve index.html), got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "not-found") {
		t.Error("expected index.html content for nonexistent path")
	}
}

func TestServeDashboardSPA_ExistingFile(t *testing.T) {
	// Existing static files should be served directly.
	dir := t.TempDir()
	staticPath := filepath.Join(dir, "static.css")
	if err := os.WriteFile(staticPath, []byte("body { color: red; }"), 0644); err != nil {
		t.Fatalf("failed to write static file: %v", err)
	}

	mux := http.NewServeMux()
	serveDashboardSPA(mux, dir)

	req := httptest.NewRequest(http.MethodGet, "/dashboard/static.css", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "color: red") {
		t.Error("expected static.css content")
	}
}

// SECTION: registerProtectedRoutes tests

func TestRegisterProtectedRoutes_UsageStoreNil(t *testing.T) {
	mux := http.NewServeMux()
	llm := &handlers.LLMHandler{}
	authMW := func(h http.Handler) http.Handler { return h }
	limiter := ratelimit.New()
	usageLogger := (*usage.Logger)(nil)

	// usageStore is nil in globals by default; pass nil explicitly.
	registerProtectedRoutes(mux, llm, authMW, limiter, usageLogger, nil, nil)

	// Routes should still be registered (usage endpoints will be absent).
	// Verify a route is registered by checking it doesn't 404.
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	// Should not be 404 (will be 500 or 400 but not 404 from mux).
	if w.Code == http.StatusNotFound {
		t.Error("expected /v1/chat/completions to be registered")
	}
}

func TestRegisterProtectedRoutes_MultipleEndpointsRegistered(t *testing.T) {
	mux := http.NewServeMux()
	llm := &handlers.LLMHandler{}
	authMW := func(h http.Handler) http.Handler { return h }
	limiter := ratelimit.New()
	usageLogger := (*usage.Logger)(nil)

	registerProtectedRoutes(mux, llm, authMW, limiter, usageLogger, nil, nil)

	endpoints := []string{
		"POST /v1/chat/completions",
		"POST /v1/messages",
		"POST /v1/responses",
		"POST /v1/audio/speech",
		"POST /v1/audio/transcriptions",
		"POST /v1/embeddings",
		"POST /v1/images/generations",
	}

	for _, ep := range endpoints {
		parts := strings.SplitN(ep, " ", 2)
		method, path := parts[0], parts[1]
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code == http.StatusNotFound {
			t.Errorf("endpoint %s not registered", ep)
		}
	}
}
