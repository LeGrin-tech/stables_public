package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/store"
)

// SECTION: Mock store implementations for MetricsAdminHandler

// mockMetricsUsageStore implements usageStoreReader for handler unit tests.
type mockMetricsUsageStore struct {
	querySummaryErr            error
	querySummaryData           *store.UsageSummary
	queryErrorTypesErr         error
	queryErrorTypesData        []store.ErrorTypeStats
	queryTopFallbackErr        error
	queryTopFallbackData       []store.FallbackRouteStats
	queryByProviderErr         error
	queryByProviderData        []store.ProviderUsageStats
	queryByClientErr           error
	queryByClientData          []store.ClientUsageStats
	queryByRouterModeErr       error
	queryByRouterModeData      []store.RouterModeStats
	queryCopilotMetricsErr     error
	queryCopilotMetricsData    []store.CopilotRow
	queryBedrockModelUsageErr  error
	queryBedrockModelUsageData []store.BedrockModelRow
	deleteOlderThanErr         error
	deleteOlderThanData        int64
	deleteOlderThanCutoff      time.Time
	// Hermes analytics
	queryLatencyPercentilesErr  error
	queryLatencyPercentilesData []store.LatencyPercentileRow
	queryLatencySparklineErr    error
	queryLatencySparklineData   []store.LatencySparklineBucket
	queryErrorTaxonomyErr       error
	queryErrorTaxonomyData      []store.ErrorTaxonomyRow
	queryFallbackCascadeErr     error
	queryFallbackCascadeData    []store.FallbackCascadeRow
	queryCostPerTokenErr        error
	queryCostPerTokenData       []store.CostPerTokenCell
}

func (m *mockMetricsUsageStore) QuerySummary(f store.QueryFilter) (*store.UsageSummary, error) {
	return m.querySummaryData, m.querySummaryErr
}

func (m *mockMetricsUsageStore) QueryErrorTypes(f store.QueryFilter) ([]store.ErrorTypeStats, error) {
	return m.queryErrorTypesData, m.queryErrorTypesErr
}

func (m *mockMetricsUsageStore) QueryTopFallbackRoutes(f store.QueryFilter) ([]store.FallbackRouteStats, error) {
	return m.queryTopFallbackData, m.queryTopFallbackErr
}

func (m *mockMetricsUsageStore) QueryByProvider(f store.QueryFilter) ([]store.ProviderUsageStats, error) {
	return m.queryByProviderData, m.queryByProviderErr
}

func (m *mockMetricsUsageStore) QueryByClient(f store.QueryFilter) ([]store.ClientUsageStats, error) {
	return m.queryByClientData, m.queryByClientErr
}

func (m *mockMetricsUsageStore) QueryByRouterMode(f store.QueryFilter) ([]store.RouterModeStats, error) {
	return m.queryByRouterModeData, m.queryByRouterModeErr
}

func (m *mockMetricsUsageStore) QueryCopilotMetrics(f store.QueryFilter) ([]store.CopilotRow, error) {
	return m.queryCopilotMetricsData, m.queryCopilotMetricsErr
}

func (m *mockMetricsUsageStore) QueryBedrockModelUsage(f store.QueryFilter) ([]store.BedrockModelRow, error) {
	return m.queryBedrockModelUsageData, m.queryBedrockModelUsageErr
}

func (m *mockMetricsUsageStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	m.deleteOlderThanCutoff = cutoff
	return m.deleteOlderThanData, m.deleteOlderThanErr
}

func (m *mockMetricsUsageStore) QueryLatencyPercentiles(f store.QueryFilter) ([]store.LatencyPercentileRow, error) {
	return m.queryLatencyPercentilesData, m.queryLatencyPercentilesErr
}

func (m *mockMetricsUsageStore) QueryLatencySparkline() ([]store.LatencySparklineBucket, error) {
	return m.queryLatencySparklineData, m.queryLatencySparklineErr
}

func (m *mockMetricsUsageStore) QueryErrorTaxonomy(f store.QueryFilter) ([]store.ErrorTaxonomyRow, error) {
	return m.queryErrorTaxonomyData, m.queryErrorTaxonomyErr
}

func (m *mockMetricsUsageStore) QueryFallbackCascade(f store.QueryFilter) ([]store.FallbackCascadeRow, error) {
	return m.queryFallbackCascadeData, m.queryFallbackCascadeErr
}

func (m *mockMetricsUsageStore) QueryCostPerToken(f store.QueryFilter) ([]store.CostPerTokenCell, error) {
	return m.queryCostPerTokenData, m.queryCostPerTokenErr
}

// mockMetricsFallbackStore implements fallbackStoreCleaner for handler unit tests.
type mockMetricsFallbackStore struct {
	deleteErr    error
	deleteData   int64
	deleteCutoff time.Time
}

func (m *mockMetricsFallbackStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	m.deleteCutoff = cutoff
	return m.deleteData, m.deleteErr
}

// mockMetricsTraceStore implements traceStoreCleaner for handler unit tests.
type mockMetricsTraceStore struct {
	deleteErr    error
	deleteData   int64
	deleteCutoff time.Time
}

func (m *mockMetricsTraceStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	m.deleteCutoff = cutoff
	return m.deleteData, m.deleteErr
}

// SECTION: MetricsAdminHandler Overview tests

func TestMetricsOverview_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var resp errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "usage store not available" {
		t.Errorf("error = %q, want %q", resp.Error, "usage store not available")
	}
}

func TestMetricsOverview_HappyPath(t *testing.T) {
	m := &mockMetricsUsageStore{
		querySummaryData: &store.UsageSummary{
			RequestCount:    100,
			FallbackCount:   20,
			ErrorCount:      5,
			TotalCostUSD:    25.50,
			TotalSavingsUSD: 10.00,
			AvgLatencyMs:    150,
			TotalTokensIn:   5000,
			TotalTokensOut:  3000,
		},
		queryErrorTypesData: []store.ErrorTypeStats{
			{ErrorType: "rate_limit", ErrorCount: 3},
			{ErrorType: "timeout", ErrorCount: 2},
		},
		queryTopFallbackData: []store.FallbackRouteStats{
			{Route: "openai", Count: 15},
			{Route: "anthropic", Count: 5},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview?period=7d", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp MetricsOverviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.RequestCount != 100 {
		t.Errorf("RequestCount = %d, want 100", resp.RequestCount)
	}
	if resp.FallbackCount != 20 {
		t.Errorf("FallbackCount = %d, want 20", resp.FallbackCount)
	}
	if resp.FallbackRate != 0.2 {
		t.Errorf("FallbackRate = %v, want 0.2", resp.FallbackRate)
	}
	if resp.Period != "7d" {
		t.Errorf("Period = %q, want %q", resp.Period, "7d")
	}
	if len(resp.ErrorTypes) != 2 {
		t.Errorf("len(ErrorTypes) = %d, want 2", len(resp.ErrorTypes))
	}
	if len(resp.TopFallbackRoutes) != 2 {
		t.Errorf("len(TopFallbackRoutes) = %d, want 2", len(resp.TopFallbackRoutes))
	}
}

func TestMetricsOverview_ZeroRequests_FallbackRateZero(t *testing.T) {
	m := &mockMetricsUsageStore{
		querySummaryData: &store.UsageSummary{
			RequestCount:    0,
			FallbackCount:   0,
			ErrorCount:      0,
			TotalCostUSD:    0,
			TotalSavingsUSD: 0,
			AvgLatencyMs:    0,
			TotalTokensIn:   0,
			TotalTokensOut:  0,
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp MetricsOverviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.FallbackRate != 0.0 {
		t.Errorf("FallbackRate = %v, want 0.0 when RequestCount is 0", resp.FallbackRate)
	}
}

func TestMetricsOverview_QuerySummaryError(t *testing.T) {
	m := &mockMetricsUsageStore{
		querySummaryErr: errors.New("db error"),
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var resp errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "failed to query summary" {
		t.Errorf("error = %q, want %q", resp.Error, "failed to query summary")
	}
}

func TestMetricsOverview_NilErrorTypes(t *testing.T) {
	m := &mockMetricsUsageStore{
		querySummaryData: &store.UsageSummary{
			RequestCount: 10,
		},
		queryErrorTypesErr:  errors.New("query error returns nil slice"),
		queryErrorTypesData: nil,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp MetricsOverviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.ErrorTypes == nil {
		t.Error("ErrorTypes should be empty slice, not nil")
	}
}

func TestMetricsOverview_NilTopFallbackRoutes(t *testing.T) {
	m := &mockMetricsUsageStore{
		querySummaryData: &store.UsageSummary{
			RequestCount: 10,
		},
		queryTopFallbackErr:  errors.New("query error returns nil slice"),
		queryTopFallbackData: nil,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/overview", nil)
	w := httptest.NewRecorder()

	h.Overview(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp MetricsOverviewResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.TopFallbackRoutes == nil {
		t.Error("TopFallbackRoutes should be empty slice, not nil")
	}
}

// SECTION: MetricsAdminHandler ByProvider tests

func TestMetricsByProvider_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-provider", nil)
	w := httptest.NewRecorder()

	h.ByProvider(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsByProvider_HappyPath(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByProviderData: []store.ProviderUsageStats{
			{Provider: "openai", RequestCount: 50, TotalCostUSD: 10.00},
			{Provider: "anthropic", RequestCount: 30, TotalCostUSD: 15.00},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-provider", nil)
	w := httptest.NewRecorder()

	h.ByProvider(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp []store.ProviderUsageStats
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(resp) != 2 {
		t.Errorf("len(resp) = %d, want 2", len(resp))
	}
}

func TestMetricsByProvider_QueryError(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByProviderErr: errors.New("query error"),
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-provider", nil)
	w := httptest.NewRecorder()

	h.ByProvider(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var resp errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "failed to query provider metrics" {
		t.Errorf("error = %q, want %q", resp.Error, "failed to query provider metrics")
	}
}

func TestMetricsByProvider_NilResult(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByProviderData: nil,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-provider", nil)
	w := httptest.NewRecorder()

	h.ByProvider(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp []store.ProviderUsageStats
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp == nil {
		t.Error("resp should be empty slice, not nil")
	}
}

// SECTION: MetricsAdminHandler ByClient tests

func TestMetricsByClient_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-client", nil)
	w := httptest.NewRecorder()

	h.ByClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsByClient_HappyPath(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByClientData: []store.ClientUsageStats{
			{ClientID: "client-1", RequestCount: 100},
			{ClientID: "client-2", RequestCount: 50},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-client", nil)
	w := httptest.NewRecorder()

	h.ByClient(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp []store.ClientUsageStats
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if len(resp) != 2 {
		t.Errorf("len(resp) = %d, want 2", len(resp))
	}
}

func TestMetricsByClient_QueryError(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByClientErr: errors.New("query error"),
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-client", nil)
	w := httptest.NewRecorder()

	h.ByClient(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsByClient_NilResult(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByClientData: nil,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/by-client", nil)
	w := httptest.NewRecorder()

	h.ByClient(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp []store.ClientUsageStats
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp == nil {
		t.Error("resp should be empty slice, not nil")
	}
}

// SECTION: MetricsAdminHandler Cleanup tests

func TestMetricsCleanup_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsCleanup_DefaultDays(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 10,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["days"].(float64) != 90 {
		t.Errorf("days = %v, want 90", resp["days"])
	}
	deleted := resp["deleted"].(map[string]interface{})
	if deleted["usage_logs"].(float64) != 10 {
		t.Errorf("usage_logs deleted = %v, want 10", deleted["usage_logs"])
	}
}

func TestMetricsCleanup_CustomDays(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 5,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=30", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["days"].(float64) != 30 {
		t.Errorf("days = %v, want 30", resp["days"])
	}
}

func TestMetricsCleanup_InvalidDays(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 0,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=abc", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (invalid days should use default)", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["days"].(float64) != 90 {
		t.Errorf("days = %v, want 90 (default) for invalid input", resp["days"])
	}
}

func TestMetricsCleanup_NegativeDays(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 0,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=-5", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (negative days should use default)", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["days"].(float64) != 90 {
		t.Errorf("days = %v, want 90 (default) for negative input", resp["days"])
	}
}

func TestMetricsCleanup_ZeroDays(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 0,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=0", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (zero days should use default)", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["days"].(float64) != 90 {
		t.Errorf("days = %v, want 90 (default) for zero input", resp["days"])
	}
}

func TestMetricsCleanup_WithFallbackStore(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 10,
	}
	fb := &mockMetricsFallbackStore{
		deleteData: 5,
	}
	h := &MetricsAdminHandler{usage: m, fallbacks: fb}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=60", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	deleted := resp["deleted"].(map[string]interface{})
	if deleted["fallback_attempts"].(float64) != 5 {
		t.Errorf("fallback_attempts deleted = %v, want 5", deleted["fallback_attempts"])
	}
}

func TestMetricsCleanup_WithTraceStore(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 10,
	}
	tr := &mockMetricsTraceStore{
		deleteData: 3,
	}
	h := &MetricsAdminHandler{usage: m, traces: tr}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=45", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	deleted := resp["deleted"].(map[string]interface{})
	if deleted["trace_events"].(float64) != 3 {
		t.Errorf("trace_events deleted = %v, want 3", deleted["trace_events"])
	}
}

func TestMetricsCleanup_DeleteError(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanErr:  errors.New("delete error"),
		deleteOlderThanData: 0,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	// Should still succeed - delete errors are logged but not returned as failures
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d (delete error should be silently handled)", w.Code, http.StatusOK)
	}
}

func TestMetricsCleanup_AllStores(t *testing.T) {
	m := &mockMetricsUsageStore{
		deleteOlderThanData: 10,
	}
	fb := &mockMetricsFallbackStore{
		deleteData: 5,
	}
	tr := &mockMetricsTraceStore{
		deleteData: 3,
	}
	h := &MetricsAdminHandler{usage: m, fallbacks: fb, traces: tr}
	req := httptest.NewRequest(http.MethodDelete, "/admin/metrics/cleanup?days=30", nil)
	w := httptest.NewRecorder()

	h.Cleanup(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	deleted := resp["deleted"].(map[string]interface{})
	if deleted["usage_logs"].(float64) != 10 {
		t.Errorf("usage_logs = %v, want 10", deleted["usage_logs"])
	}
	if deleted["fallback_attempts"].(float64) != 5 {
		t.Errorf("fallback_attempts = %v, want 5", deleted["fallback_attempts"])
	}
	if deleted["trace_events"].(float64) != 3 {
		t.Errorf("trace_events = %v, want 3", deleted["trace_events"])
	}
}

// SECTION: MetricsAdminHandler RouterRoutes tests

func TestMetricsRouterRoutes_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/router-routes", nil)
	w := httptest.NewRecorder()

	h.RouterRoutes(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsRouterRoutes_HappyPath(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByRouterModeData: []store.RouterModeStats{
			{RouterMode: "auto", RequestCount: 50},
			{RouterMode: "direct", RequestCount: 30},
			{RouterMode: "smart", RequestCount: 20},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/router-routes", nil)
	w := httptest.NewRecorder()

	h.RouterRoutes(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	routes := resp["routes"].([]interface{})
	if len(routes) != 3 {
		t.Errorf("len(routes) = %d, want 3", len(routes))
	}
}

func TestMetricsRouterRoutes_QueryError(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByRouterModeErr: errors.New("query error"),
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/router-routes", nil)
	w := httptest.NewRecorder()

	h.RouterRoutes(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var resp errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "failed to query router routes" {
		t.Errorf("error = %q, want %q", resp.Error, "failed to query router routes")
	}
}

func TestMetricsRouterRoutes_NilResult(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryByRouterModeData: nil,
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/router-routes", nil)
	w := httptest.NewRecorder()

	h.RouterRoutes(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	routes := resp["routes"]
	if routes == nil {
		t.Error("routes should be empty slice, not nil")
	}
}

// SECTION: MetricsAdminHandler CopilotMetrics tests

func TestMetricsCopilot_UsageStoreNil(t *testing.T) {
	h := &MetricsAdminHandler{}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/copilot", nil)
	w := httptest.NewRecorder()

	h.CopilotMetrics(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
}

func TestMetricsCopilot_HappyPath(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryCopilotMetricsData: []store.CopilotRow{
			{ClientID: "client-1", ClientName: "Acme", Model: "claude-haiku-4.5", CopilotInitiator: "user", RequestCount: 10},
			{ClientID: "client-1", ClientName: "Acme", Model: "claude-sonnet-4.6", CopilotInitiator: "agent", RequestCount: 5},
			{ClientID: "client-2", ClientName: "Beta", Model: "copilot/o1-preview", CopilotInitiator: "user", RequestCount: 3},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/copilot", nil)
	w := httptest.NewRecorder()

	h.CopilotMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["unknown_request_count"].(float64) != 0 {
		t.Errorf("unknown_request_count = %v, want 0", resp["unknown_request_count"])
	}
	clients := resp["clients"].([]interface{})
	if len(clients) != 2 {
		t.Errorf("len(clients) = %d, want 2", len(clients))
	}
	models := resp["models"].([]interface{})
	if len(models) != 3 {
		t.Errorf("len(models) = %d, want 3", len(models))
	}
}

func TestMetricsCopilot_QueryError(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryCopilotMetricsErr: errors.New("query error"),
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/copilot", nil)
	w := httptest.NewRecorder()

	h.CopilotMetrics(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	var resp errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp.Error != "failed to query copilot metrics" {
		t.Errorf("error = %q, want %q", resp.Error, "failed to query copilot metrics")
	}
}

func TestMetricsCopilot_WithUnknownInitiators(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryCopilotMetricsData: []store.CopilotRow{
			{ClientID: "client-1", ClientName: "Acme", Model: "claude-haiku-4.5", CopilotInitiator: "unknown", RequestCount: 7},
		},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/copilot", nil)
	w := httptest.NewRecorder()

	h.CopilotMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["historical_exact"].(bool) != false {
		t.Errorf("historical_exact = %v, want false", resp["historical_exact"])
	}
	if resp["unknown_request_count"].(float64) != 7 {
		t.Errorf("unknown_request_count = %v, want 7", resp["unknown_request_count"])
	}
}

func TestMetricsCopilot_EmptyResult(t *testing.T) {
	m := &mockMetricsUsageStore{
		queryCopilotMetricsData: []store.CopilotRow{},
	}
	h := &MetricsAdminHandler{usage: m}
	req := httptest.NewRequest(http.MethodGet, "/admin/metrics/copilot", nil)
	w := httptest.NewRecorder()

	h.CopilotMetrics(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if resp["historical_exact"].(bool) != true {
		t.Errorf("historical_exact = %v, want true for empty result", resp["historical_exact"])
	}
}

// SECTION: copilotMultiplier helper tests

func TestCopilotMultiplier(t *testing.T) {
	cases := []struct {
		model string
		want  float64
	}{
		{"copilot/claude-haiku-4.5", 0.33},
		{"copilot/claude-sonnet-4.6", 1.0},
		{"copilot/claude-opus-4", 3.0},
		{"copilot/o1-preview", 5.0},
		{"copilot/gpt-5", 1.0},
		{"copilot/gemini-2.5-pro", 1.0},
		{"copilot/unknown-model", 1.0},
	}
	for _, tc := range cases {
		got := copilotMultiplier(tc.model)
		if got != tc.want {
			t.Errorf("copilotMultiplier(%q) = %v, want %v", tc.model, got, tc.want)
		}
	}
}

// SECTION: MetricsOverviewResponse JSON shape test

func TestMetricsOverviewResponse_JSONShape(t *testing.T) {
	resp := MetricsOverviewResponse{
		Period:       "24h",
		RequestCount: 100,
		ErrorCount:   5,
		FallbackRate: 0.15,
	}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal error: %v", err)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal error: %v", err)
	}
	if m["period"] != "24h" {
		t.Errorf("period = %v, want 24h", m["period"])
	}
	if m["request_count"] != float64(100) {
		t.Errorf("request_count = %v, want 100", m["request_count"])
	}
	if m["fallback_rate"] != 0.15 {
		t.Errorf("fallback_rate = %v, want 0.15", m["fallback_rate"])
	}
}
