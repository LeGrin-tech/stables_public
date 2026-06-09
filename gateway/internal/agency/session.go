package agency

import (
	"sync"
	"time"
)

// Session tracks a single agency loop execution.
type Session struct {
	ID            string     `json:"id"`
	ClientID      string     `json:"client_id"`
	Profile       string     `json:"profile"`
	Task          string     `json:"task"`
	Status        string     `json:"status"` // running, completed, failed, cancelled
	StepsExecuted int        `json:"steps_executed"`
	Result        *Result    `json:"result,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	CompletedAt   *time.Time `json:"completed_at,omitempty"`
}

// SessionStore is an in-memory store for agency sessions.
// Will be replaced with DB-backed store when persistence is needed.
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	order    []string // insertion order for listing
}

// NewSessionStore creates an empty session store.
func NewSessionStore() *SessionStore {
	return &SessionStore{
		sessions: make(map[string]*Session),
	}
}

// Save stores or updates a session.
func (s *SessionStore) Save(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.sessions[sess.ID]; !exists {
		s.order = append(s.order, sess.ID)
	}
	s.sessions[sess.ID] = sess
}

// Get returns a session by ID.
func (s *SessionStore) Get(id string) (*Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

// List returns recent sessions, optionally filtered.
func (s *SessionStore) List(clientID, status string, limit int) []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 || limit > 100 {
		limit = 20
	}

	var result []*Session
	// Iterate in reverse order (most recent first)
	for i := len(s.order) - 1; i >= 0 && len(result) < limit; i-- {
		sess := s.sessions[s.order[i]]
		if clientID != "" && sess.ClientID != clientID {
			continue
		}
		if status != "" && sess.Status != status {
			continue
		}
		result = append(result, sess)
	}
	return result
}

// Cancel marks a running session as cancelled.
func (s *SessionStore) Cancel(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok || sess.Status != "running" {
		return false
	}
	sess.Status = "cancelled"
	now := time.Now()
	sess.CompletedAt = &now
	return true
}
