package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SECTION: OAuth refresh loop
//
// The ChatGPT-backed Codex subscription uses a short-lived access_token
// (~28d but sometimes minutes when issued during migration) alongside a
// long-lived refresh_token. When the access_token expires the upstream
// returns 401 { code: "token_expired" } and every attempt fails until
// someone manually re-logs in.
//
// This file implements the same refresh flow the official openai/codex Rust
// CLI uses: POST to auth.openai.com/oauth/token with grant_type=refresh_token
// and the published Codex CLI client_id. On success we overwrite the
// credentials file atomically and update the in-memory cache.

const (
	codexOAuthTokenURL = "https://auth.openai.com/oauth/token"
	codexOAuthClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
	codexOAuthScope    = "openid profile email offline_access"
	// refreshBuffer — refresh this long before expiry; leaves headroom for
	// upstream clock drift and a slow refresh network hop.
	refreshBuffer = 10 * time.Minute
	// refreshCheckInterval — how often the loop wakes up to look at expiry.
	// Short enough that a clock that jumps forward (VM resume) won't ship
	// an expired token; long enough to not pointlessly spin.
	refreshCheckInterval = 5 * time.Minute
)

// credFile is the on-disk layout of ~/.codex/auth.json; only the fields we
// touch are modelled so we don't clobber anything the CLI adds later.
type credFile struct {
	OpenAIAPIKey *string                `json:"OPENAI_API_KEY,omitempty"`
	AuthMode     string                 `json:"auth_mode"`
	Tokens       credTokens             `json:"tokens"`
	LastRefresh  string                 `json:"last_refresh,omitempty"`
	Extra        map[string]interface{} `json:"-"` // preserved verbatim on write
}

type credTokens struct {
	IDToken      string `json:"id_token,omitempty"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id,omitempty"`
}

// StartRefreshLoop starts a background goroutine that keeps the access token
// fresh on the configured credentials file. Safe to call at most once per
// provider; bails out immediately if no credentials file is configured.
func (p *Provider) StartRefreshLoop(ctx context.Context) {
	if p.cfg.CredentialsFile == "" {
		return
	}
	go p.refreshLoop(ctx)
}

func (p *Provider) refreshLoop(ctx context.Context) {
	log.Printf("[codex] refresh loop started check_interval=%s buffer=%s provider=%s credentials_file=%s", refreshCheckInterval, refreshBuffer, p.Name(), p.cfg.CredentialsFile)
	// Best-effort refresh at startup if the file is already near or past exp.
	if err := p.maybeRefresh(ctx); err != nil {
		log.Printf("[codex] initial token refresh failed: %v", err)
	}
	t := time.NewTicker(refreshCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := p.maybeRefresh(ctx); err != nil {
				log.Printf("[codex] token refresh failed: %v", err)
			}
		}
	}
}

// maybeRefresh reads the credentials file, checks the access_token's `exp`
// claim, and refreshes if within the refresh buffer. Writes the new tokens
// back to disk and into the provider cache.
func (p *Provider) maybeRefresh(ctx context.Context) error {
	path := p.cfg.CredentialsFile
	cur, err := loadCredFile(path)
	if err != nil {
		return fmt.Errorf("load creds: %w", err)
	}
	if cur.Tokens.RefreshToken == "" {
		return fmt.Errorf("refresh_token missing in %s", path)
	}
	exp := jwtExp(cur.Tokens.AccessToken)
	remaining := time.Until(exp)
	willRefresh := exp.IsZero() || remaining <= refreshBuffer
	log.Printf("[codex] token_check exp=%s remaining=%s will_refresh=%v", exp.Format(time.RFC3339), remaining, willRefresh)
	if !willRefresh {
		return nil // still fresh
	}

	newTokens, err := exchangeRefreshToken(ctx, cur.Tokens.RefreshToken)
	if err != nil {
		return fmt.Errorf("exchange refresh_token: %w", err)
	}
	cur.Tokens.AccessToken = newTokens.AccessToken
	if newTokens.RefreshToken != "" {
		cur.Tokens.RefreshToken = newTokens.RefreshToken
	}
	if newTokens.IDToken != "" {
		cur.Tokens.IDToken = newTokens.IDToken
	}
	cur.LastRefresh = time.Now().UTC().Format(time.RFC3339)
	if err := writeCredFile(path, cur); err != nil {
		return fmt.Errorf("write creds: %w", err)
	}

	p.mu.Lock()
	p.cachedToken = cur.Tokens.AccessToken
	if cur.Tokens.AccountID != "" {
		p.accountID = cur.Tokens.AccountID
	} else if acct := extractAccountIDFromJWT(cur.Tokens.AccessToken); acct != "" {
		p.accountID = acct
	}
	p.tokenReadAt = time.Now()
	p.mu.Unlock()

	log.Printf("[codex] access_token refreshed (exp=%s)", jwtExp(cur.Tokens.AccessToken).Format(time.RFC3339))
	return nil
}

// SECTION: OAuth helpers

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

func exchangeRefreshToken(ctx context.Context, refreshToken string) (*tokenResponse, error) {
	return exchangeRefreshTokenAt(ctx, codexOAuthTokenURL, refreshToken)
}

func exchangeRefreshTokenAt(ctx context.Context, endpoint, refreshToken string) (*tokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", codexOAuthClientID)
	form.Set("scope", codexOAuthScope)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("oauth %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tr tokenResponse
	if err := json.Unmarshal(body, &tr); err != nil {
		return nil, fmt.Errorf("decode oauth: %w", err)
	}
	if tr.AccessToken == "" {
		return nil, fmt.Errorf("oauth response missing access_token")
	}
	return &tr, nil
}

// SECTION: credentials file I/O

func loadCredFile(path string) (*credFile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// Unmarshal twice: once into the typed struct, once into a map so we can
	// preserve unknown fields on write.
	var typed credFile
	if err := json.Unmarshal(data, &typed); err != nil {
		return nil, err
	}
	var raw map[string]interface{}
	_ = json.Unmarshal(data, &raw)
	// Strip the fields we manage so Extra only carries what we don't model.
	delete(raw, "OPENAI_API_KEY")
	delete(raw, "auth_mode")
	delete(raw, "tokens")
	delete(raw, "last_refresh")
	typed.Extra = raw
	return &typed, nil
}

func writeCredFile(path string, cf *credFile) error {
	out := map[string]interface{}{}
	for k, v := range cf.Extra {
		out[k] = v
	}
	if cf.OpenAIAPIKey != nil {
		out["OPENAI_API_KEY"] = *cf.OpenAIAPIKey
	}
	if cf.AuthMode != "" {
		out["auth_mode"] = cf.AuthMode
	}
	out["tokens"] = cf.Tokens
	if cf.LastRefresh != "" {
		out["last_refresh"] = cf.LastRefresh
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	// Atomic replace: write to temp, then rename.
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".auth.tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// jwtExp returns the `exp` claim as a time (zero if unreadable).
func jwtExp(jwt string) time.Time {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var c struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &c); err != nil || c.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(c.Exp, 0)
}
