package store

import (
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/db"
	"github.com/stables-dev/stables/gateway/internal/models"
)

func skipIfNoDB(t *testing.T) *sql.DB {
	t.Helper()
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set")
	}
	conn, err := db.Connect(dbURL)
	if err != nil {
		t.Skipf("DB not available: %v", err)
	}
	if err := db.RunMigrations(conn, "../../../../migrations"); err != nil {
		t.Skipf("migrations failed: %v", err)
	}
	// Clean usage_logs for test isolation
	conn.Exec("DELETE FROM usage_logs WHERE client_id = 'retention-test'")
	t.Cleanup(func() {
		conn.Exec("DELETE FROM usage_logs WHERE client_id = 'retention-test'")
		conn.Close()
	})
	return conn
}

func TestDeleteOlderThan(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	now := time.Now()

	// Insert an old log (100 days ago)
	old := &models.UsageLog{
		RequestID:      "retention-old",
		ClientID:       "retention-test",
		ProviderUsed:   "test",
		ModelRequested: "test",
	}
	if err := s.Insert(old); err != nil {
		t.Fatalf("insert old: %v", err)
	}
	// Backdate it
	_, err := conn.Exec("UPDATE usage_logs SET created_at = $1 WHERE request_id = $2",
		now.Add(-100*24*time.Hour), "retention-old")
	if err != nil {
		t.Fatalf("backdate: %v", err)
	}

	// Insert a recent log
	recent := &models.UsageLog{
		RequestID:      "retention-recent",
		ClientID:       "retention-test",
		ProviderUsed:   "test",
		ModelRequested: "test",
	}
	if err := s.Insert(recent); err != nil {
		t.Fatalf("insert recent: %v", err)
	}

	// Delete logs older than 90 days
	cutoff := now.Add(-90 * 24 * time.Hour)
	deleted, err := s.DeleteOlderThan(cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1", deleted)
	}

	// Verify only the recent log remains
	var count int
	err = conn.QueryRow("SELECT COUNT(*) FROM usage_logs WHERE client_id = 'retention-test'").Scan(&count)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Errorf("remaining = %d, want 1", count)
	}
}

func TestDeleteOlderThan_NothingToDelete(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	recent := &models.UsageLog{
		RequestID:      "retention-fresh",
		ClientID:       "retention-test",
		ProviderUsed:   "test",
		ModelRequested: "test",
	}
	if err := s.Insert(recent); err != nil {
		t.Fatalf("insert: %v", err)
	}

	cutoff := time.Now().Add(-90 * 24 * time.Hour)
	deleted, err := s.DeleteOlderThan(cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 0 {
		t.Errorf("deleted = %d, want 0", deleted)
	}
}

func TestRetentionRunner_StopBeforeStart(t *testing.T) {
	r := NewRetentionRunner(nil, nil, 90*24*time.Hour, time.Hour)
	r.Stop() // should not panic
}

func TestRetentionRunner_StartStop(t *testing.T) {
	conn := skipIfNoDB(t)
	s := NewUsageStore(conn)

	r := NewRetentionRunner(s, nil, 90*24*time.Hour, 50*time.Millisecond)
	r.Start()
	time.Sleep(100 * time.Millisecond)
	r.Stop()
}
