# Contributing

## Development Workflow

1. Create a branch for a focused change.
2. Copy `.env.example` to `.env` and use local-only credentials.
3. Run `make test` for gateway checks.
4. Run `npm --prefix dashboard run test:ui` for dashboard checks.
5. Keep docs and examples public-safe. Do not commit `.env`, logs, dumps, credentials, or production topology.

## Code Style

- Keep changes small and directly related to the issue.
- Prefer explicit routing/auth behavior over implicit fallback.
- Add tests for routing, auth, persistence, and dashboard data normalization changes.
- Use placeholder values in examples and documentation.

## Reporting Issues

Include reproduction steps, expected behavior, actual behavior, and relevant local logs with secrets redacted.
