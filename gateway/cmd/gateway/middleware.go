package main

import (
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/auth"
	"github.com/stables-dev/stables/gateway/internal/store"
	pluginauth "github.com/stables-dev/stables/gateway/plugins/auth"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// newAuthMiddleware creates the auth middleware with configured options.
// AUTH_MODE=open enables fail-open (keyless → DEFAULT_CLIENT); default is closed (401).
func newAuthMiddleware(clientStore *store.ClientStore, adminKey string) func(http.Handler) http.Handler {
	var authOpts []pluginauth.Option
	if strings.EqualFold(os.Getenv("AUTH_MODE"), "open") {
		authOpts = append(authOpts, pluginauth.WithFailOpen())
		log.Println("auth mode: open (keyless requests get DEFAULT_CLIENT)")
	}
	return pluginauth.Middleware(clientStore, adminKey, auth.HashAPIKey, authOpts...)
}

// newRateLimiter creates a new rate limiter instance.
func newRateLimiter() *ratelimit.Limiter {
	return ratelimit.New()
}
