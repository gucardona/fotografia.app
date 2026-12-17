# Automatic index, configurable in Ajustes

Decided with Gustavo on 2026-12-17. What the PC sync or the separate backup script puts in the bucket only shows in the app after "Indexar agora". The app should index on its own, on a schedule Gustavo picks in Ajustes.

## Design

1. **Setting, stored in the database.** Migration `0007_settings.sql` (additive; `schema.sql` frozen as the repo does it): `settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`. Keys: `auto_index` = `off` | `hourly` | `every6h` | `daily`; `auto_index_hour` = `0`..`23` (only used by `daily`); `auto_index_last` = the last automatic start, UTC in the repo's timestamp layout. No row means the default: `daily` at `3`.
2. **API (admin):** `GET /api/settings/auto-index` → `{"mode":"daily","hour":3,"last_run":"…"|null}`; `PUT /api/settings/auto-index` with `{"mode","hour"}`, validated (unknown mode or hour outside 0..23 → 422 with the repo's field errors, pt-BR messages). Same error shape and CSRF rules as the other admin writes.
3. **When it runs:** the housekeeping loop (hourly check) asks `autoIndexDue(now)`: `off` never; `hourly` when `auto_index_last` is empty or ≥ 1 h ago (minus a 5 min slack, so an hourly tick that drifts does not skip an hour); `every6h` the same with 6 h; `daily` when the local hour (`Cfg.Location`) is ≥ the chosen hour and `auto_index_last` is not already today (local date). When due and the bucket is configured, it calls the same start as `POST /api/index` (`s.begin`), which does nothing if a run is already going, and returns 409-equivalent quietly (logged at info) when a folder move is active. It writes `auto_index_last` only when a run actually started. The precision is the loop's hourly tick (documented).
4. **Ajustes:** under the index button, a "Indexação automática" field: a `<select>` with `Desligada`, `A cada hora`, `A cada 6 horas`, `Uma vez por dia`; when `Uma vez por dia`, a second `<select>` "às" with `00:00`…`23:00`. Saving happens on change (PUT), with the existing toast `Ajuste salvo` (or the error). Below, muted: `Última indexação automática: 17 de dezembro, 03:04` or `Ainda não rodou`. Labels tied to the selects (accessibility), house components and styles only.
5. **Docs:** `docs/ops/vps-setup.md` replaces "click Indexar agora" guidance with the automatic default (daily at 03:00, America/Sao_Paulo) and how to change it.
6. **Out of scope:** minute precision, several daily times, indexing only some prefixes, notifications.

## Tests

- Go: the migration applies on an existing database; GET returns the default with no rows; PUT validates (bad mode, hour 24 → 422) and persists; `autoIndexDue` table test for each mode around the boundaries (hourly with slack, daily before/after the hour, already ran today, time zone); housekeeping starts a run when due and records `auto_index_last`, does not start when off, does not start a second run while one is active.
- Web (vitest): the field shows the saved mode, the hour select only for daily, a change sends PUT and shows the toast, the last-run line.
- e2e: Ajustes still loads and indexes (existing test); a quick change of the select persists after reload.

## Done when

gofmt, vet, `go test -race ./...`, web lint/typecheck/vitest/build, e2e pass; golangci-lint in CI.
