package main

import (
	"testing"
)

// TestModelFamily_Minimax verifies the modelFamily helper returns "minimax".
func TestModelFamily_Minimax(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"minimax", "minimax"},
		{"minimax-abcd", "minimax"},
		{"real-minimax", "minimax"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := modelFamily(tt.name)
			if got != tt.want {
				t.Errorf("modelFamily(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}
