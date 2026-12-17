**English** · [Português](README.pt-BR.md)

# fotografia.app

A personal app to upload, organize and share photos kept in a private Backblaze B2 bucket. One Go binary serves the API and the web app, and the metadata lives in a single SQLite file. It is a sibling of gastos.app and shares its stack, layout and deploy.

The design is in [docs/superpowers/specs/2026-12-14-fotografia-design.md](docs/superpowers/specs/2026-12-14-fotografia-design.md).

## Status

Walking skeleton: sign in as the one admin, an empty Galeria with the five destinations (Galeria, Fotos, Álbuns, Links, Lixeira), Ajustes through the avatar, and `GET /healthz`. Uploads, albums, links and the trash come in later tasks. Fotos is every photo in one timeline by day, with filters (dates, camera, lens, type, favorites) kept in the URL.

## Stack

- Go (1.27 or later), `net/http` with the Go 1.22+ router, `log/slog`
- SQLite through `modernc.org/sqlite` (pure Go, no CGO)
- Sessions in an httpOnly cookie, passwords hashed with bcrypt
- Web app: React, Vite and TypeScript, in `web/`

## Layout

```text
cmd/fotografia/    main: config, database, server and background jobs
internal/api/      HTTP wiring and middleware; auth for the session; httpx for the shared plumbing
internal/config/   environment variables (FOTOGRAFIA_*)
internal/db/       schema.sql, migrations, opening and backing up the database
internal/events/   event bus behind SSE
web/               web app (web/dist is embedded in the binary)
docs/              design docs, operations, security and decisions
```

## Running

```bash
cd web && npm ci && npm run build && cd ..
FOTOGRAFIA_COOKIE_SECURE=false go run ./cmd/fotografia
```

The server listens on `127.0.0.1:8003`. Check it with `curl localhost:8003/healthz`. For the frontend with hot reload, run `npm run dev` in `web/` too (Vite proxies `/api` to the Go server, so set `FOTOGRAFIA_DEV=true`).

## Tests

```bash
gofmt -l .             # prints nothing
go vet ./...
golangci-lint run
go test -race ./...
cd web
npm run lint && npm run typecheck && npm test
npm run build && npm run e2e
```

## Deploy

A merge to `master` builds, tests and deploys through GitHub Actions. The one-time server setup is in [docs/ops/vps-setup.md](docs/ops/vps-setup.md). The PC sync is in [docs/ops/sync.md](docs/ops/sync.md) and the acceptance checklist in [docs/ops/acceptance.md](docs/ops/acceptance.md). Security notes are in [docs/security.md](docs/security.md) and the lasting decisions in [docs/decisions.md](docs/decisions.md).

## License

[AGPL-3.0-only](LICENSE).
