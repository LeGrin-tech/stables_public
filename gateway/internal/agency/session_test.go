package agency

import (
	"fmt"
	"testing"
	"time"
)

func TestSessionStore_SaveAndGet(t *testing.T) {
	store := NewSessionStore()
	sess := &Session{ID: "s1", ClientID: "c1", Profile: "test", Status: "running", StartedAt: time.Now()}
	store.Save(sess)

	got, ok := store.Get("s1")
	if !ok {
		t.Fatal("session not found")
	}
	if got.ClientID != "c1" {
		t.Errorf("expected client c1, got %s", got.ClientID)
	}
}

func TestSessionStore_GetMissing(t *testing.T) {
	store := NewSessionStore()
	_, ok := store.Get("nonexistent")
	if ok {
		t.Error("expected not found")
	}
}

func TestSessionStore_ListAll(t *testing.T) {
	store := NewSessionStore()
	store.Save(&Session{ID: "s1", Status: "completed", StartedAt: time.Now()})
	store.Save(&Session{ID: "s2", Status: "running", StartedAt: time.Now()})
	store.Save(&Session{ID: "s3", Status: "completed", StartedAt: time.Now()})

	all := store.List("", "", 10)
	if len(all) != 3 {
		t.Errorf("expected 3 sessions, got %d", len(all))
	}
	// Most recent first
	if all[0].ID != "s3" {
		t.Errorf("expected s3 first, got %s", all[0].ID)
	}
}

func TestSessionStore_ListFilterByClient(t *testing.T) {
	store := NewSessionStore()
	store.Save(&Session{ID: "s1", ClientID: "c1", Status: "completed"})
	store.Save(&Session{ID: "s2", ClientID: "c2", Status: "completed"})
	store.Save(&Session{ID: "s3", ClientID: "c1", Status: "running"})

	filtered := store.List("c1", "", 10)
	if len(filtered) != 2 {
		t.Errorf("expected 2 sessions for c1, got %d", len(filtered))
	}
}

func TestSessionStore_ListFilterByStatus(t *testing.T) {
	store := NewSessionStore()
	store.Save(&Session{ID: "s1", Status: "completed"})
	store.Save(&Session{ID: "s2", Status: "running"})
	store.Save(&Session{ID: "s3", Status: "completed"})

	filtered := store.List("", "running", 10)
	if len(filtered) != 1 {
		t.Errorf("expected 1 running session, got %d", len(filtered))
	}
	if filtered[0].ID != "s2" {
		t.Errorf("expected s2, got %s", filtered[0].ID)
	}
}

func TestSessionStore_ListLimit(t *testing.T) {
	store := NewSessionStore()
	for i := 0; i < 10; i++ {
		store.Save(&Session{ID: fmt.Sprintf("s%d", i), Status: "completed"})
	}

	limited := store.List("", "", 3)
	if len(limited) != 3 {
		t.Errorf("expected 3 sessions, got %d", len(limited))
	}
}

func TestSessionStore_Cancel(t *testing.T) {
	store := NewSessionStore()
	store.Save(&Session{ID: "s1", Status: "running"})

	if !store.Cancel("s1") {
		t.Error("expected cancel to succeed")
	}

	sess, _ := store.Get("s1")
	if sess.Status != "cancelled" {
		t.Errorf("expected cancelled, got %s", sess.Status)
	}
	if sess.CompletedAt == nil {
		t.Error("expected CompletedAt to be set")
	}
}

func TestSessionStore_CancelNonRunning(t *testing.T) {
	store := NewSessionStore()
	store.Save(&Session{ID: "s1", Status: "completed"})

	if store.Cancel("s1") {
		t.Error("expected cancel of completed session to fail")
	}
}

func TestSessionStore_CancelMissing(t *testing.T) {
	store := NewSessionStore()
	if store.Cancel("nonexistent") {
		t.Error("expected cancel of missing session to fail")
	}
}
