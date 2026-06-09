package models

import "testing"

func TestCredentialOwnerConstants(t *testing.T) {
	if CredentialOwnerHouse != "house" {
		t.Errorf("expected 'house', got %q", CredentialOwnerHouse)
	}
	if CredentialOwnerClient != "client" {
		t.Errorf("expected 'client', got %q", CredentialOwnerClient)
	}
}

func TestProviderAccount_ZeroValue(t *testing.T) {
	var a ProviderAccount
	if a.IsActive {
		t.Error("zero-value should not be active")
	}
	if a.Provider != "" {
		t.Error("zero-value provider should be empty")
	}
}

func TestClientProviderBinding_ZeroValue(t *testing.T) {
	var b ClientProviderBinding
	if b.ProviderAccountID != 0 {
		t.Error("zero-value account ID should be 0")
	}
}
