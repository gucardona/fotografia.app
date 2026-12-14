# AGENTS.md

fotografia.app: Gustavo's personal photo app on Backblaze B2. It follows the app standard of gastos.app (`gucardona:app-standard`).

Two plugins are on in this repo (see `.claude/settings.json`): **superpowers** for the process (design doc, plan, tests first, verification, review) and **ponytail** for the size of each change.

The design is in `docs/superpowers/specs/`. Every change starts from an issue and ends in a PR that says `Closes #N`; merge only after green CI and Gustavo's ok (merge to `master` deploys).

## Commands (the "Before a PR" list; all must pass locally)

```bash
gofmt -l .             # prints nothing
go vet ./...
golangci-lint run      # only what the branch adds (new-from-merge-base: origin/master)
go test -race ./...
cd web
npm run lint
npm run typecheck
npm test
npm run build && npm run e2e
rm -f tsconfig.tsbuildinfo   # do not commit it
```

Run one app locally with `FOTOGRAFIA_COOKIE_SECURE=false go run ./cmd/fotografia` (port 8002). Names: binary and Go module `fotografia`, env prefix `FOTOGRAFIA_`, unit `fotografia@.service`, user and directories `fotografia`. Never write the apps' domain in the repo; write `<domain>`.

The spec is `docs/superpowers/specs/2026-12-14-fotografia-design.md`; each lasting decision gets a line in `docs/decisions.md`. `schema.sql` is frozen after the first deploy: every later schema change is an additive migration with a tested rollback.
