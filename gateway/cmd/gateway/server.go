package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	defaultPort     = "8080"
	readTimeout     = 10 * time.Second
	idleTimeout     = 60 * time.Second
	shutdownTimeout = 10 * time.Second
)

// newServer creates a configured HTTP server.
func newServer(mux *http.ServeMux, port string) *http.Server {
	if port == "" {
		port = defaultPort
	}

	return &http.Server{
		Addr:        ":" + port,
		Handler:     mux,
		ReadTimeout: readTimeout,
		// Do not set WriteTimeout globally: Go applies it to the entire
		// response write duration, so long-lived SSE/streaming LLM responses
		// get cut off even while bytes are still flowing. Streaming handlers
		// enforce their own idle/provider deadlines instead.
		IdleTimeout: idleTimeout,
	}
}

// serve starts the HTTP server and handles graceful shutdown.
func serve(srv *http.Server) {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("llm-router starting on :%s (bifrost core active)", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("shutdown: %v", err)
	}
	fmt.Println("stopped")
}
