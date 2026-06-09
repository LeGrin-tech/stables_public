package codex

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// token returns the current auth token, reading from file if needed.
func (p *Provider) token() string {
	if p.cfg.TokenFile == "" && p.cfg.CredentialsFile == "" {
		return p.cfg.APIKey
	}

	p.mu.RLock()
	if p.cachedToken != "" && time.Since(p.tokenReadAt) < p.cfg.CacheTTL {
		t := p.cachedToken
		p.mu.RUnlock()
		return t
	}
	p.mu.RUnlock()

	p.mu.Lock()
	defer p.mu.Unlock()

	// Double-check after acquiring write lock
	if p.cachedToken != "" && time.Since(p.tokenReadAt) < p.cfg.CacheTTL {
		return p.cachedToken
	}

	// Try JSON credentials file first (has account_id)
	if p.cfg.CredentialsFile != "" {
		if tok, acct := readCredentialsFile(p.cfg.CredentialsFile); tok != "" {
			p.cachedToken = tok
			p.accountID = acct
			p.tokenReadAt = time.Now()
			return p.cachedToken
		}
	}

	// Fall back to simple token file
	if p.cfg.TokenFile != "" {
		data, err := os.ReadFile(p.cfg.TokenFile)
		if err != nil {
			return p.cachedToken // return stale token on read error
		}
		p.cachedToken = strings.TrimSpace(string(data))
		if acct := extractAccountIDFromJWT(p.cachedToken); acct != "" {
			p.accountID = acct
		}
		p.tokenReadAt = time.Now()
		return p.cachedToken
	}

	return p.cachedToken
}

// getAccountID returns the cached account ID (thread-safe).
func (p *Provider) getAccountID() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.accountID
}

// readCredentialsFile reads a JSON credentials file in Codex CLI format.
// Format: { "auth_mode": "chatgpt", "tokens": { "access_token": "...", "account_id": "..." } }
func readCredentialsFile(path string) (token, accountID string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var creds struct {
		AuthMode string `json:"auth_mode"`
		Tokens   struct {
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
	}
	if json.Unmarshal(data, &creds) != nil {
		return "", ""
	}
	if creds.Tokens.AccessToken == "" {
		return "", ""
	}
	return creds.Tokens.AccessToken, creds.Tokens.AccountID
}

// extractAccountIDFromJWT decodes the JWT payload (no verification) to get account_id or
// the "https://api.openai.com/auth" claim's account_id.
func extractAccountIDFromJWT(jwt string) string {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims map[string]interface{}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	if id, ok := claims["account_id"].(string); ok && id != "" {
		return id
	}
	if auth, ok := claims["https://api.openai.com/auth"].(map[string]interface{}); ok {
		if id, ok := auth["account_id"].(string); ok {
			return id
		}
	}
	return ""
}
