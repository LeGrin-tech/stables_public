package models

import "time"

// Credential owner types.
const (
	CredentialOwnerHouse  = "house"
	CredentialOwnerClient = "client"
)

// ProviderAccount represents a set of credentials for a specific provider.
// The actual secret is stored in an environment variable referenced by EnvVarName.
type ProviderAccount struct {
	ID              int       `json:"id"`
	Provider        string    `json:"provider"`
	Label           string    `json:"label"`
	CredentialOwner string    `json:"credential_owner"`
	EnvVarName      string    `json:"env_var_name,omitempty"`
	IsActive        bool      `json:"is_active"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ClientProviderBinding maps a client + provider to a specific ProviderAccount.
// Only one binding per (client_id, provider) pair.
type ClientProviderBinding struct {
	ID                int       `json:"id"`
	ClientID          string    `json:"client_id"`
	Provider          string    `json:"provider"`
	ProviderAccountID int       `json:"provider_account_id"`
	CreatedAt         time.Time `json:"created_at"`
}
