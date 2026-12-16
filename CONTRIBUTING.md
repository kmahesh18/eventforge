# Contributing to EventForge

Thank you for your interest in EventForge!

## Development Workflow
1. Fork and clone the repository.
2. Run `make setup` to generate local `.env` credentials and install dependencies.
3. Run `make dev` to launch PostgreSQL, RabbitMQ, API, Publisher, Worker, and Web locally.
4. Make focused changes with accompanying tests.
5. Verify everything before opening a PR:
   ```bash
   make lint
   make test-race
   cd apps/web && pnpm test && pnpm build
   ```

## Coding Standards
- **Go**: Idiomatic Go, `slog` structured logging, explicit error handling, `sqlc` for SQL queries, zero data races under `go test -race ./...`.
- **Frontend**: Strict TypeScript, warm editorial design tokens in `apps/web/src/index.css`, accessible focus states, `prefers-reduced-motion` support.
- **SQL**: Every schema change must be a new versioned Goose migration in `backend/db/migrations/`.
