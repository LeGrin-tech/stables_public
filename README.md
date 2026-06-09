# Stables

Stables is a local-first LLM routing gateway with an operator dashboard. It exposes OpenAI-compatible API routes, routes requests across configured providers, records usage telemetry, and provides admin tools for clients, provider health, fallback behavior, and request analysis.

This mirror is prepared for public review and local development. It does not include production deployment material, private operational notes, generated artifacts, or local operator data.

## Features

- OpenAI-compatible chat, responses, streaming, and modality routes.
- Provider routing with health checks, fallback chains, circuit breaking, and concurrency limits.
- Client-aware auth, rate limiting, BYOK provider credentials, and usage tracking.
- PostgreSQL migrations for clients, usage logs, fallback attempts, routing config, and trace events.
- Redis-backed response cache when `REDIS_URL` is configured.
- React dashboard for overview metrics, providers, clients, requests, cache, errors, and smart routing.
- Local-only Docker Compose stack for gateway, PostgreSQL, and Redis.

## Architecture

```text
API clients
  -> Stables gateway (:8080)
     -> auth, rate limit, request normalization
     -> routing engine, provider health, fallback, circuit breaker
     -> provider adapters (OpenAI, Anthropic, Gemini, OpenRouter, Bedrock, OpenCode-compatible, Codex/Copilot-compatible endpoints, Minimax)
     -> usage, fallback, cache, and trace stores

Operator dashboard
  -> dashboard SPA (:5173 in dev, /dashboard in packaged builds)
  -> gateway /admin API

Storage
  -> PostgreSQL for durable client/config/usage data
  -> Redis for optional response cache
```

See `docs/ARCHITECTURE.md` for a concise component map.

## Quickstart

Prerequisites: Go 1.26+, Node.js 20+, npm, and optional Docker Compose.

```bash
cp .env.example .env
```

Edit `.env` and add only local development keys you want to test. Do not commit `.env`.

Start the gateway without durable storage:

```bash
set -a; . ./.env; set +a
go run ./gateway/cmd/gateway
```

Run the dashboard in another shell:

```bash
cd dashboard
npm ci
GATEWAY_PORT=8080 npm run dev
```

Smoke check:

```bash
curl http://localhost:8080/health
curl -H "Authorization: Bearer local-admin-key-change-me" http://localhost:8080/admin/providers
```

Run the local database/cache stack:

```bash
docker compose up --build
```

Run tests:

```bash
make test
npm --prefix dashboard run test:ui
```

## Configuration

Common local variables are documented in `.env.example`.

- `ADMIN_API_KEY`: local admin bearer token for `/admin` routes.
- `AUTH_MODE`: `closed` by default; `open` allows keyless local requests as a default client.
- `DATABASE_URL`: optional PostgreSQL connection string. Migrations run on startup when set.
- `REDIS_URL`: optional Redis connection string for response caching.
- `DASHBOARD_DIR`: optional built dashboard directory served by the gateway.
- Provider keys or endpoint variables: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`, `OPENROUTER_API_KEY`, `BEDROCK_AWS_PROFILE`, `AWS_REGION`, `OPENCODE_URL`, `CODEX_URL`, `COPILOT_URL`, `MINIMAX_API_KEY`.

Client seed examples are in `examples/clients-seed.example.json`. Use placeholders and local test keys only.

## Repository Layout

- `gateway/`: Go gateway, admin routes, providers, routing, auth, stores, and tests.
- `dashboard/`: React/Vite dashboard source and tests.
- `migrations/`: PostgreSQL schema migrations.
- `docs/`: public-safe architecture notes.
- `examples/`: sanitized local examples.

## License

All rights reserved. See `LICENSE`.
