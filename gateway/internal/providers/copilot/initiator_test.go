package copilot

import (
	"context"
	"testing"
)

func TestInMemoryInitiatorStore(t *testing.T) {
	s := NewInMemoryInitiatorStore()
	ctx := context.Background()
	clientID := "test-client"

	// 1. First call must be user
	res, _ := s.GetAndRecord(ctx, clientID, "agent")
	if res != "user" {
		t.Errorf("first call: expected user, got %s", res)
	}

	// 2. Next call follows detected logic
	res, _ = s.GetAndRecord(ctx, clientID, "agent")
	if res != "agent" {
		t.Errorf("second call (detected agent): expected agent, got %s", res)
	}

	// 3. User reset
	res, _ = s.GetAndRecord(ctx, clientID, "user")
	if res != "user" {
		t.Errorf("third call (detected user): expected user, got %s", res)
	}

	// 4. Test limit: 10 agents, 11th should be user
	// We already had one agent call (step 2) and then a user call (step 3) which reset.
	for i := 1; i <= 10; i++ {
		res, _ = s.GetAndRecord(ctx, clientID, "agent")
		if res != "agent" {
			t.Errorf("call %d: expected agent, got %s", i, res)
		}
	}

	// 11th call should be user
	res, _ = s.GetAndRecord(ctx, clientID, "agent")
	if res != "user" {
		t.Errorf("11th consecutive agent call: expected user, got %s", res)
	}

	// 12th call should be agent again
	res, _ = s.GetAndRecord(ctx, clientID, "agent")
	if res != "agent" {
		t.Errorf("12th call: expected agent, got %s", res)
	}
}

func TestInitiatorStateIsolation(t *testing.T) {
	s := NewInMemoryInitiatorStore()
	ctx := context.Background()

	// Client A: first call
	resA, _ := s.GetAndRecord(ctx, "clientA", "agent")
	if resA != "user" {
		t.Errorf("clientA first call: expected user, got %s", resA)
	}

	// Client B: first call
	resB, _ := s.GetAndRecord(ctx, "clientB", "agent")
	if resB != "user" {
		t.Errorf("clientB first call: expected user, got %s", resB)
	}

	// Client A: second call
	resA, _ = s.GetAndRecord(ctx, "clientA", "agent")
	if resA != "agent" {
		t.Errorf("clientA second call: expected agent, got %s", resA)
	}
}
