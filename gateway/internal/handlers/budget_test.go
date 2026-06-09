package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stables-dev/stables/gateway/internal/models"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

func TestBudgetChecker_NilSafe(t *testing.T) {
	var b *BudgetChecker
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	w := httptest.NewRecorder()
	if !b.Check(w, req) {
		t.Error("nil BudgetChecker should always pass")
	}
}

func TestBudgetChecker_NoClient(t *testing.T) {
	b := &BudgetChecker{} // no usage store, but not nil
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	w := httptest.NewRecorder()
	if !b.Check(w, req) {
		t.Error("should pass when no client in context")
	}
}

func TestBudgetChecker_NoBudgetLimit(t *testing.T) {
	b := &BudgetChecker{}
	client := &models.Client{ID: "test-client", CostLimitMonthlyUSD: 0}
	ctx := auth.WithClient(context.Background(), client)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	if !b.Check(w, req) {
		t.Error("should pass when budget limit is 0 (unlimited)")
	}
}
