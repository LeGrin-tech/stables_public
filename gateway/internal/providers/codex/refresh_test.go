package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// makeFakeJWT returns a JWT-shaped string whose payload contains the given exp claim.
// The signature is meaningless — we never verify it, we just parse the middle segment.
func makeFakeJWT(exp int64) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload, _ := json.Marshal(map[string]int64{"exp": exp})
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func TestJWTExp(t *testing.T) {
	want := time.Now().Add(24 * time.Hour).Unix()
	got := jwtExp(makeFakeJWT(want))
	if got.Unix() != want {
		t.Errorf("jwtExp = %d, want %d", got.Unix(), want)
	}
	if !jwtExp("not.a.jwt.at.all").IsZero() {
		t.Errorf("expected zero time for malformed jwt")
	}
	if !jwtExp("").IsZero() {
		t.Errorf("expected zero time for empty string")
	}
}

func TestLoadWriteCredFile_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	// File layout mimics openai/codex CLI output including an unknown field we must preserve.
	raw := `{
  "OPENAI_API_KEY": null,
  "auth_mode": "chatgpt",
  "tokens": {"access_token":"aaa","refresh_token":"rrr","account_id":"acc-1"},
  "future_field": "keepme"
}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cf, err := loadCredFile(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cf.Tokens.AccessToken != "aaa" || cf.Tokens.RefreshToken != "rrr" {
		t.Errorf("tokens roundtrip wrong: %+v", cf.Tokens)
	}
	cf.Tokens.AccessToken = "bbb"
	if err := writeCredFile(path, cf); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"future_field": "keepme"`) {
		t.Errorf("unknown field not preserved: %s", data)
	}
	if !strings.Contains(string(data), `"access_token": "bbb"`) {
		t.Errorf("updated access_token missing: %s", data)
	}
}

func TestExchangeRefreshToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "rrr" {
			t.Errorf("unexpected form: %v", r.Form)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"newA","refresh_token":"newR","id_token":"newI","expires_in":1800,"token_type":"Bearer"}`))
	}))
	defer srv.Close()

	// Point the exchange function at the test server by temporarily overriding the URL via request.
	// Easiest: do a direct POST like exchangeRefreshToken but against srv.URL.
	tr, err := exchangeRefreshTokenAt(context.Background(), srv.URL, "rrr")
	if err != nil {
		t.Fatalf("exchange: %v", err)
	}
	if tr.AccessToken != "newA" || tr.RefreshToken != "newR" {
		t.Errorf("unexpected tokens: %+v", tr)
	}
}
