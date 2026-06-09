package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stables-dev/stables/gateway/internal/agency"
)

func setupAgencyHandler() (*AgencyAdminHandler, *agency.SessionStore) {
	store := agency.NewSessionStore()
	store.Save(&agency.Session{ID: "s1", ClientID: "c1", Profile: "test", Status: "completed", StartedAt: time.Now(), StepsExecuted: 3})
	store.Save(&agency.Session{ID: "s2", ClientID: "c2", Profile: "test", Status: "running", StartedAt: time.Now(), StepsExecuted: 1})
	store.Save(&agency.Session{ID: "s3", ClientID: "c1", Profile: "tender", Status: "failed", StartedAt: time.Now()})
	return NewAgencyAdminHandler(store), store
}

func TestAgencyAdmin_ListSessions(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodGet, "/admin/agency/sessions", nil)
	w := httptest.NewRecorder()
	h.ListSessions(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var sessions []agency.Session
	json.Unmarshal(w.Body.Bytes(), &sessions)
	if len(sessions) != 3 {
		t.Errorf("expected 3 sessions, got %d", len(sessions))
	}
}

func TestAgencyAdmin_ListSessions_FilterByClient(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodGet, "/admin/agency/sessions?client_id=c1", nil)
	w := httptest.NewRecorder()
	h.ListSessions(w, req)

	var sessions []agency.Session
	json.Unmarshal(w.Body.Bytes(), &sessions)
	if len(sessions) != 2 {
		t.Errorf("expected 2 sessions for c1, got %d", len(sessions))
	}
}

func TestAgencyAdmin_ListSessions_FilterByStatus(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodGet, "/admin/agency/sessions?status=running", nil)
	w := httptest.NewRecorder()
	h.ListSessions(w, req)

	var sessions []agency.Session
	json.Unmarshal(w.Body.Bytes(), &sessions)
	if len(sessions) != 1 {
		t.Errorf("expected 1 running session, got %d", len(sessions))
	}
}

func TestAgencyAdmin_GetSession(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodGet, "/admin/agency/sessions/s1", nil)
	req.SetPathValue("id", "s1")
	w := httptest.NewRecorder()
	h.GetSession(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var sess agency.Session
	json.Unmarshal(w.Body.Bytes(), &sess)
	if sess.ID != "s1" {
		t.Errorf("expected s1, got %s", sess.ID)
	}
	if sess.StepsExecuted != 3 {
		t.Errorf("expected 3 steps, got %d", sess.StepsExecuted)
	}
}

func TestAgencyAdmin_GetSession_NotFound(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodGet, "/admin/agency/sessions/missing", nil)
	req.SetPathValue("id", "missing")
	w := httptest.NewRecorder()
	h.GetSession(w, req)

	if w.Code != 404 {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestAgencyAdmin_CancelSession(t *testing.T) {
	h, store := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodPost, "/admin/agency/sessions/s2/cancel", nil)
	req.SetPathValue("id", "s2")
	w := httptest.NewRecorder()
	h.CancelSession(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	sess, _ := store.Get("s2")
	if sess.Status != "cancelled" {
		t.Errorf("expected cancelled, got %s", sess.Status)
	}
}

func TestAgencyAdmin_CancelSession_NotRunning(t *testing.T) {
	h, _ := setupAgencyHandler()
	req := httptest.NewRequest(http.MethodPost, "/admin/agency/sessions/s1/cancel", nil)
	req.SetPathValue("id", "s1")
	w := httptest.NewRecorder()
	h.CancelSession(w, req)

	if w.Code != 409 {
		t.Errorf("expected 409, got %d", w.Code)
	}
}
