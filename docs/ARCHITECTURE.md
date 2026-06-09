# Architecture

Stables is split into a Go gateway, a React dashboard, and optional local storage services.

## Gateway

The gateway owns request intake, authentication, routing, provider adapters, observability, and admin APIs.

Key packages:

- `gateway/cmd/gateway`: process startup, route registration, storage wiring, provider registration, cache setup.
- `gateway/internal/handlers`: OpenAI-compatible API handlers, admin handlers, modality handlers, dashboard APIs.
- `gateway/internal/routing`: fallback chains, quota tracking, provider health composition, circuit breaking, smart routing support.
- `gateway/internal/providers`: provider registry and compatible provider adapters.
- `gateway/internal/store`: PostgreSQL-backed client, usage, fallback, provider-account, and trace stores.
- `gateway/plugins`: auth and rate-limit middleware.

## Dashboard

The dashboard is a Vite/React application under `dashboard/`. In development it proxies `/admin`, `/v1`, and `/health` to the gateway. Packaged builds are served by the gateway when `DASHBOARD_DIR` points to the built `dist` directory.

## Storage

PostgreSQL is optional for local experiments but required for durable clients, provider account records, usage analytics, fallback attempts, and trace events. Redis is optional and enables response caching.

## Request Flow

```text
client request
  -> auth middleware
  -> rate limiter
  -> request normalization
  -> routing engine
  -> selected provider adapter
  -> fallback/circuit breaker when needed
  -> response streaming or JSON response
  -> usage/fallback/trace recording
```

## Public Mirror Boundaries

This mirror intentionally omits production topology, deployment notes, local scanner output, generated graph data, private client seeds, and operator-specific planning documents.
