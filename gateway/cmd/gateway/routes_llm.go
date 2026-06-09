package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/redis/go-redis/v9"
	"github.com/stables-dev/stables/gateway/internal/cache"
	"github.com/stables-dev/stables/gateway/internal/googlecloud"
	"github.com/stables-dev/stables/gateway/internal/handlers"
	"github.com/stables-dev/stables/gateway/internal/providers/copilot"
	"github.com/stables-dev/stables/gateway/internal/providers/minimaxmedia"
	"github.com/stables-dev/stables/gateway/internal/usage"
	"github.com/stables-dev/stables/gateway/plugins/ratelimit"
)

// registerProtectedRoutes registers LLM and modality routes requiring auth + rate limiting.
func registerProtectedRoutes(
	mux *http.ServeMux,
	llm *handlers.LLMHandler,
	authMW func(http.Handler) http.Handler,
	limiter *ratelimit.Limiter,
	usageLogger *usage.Logger,
	gateway *bifrost.Bifrost,
	modalityBYOK handlers.ModalityBYOKResolver,
) {
	protected := http.NewServeMux()

	protected.HandleFunc("POST /v1/chat/completions", llm.ChatCompletion)
	protected.HandleFunc("POST /v1/messages", llm.Messages)

	// OpenAI Responses API adapter
	responsesHandler := handlers.NewResponsesHandler(llm.ChatCompletion)
	protected.HandleFunc("POST /v1/responses", responsesHandler.Handle)

	// Non-chat modalities
	modality := handlers.NewModalityHandler(gateway, usageLogger)
	if modalityBYOK != nil {
		modality.SetBYOKResolver(modalityBYOK)
	}
	if googlecloud.IsAvailable() {
		modality.SetGoogleAudio(googlecloud.NewAudioClient(googlecloud.NewAuth()))
		log.Println("[stables] Google Cloud audio enabled (TTS/STT)")
	}
	if mmClient := minimaxmedia.New(minimaxmedia.Config{
		APIKey: os.Getenv("MINIMAX_API_KEY"),
	}); mmClient != nil {
		modality.SetMiniMaxMedia(mmClient)
		log.Println("[stables] MiniMax media enabled (TTS + image-01)")
	}
	protected.HandleFunc("POST /v1/audio/speech", modality.Speech)
	protected.HandleFunc("POST /v1/audio/transcriptions", modality.Transcription)
	protected.HandleFunc("POST /v1/embeddings", modality.Embedding)
	protected.HandleFunc("POST /v1/images/generations", modality.ImageGeneration)

	// Client self-service usage (behind auth, not admin-only)
	if usageStore != nil {
		usageAdmin := handlers.NewUsageAdminHandler(usageStore)
		protected.HandleFunc("GET /v1/usage/me", usageAdmin.MyUsage)
		protected.HandleFunc("GET /v1/usage/me/export", usageAdmin.MyUsageExportCSV)
	}

	mux.Handle("/v1/", authMW(limiter.Middleware(protected)))
}

// setupResponseCache configures Redis-backed response cache if REDIS_URL is set.
func setupResponseCache(redisURL string, llm *handlers.LLMHandler) *cache.ResponseCache {
	if redisURL == "" {
		log.Printf("REDIS_URL not set, response cache disabled")
		return nil
	}

	opts, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Printf("WARN: invalid REDIS_URL, response cache disabled: %v", err)
		return nil
	}

	redisClient := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := redisClient.Ping(ctx).Err(); err != nil {
		cancel()
		redisClient.Close()
		log.Printf("WARN: Redis not available, response cache disabled: %v", err)
		return nil
	}
	cancel()

	cacheTTL := 5 * time.Minute
	if ttl := os.Getenv("CACHE_TTL"); ttl != "" {
		if d, err := time.ParseDuration(ttl); err == nil {
			cacheTTL = d
		}
	}

	respCache := cache.New(redisClient, cacheTTL)
	llm.SetResponseCache(respCache)
	log.Printf("response cache enabled (Redis: %s, TTL: %s)", redisURL, cacheTTL)

	// Configure Copilot initiator store if registry has it
	if sub := llm.Registry().Get("copilot"); sub != nil {
		if cp, ok := sub.(*copilot.Provider); ok {
			cp.SetInitiatorStore(copilot.NewRedisInitiatorStore(redisClient))
			log.Printf("copilot initiator store enabled (Redis)")
		}
	}

	return respCache
}

// dashboardCSP is the Content-Security-Policy applied to all dashboard responses.
// Tight by default: same-origin scripts/styles, no plugins, no framing. Vite dev mode
// injects inline <style>, so 'unsafe-inline' on style-src is retained for runtime themes.
const dashboardCSP = "default-src 'self'; " +
	"script-src 'self' 'wasm-unsafe-eval'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"frame-ancestors 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'"

func setDashboardSecurityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", dashboardCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
}

// serveDashboardSPA serves the React dashboard SPA at /dashboard/.
func serveDashboardSPA(mux *http.ServeMux, dir string) {
	fs := http.Dir(dir)
	fileServer := http.FileServer(fs)

	mux.HandleFunc("/dashboard/", func(w http.ResponseWriter, r *http.Request) {
		setDashboardSecurityHeaders(w)
		path := strings.TrimPrefix(r.URL.Path, "/dashboard")
		if path == "" || path == "/" {
			http.ServeFile(w, r, dir+"/index.html")
			return
		}

		f, err := fs.Open(path)
		if err != nil {
			http.ServeFile(w, r, dir+"/index.html")
			return
		}
		f.Close()

		http.StripPrefix("/dashboard", fileServer).ServeHTTP(w, r)
	})
}

// makeCacheMetricsHandler creates cache metrics handler.
func makeCacheMetricsHandler(respCache *cache.ResponseCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if respCache == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"enabled": false})
			return
		}
		stats := respCache.GetStats()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"enabled": true,
			"hits":    stats.Hits,
			"misses":  stats.Misses,
			"sets":    stats.Sets,
			"ttl":     stats.TTL,
		})
	}
}
