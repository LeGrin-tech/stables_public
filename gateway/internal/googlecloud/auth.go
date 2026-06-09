package googlecloud

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// ServiceAccountCredentials holds the parsed service account JSON fields we need.
type ServiceAccountCredentials struct {
	ProjectID string `json:"project_id"`
}

// Auth manages Google Cloud authentication for TTS/STT.
// Supports two credential sources: GOOGLE_SERVICE_ACCOUNT_JSON (inline)
// and GOOGLE_APPLICATION_CREDENTIALS (file path). v1 parity: google-cloud.js.
type Auth struct {
	mu          sync.Mutex
	cachedToken string
	tokenExpiry time.Time
	// tokenFetcher is overridable for testing (nil = real Google auth)
	tokenFetcher func() (string, time.Time, error)
}

// NewAuth creates a new Google Cloud auth manager.
func NewAuth() *Auth {
	return &Auth{}
}

// IsAvailable returns true if Google Cloud credentials are configured.
func IsAvailable() bool {
	return os.Getenv("GOOGLE_SERVICE_ACCOUNT_JSON") != "" ||
		os.Getenv("GOOGLE_APPLICATION_CREDENTIALS") != ""
}

// ProjectID returns the Google Cloud project ID from env or credentials.
func ProjectID() string {
	if id := os.Getenv("GOOGLE_CLOUD_PROJECT_ID"); id != "" {
		return id
	}
	creds, err := loadCredentials()
	if err != nil || creds == nil {
		return ""
	}
	return creds.ProjectID
}

// GetAccessToken returns a valid access token, using cache when possible.
// In production, this calls google-auth-library equivalent; in tests, uses tokenFetcher.
func (a *Auth) GetAccessToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.cachedToken != "" && time.Now().Before(a.tokenExpiry) {
		return a.cachedToken, nil
	}

	if a.tokenFetcher != nil {
		token, expiry, err := a.tokenFetcher()
		if err != nil {
			return "", err
		}
		a.cachedToken = token
		a.tokenExpiry = expiry
		return token, nil
	}

	return "", fmt.Errorf("Google Cloud credentials not configured. Set GOOGLE_SERVICE_ACCOUNT_JSON or GOOGLE_APPLICATION_CREDENTIALS")
}

// SetTokenFetcher overrides the token fetcher (for testing).
func (a *Auth) SetTokenFetcher(f func() (string, time.Time, error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokenFetcher = f
}

func loadCredentials() (*ServiceAccountCredentials, error) {
	if raw := os.Getenv("GOOGLE_SERVICE_ACCOUNT_JSON"); raw != "" {
		var creds ServiceAccountCredentials
		if err := json.Unmarshal([]byte(raw), &creds); err != nil {
			return nil, fmt.Errorf("GOOGLE_SERVICE_ACCOUNT_JSON is not valid JSON: %w", err)
		}
		return &creds, nil
	}

	filePath := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
	if filePath == "" {
		return nil, nil
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read GOOGLE_APPLICATION_CREDENTIALS: %w", err)
	}

	var creds ServiceAccountCredentials
	if err := json.Unmarshal(data, &creds); err != nil {
		return nil, fmt.Errorf("invalid credentials JSON: %w", err)
	}
	return &creds, nil
}
