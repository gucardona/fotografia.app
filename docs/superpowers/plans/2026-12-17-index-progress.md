# Index in the background, with progress and an estimate

Decided with Gustavo on 2026-12-17, after the first real index (2,938 objects, 65.8 GB) was cut short when the request ended.

## Problem

`POST /api/index` runs the whole index inside the request (`internal/api/index.go` passes `r.Context()` to `library.Index`). A phone that locks its screen, a closed tab or a dropped connection cancels it. Nothing is lost (the index is idempotent and resumes), but Ajustes shows nothing for hours and the run stops.

## Design

1. **The run belongs to the server.** `POST /api/index` starts `library.Index` and then `thumbs.Run` in a goroutine on the server's context (`s.ctx`, tracked by `s.bg`), and answers `202` at once with the progress. A second `POST` while a run is active answers `202` with the same progress and starts nothing. The move-job conflict check (`409`) and the `indexing` counter stay as they are, held for the whole run, not the request.
2. **Progress lives in memory**, in one struct guarded by a mutex on the Server: `phase` (`"listing"`, `"reading"`, `"thumbnails"`, `"done"`, `"failed"`), `started_at`, `objects_done`/`objects_total` and `bytes_done`/`bytes_total` for the reading phase, `thumbs_done`/`thumbs_total` for the thumbnails, the final `result` (the existing `IndexResult`) and an `error` message for `failed`. A restart loses it; the CLI's runs do not show (documented, accepted).
3. **Reading counts only what is read.** After listing, `bytes_total` and `objects_total` are the objects that need reading (unknown key, or ETag/size changed, and not a remembered duplicate with the same ETag/size): the ones skipped in a few microseconds would distort the estimate. `library.Index` takes an optional progress callback (or a small interface) so the library stays free of HTTP; the CLI passes nil.
4. **Thumbnails report too.** `thumbs.Run` takes the same kind of callback: total once the ids are listed, then one tick per asset handled.
5. **`GET /api/index`** (admin) answers the progress, or `{"phase":"idle"}` when the server has not run one since it started. The SSE stream is not used for this; Ajustes polls.
6. **Ajustes** polls `GET /api/index` every 2 s while the phase is `listing`, `reading` or `thumbnails` (TanStack Query `refetchInterval`), also after leaving and coming back. It shows, in the `role="status"` paragraph:
   - `Listando o armazenamento…`
   - `Lendo arquivos: 1.234 de 2.938 (42%) · 27,6 de 65,8 GB · faltam cerca de 35 min`
   - `Miniaturas: 800 de 2.938 (27%) · faltam cerca de 20 min`
   - when done, the summary it shows today; when failed, the error.
   The estimate is computed in the browser from `started_at` of the phase and the rate so far (bytes per second for reading, items per second for thumbnails); it shows only after 10 s of a phase and at least 1% done, else `calculando o tempo…`. Numbers in pt-BR (`Intl.NumberFormat("pt-BR")`), GB with one decimal, minutes rounded (`menos de 1 min`, `cerca de 1 h 20 min` above 60). The button is disabled while a run is active and reads `Indexando…`. Nothing on other pages.
7. **Out of scope:** a graphic bar, cancel, history, progress of CLI runs, persisting progress across restarts.

## Tests

- Go: a run started by `POST` keeps going after the request's context is cancelled; a second `POST` during a run starts nothing; `GET /api/index` walks `listing → reading → thumbnails → done` with counts that match a fake bucket; the reading totals leave out the objects already indexed; a failed run reports `failed` and the next `POST` starts a new one; the move conflict still answers `409`.
- Web (vitest): the status text for each phase, the estimate hidden before 10 s / 1%, the polling stops at `done`, the button state.
- e2e: the existing index flow in Ajustes still ends with the summary.

## Done when

`go test -race ./...`, golangci-lint, web lint/typecheck/vitest/build and the e2e pass; README or `docs/ops` mention that the index runs in the background and that a restart stops it (click again).
