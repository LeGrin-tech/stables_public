package handlers

import (
	"fmt"
	"log"
	"net/http"

	"github.com/stables-dev/stables/gateway/internal/store"
	"github.com/stables-dev/stables/gateway/plugins/auth"
)

// BudgetChecker enforces per-client monthly spend limits.
// Nil-safe: if usageStore is nil, all requests pass.
type BudgetChecker struct {
	usageStore *store.UsageStore
}

// NewBudgetChecker creates a budget checker backed by the given usage store.
func NewBudgetChecker(usageStore *store.UsageStore) *BudgetChecker {
	if usageStore == nil {
		return nil
	}
	return &BudgetChecker{usageStore: usageStore}
}

// Check returns true if the request should proceed, false if budget is exceeded.
// Sets X-Budget-Used and X-Budget-Limit headers on the response.
// Writes a 429 error response and returns false if budget is exceeded.
func (b *BudgetChecker) Check(w http.ResponseWriter, r *http.Request) bool {
	if b == nil {
		return true
	}

	client, ok := auth.ClientFromContext(r.Context())
	if !ok || client.CostLimitMonthlyUSD <= 0 {
		return true // No client or no budget limit = unlimited
	}

	spent, err := b.usageStore.MonthlySpend(client.ID)
	if err != nil {
		log.Printf("WARN: budget check failed for client %s: %v", client.ID, err)
		return true // Fail open — don't block on query errors
	}

	w.Header().Set("X-Budget-Used", fmt.Sprintf("%.4f", spent))
	w.Header().Set("X-Budget-Limit", fmt.Sprintf("%.2f", client.CostLimitMonthlyUSD))

	if spent >= client.CostLimitMonthlyUSD {
		writeJSON(w, http.StatusTooManyRequests, map[string]interface{}{
			"error": map[string]interface{}{
				"message":          fmt.Sprintf("Monthly budget exceeded ($%.2f / $%.2f)", spent, client.CostLimitMonthlyUSD),
				"type":             "budget_exceeded",
				"remaining_budget": 0,
			},
		})
		return false
	}

	return true
}
