package store

import (
	"fmt"
	"time"
)

// DeleteOlderThan removes usage log rows with created_at before the given cutoff.
// Returns the number of rows deleted.
func (s *UsageStore) DeleteOlderThan(cutoff time.Time) (int64, error) {
	res, err := s.db.Exec("DELETE FROM usage_logs WHERE created_at < $1", cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete old usage logs: %w", err)
	}
	return res.RowsAffected()
}

// Count returns the total number of usage log rows.
func (s *UsageStore) Count() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT COUNT(*) FROM usage_logs").Scan(&n)
	return n, err
}
