package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// SECTION: BedrockMetrics handler tests

func TestBedrockMetrics_ReturnsModels(t *testing.T) {
	mock := &mockMetricsUsageStore{
		queryBedrockModelUsageData: []store.BedrockModelRow{
			{Model: "anthropic.claude-sonnet-4-6", RequestCount: 10, TotalTokensIn: 1000, TotalTokensOut: 500, TotalCostUSD: 0.05, AvgLatencyMs: 300, ErrorCount: 1},
			{Model: "anthropic.claude-haiku-4-5", RequestCount: 5, TotalTokensIn: 200, TotalTokensOut: 100, TotalCostUSD: 0.01, AvgLatencyMs: 150, ErrorCount: 0},
		},
	}
	h := &MetricsAdminHandler{usage: mock}

	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/bedrock", nil)
	w := httptest.NewRecorder()
	h.BedrockMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	models, ok := resp["models"]
	if !ok {
		t.Fatal("response missing 'models' key")
	}
	list := models.([]interface{})
	if len(list) != 2 {
		t.Errorf("len(models) = %d, want 2", len(list))
	}
	// Verify first model fields
	first := list[0].(map[string]interface{})
	if first["model"] != "anthropic.claude-sonnet-4-6" {
		t.Errorf("first model = %q, want anthropic.claude-sonnet-4-6", first["model"])
	}
}

func TestBedrockMetrics_EmptyReturnsEmptyList(t *testing.T) {
	mock := &mockMetricsUsageStore{
		queryBedrockModelUsageData: nil,
	}
	h := &MetricsAdminHandler{usage: mock}

	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/bedrock", nil)
	w := httptest.NewRecorder()
	h.BedrockMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	models := resp["models"].([]interface{})
	if len(models) != 0 {
		t.Errorf("expected empty list, got %d items", len(models))
	}
}

func TestBedrockMetrics_StoreError(t *testing.T) {
	mock := &mockMetricsUsageStore{
		queryBedrockModelUsageErr: errors.New("db error"),
	}
	h := &MetricsAdminHandler{usage: mock}

	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/bedrock", nil)
	w := httptest.NewRecorder()
	h.BedrockMetrics(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestBedrockMetrics_NilStore(t *testing.T) {
	h := &MetricsAdminHandler{usage: nil}

	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/bedrock", nil)
	w := httptest.NewRecorder()
	h.BedrockMetrics(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}
