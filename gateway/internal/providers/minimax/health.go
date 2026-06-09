package minimax

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/stables-dev/stables/gateway/internal/providers"
)

const healthStateOK = "ok"
const statusReasonFmt = "status %d"

// Health performs a minimal chat completion request to verify the API is reachable and auth is valid.
// MiniMax has no /health endpoint — uses max_tokens=1 probe request instead.
func (p *Provider) Health(ctx context.Context) providers.HealthStatus {
	healthCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	probe := []byte(`{"model":"MiniMax-M2.5","max_tokens":1,"messages":[{"role":"user","content":"hi"}]}`)
	req, err := http.NewRequestWithContext(healthCtx, http.MethodPost, p.cfg.BaseURL+anthropicMessagesPath, bytes.NewReader(probe))
	if err != nil {
		return providers.HealthStatus{Status: "error", Reason: err.Error(), TransportState: "unreachable", LastChecked: time.Now()}
	}
	req.Header.Set(headerContentType, contentTypeJSON)
	req.Header.Set(headerXAPIKey, p.cfg.APIKey)

	start := time.Now()
	resp, err := p.client.Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		if isHealthTimeout(healthCtx, err) {
			return providers.HealthStatus{Status: "error", Reason: "health check timeout", LatencyMs: latency, TransportState: "timeout", LastChecked: time.Now()}
		}
		return providers.HealthStatus{Status: "error", Reason: err.Error(), LatencyMs: latency, TransportState: "unreachable", LastChecked: time.Now()}
	}
	defer resp.Body.Close()

	hs := providers.HealthStatus{LatencyMs: latency, LastChecked: time.Now()}

	switch {
	case resp.StatusCode == http.StatusOK:
		hs.Status = "healthy"
		hs.AuthState = healthStateOK
		hs.QuotaState = healthStateOK
		hs.TransportState = healthStateOK
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		hs.Status = "auth_expired"
		hs.AuthState = "expired"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	case resp.StatusCode == 429:
		hs.Status = "quota_exhausted"
		hs.QuotaState = "exhausted"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	default:
		hs.Status = "degraded"
		hs.TransportState = "degraded"
		hs.Reason = fmt.Sprintf(statusReasonFmt, resp.StatusCode)
	}
	return hs
}

func isHealthTimeout(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
