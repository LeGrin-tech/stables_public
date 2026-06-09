package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/stables-dev/stables/gateway/internal/models"
)

type contextKey string

const clientContextKey contextKey = "client"

// AdminClientID is the fixed sentinel UUID used for requests authenticated via
// ADMIN_API_KEY. It is not a real client row, so usage logging must translate
// it to NULL rather than writing this sentinel into usage_logs.client_id.
const AdminClientID = "00000000-0000-0000-0000-000000000001"

// DefaultClientID is the fixed sentinel UUID used for keyless requests when
// auth mode is fail-open. Same NULL-logging rationale as AdminClientID.
const DefaultClientID = "00000000-0000-0000-0000-000000000000"

// IsSystemClient reports whether the client is a sentinel/system client (admin or
// default fail-open). System clients have no row in the clients table, so their
// IDs must never be written to usage_logs.client_id (FK constraint).
func IsSystemClient(c *models.Client) bool {
	if c == nil {
		return true
	}
	return c.ID == AdminClientID || c.ID == DefaultClientID
}

// ClientFromContext retrieves the authenticated client from the request context.
func ClientFromContext(ctx context.Context) (*models.Client, bool) {
	c, ok := ctx.Value(clientContextKey).(*models.Client)
	return c, ok
}

// WithClient injects a client into the context. Used for testing and internal routing.
func WithClient(ctx context.Context, c *models.Client) context.Context {
	return context.WithValue(ctx, clientContextKey, c)
}

// ClientLookup resolves an API key hash to a client. Implementations may
// hit the database, a cache, or both.
type ClientLookup interface {
	LookupByKeyHash(ctx context.Context, hash string) (*models.Client, error)
}

// DefaultClient is injected for keyless requests when auth mode is "open".
var DefaultClient = &models.Client{
	ID:       DefaultClientID,
	Name:     "DEFAULT_CLIENT",
	IsActive: true,
}

// Middleware returns HTTP middleware that validates Bearer tokens.
// adminKey may be a single bearer or a comma-separated list — any exact match
// grants admin access without DB lookup. Empty string disables admin shortcut.
// If failOpen is true, requests without Authorization get DEFAULT_CLIENT context.
func Middleware(lookup ClientLookup, adminKey string, hashFn func(string) string, opts ...Option) func(http.Handler) http.Handler {
	cfg := config{}
	for _, o := range opts {
		o(&cfg)
	}

	adminKeys := splitAdminKeys(adminKey)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := extractBearer(r)
			if !ok {
				if cfg.failOpen {
					ctx := context.WithValue(r.Context(), clientContextKey, DefaultClient)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
				return
			}

			// Admin key shortcut — any exact match across the CSV list.
			if matchesAdminKey(token, adminKeys) {
				adminClient := &models.Client{
					ID:       AdminClientID,
					Name:     "Admin",
					IsActive: true,
				}
				ctx := context.WithValue(r.Context(), clientContextKey, adminClient)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			hash := hashFn(token)
			client, err := lookup.LookupByKeyHash(r.Context(), hash)
			if err != nil || client == nil {
				writeError(w, http.StatusUnauthorized, "invalid API key")
				return
			}

			if !client.IsActive {
				writeError(w, http.StatusForbidden, "client deactivated")
				return
			}

			ctx := context.WithValue(r.Context(), clientContextKey, client)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Option configures the auth middleware.
type Option func(*config)

type config struct {
	failOpen bool
}

// WithFailOpen enables fail-open mode: keyless requests get DEFAULT_CLIENT.
func WithFailOpen() Option {
	return func(c *config) { c.failOpen = true }
}

// splitAdminKeys accepts a single key or a comma/whitespace-separated list
// and returns trimmed non-empty entries. Duplicate keys are kept as-is —
// equality is all that matters at request time.
func splitAdminKeys(raw string) []string {
	if raw == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func matchesAdminKey(token string, keys []string) bool {
	for _, k := range keys {
		if token == k {
			return true
		}
	}
	return false
}

func extractBearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", false
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}

type errorResponse struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(errorResponse{Error: msg})
}
