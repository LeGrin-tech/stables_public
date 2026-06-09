package main

import (
	"net/http"
	"testing"
	"time"
)

func TestNewServer_WriteTimeoutDisabled(t *testing.T) {
	srv := newServer(http.NewServeMux(), "8081")
	if srv.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout = %v, want 0 for long-lived SSE streams", srv.WriteTimeout)
	}
}

func TestNewServer_ReadAndIdleTimeoutsPreserved(t *testing.T) {
	srv := newServer(http.NewServeMux(), "8081")
	if srv.ReadTimeout != 10*time.Second {
		t.Fatalf("ReadTimeout = %v, want 10s", srv.ReadTimeout)
	}
	if srv.IdleTimeout != 60*time.Second {
		t.Fatalf("IdleTimeout = %v, want 60s", srv.IdleTimeout)
	}
}

func TestNewServer_DefaultPort(t *testing.T) {
	srv := newServer(http.NewServeMux(), "")
	if srv.Addr != ":8080" {
		t.Fatalf("Addr = %q, want :8080", srv.Addr)
	}
}
