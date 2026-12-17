# "Fotos": every photo in one timeline, with filters, and the folder's day as the fallback date

Decided with Gustavo on 2026-12-17. The Galeria is by folder; Gustavo wants one view of everything with filters. And photos with no EXIF date (exports, screenshots, edited videos) sit under "Sem data" even though their folder name carries the day (`2026-09-06_Rio/`).

## Design

1. **Fallback day.** Migration `0008_asset_day.sql` (additive): `assets.day TEXT` (`YYYY-MM-DD`) plus an index for the timeline order (`day DESC, id DESC` over live assets). `day` is the date part of `taken_at` when there is one, else the day from the key (`library.ParseKey(key).Day` with `Year`, when the day is known, i.e. not `xx` and not empty), else NULL. It is written by the index when it inserts or moves an asset, by the thumbnails when they set `taken_at`, and backfilled for existing rows once at server start (or by the first index run; pick the simpler, idempotent one and say which). Every place that groups or orders by `taken_at` today (folder and album views, `_orderKey`, the visitor list) uses `day` for the day heading and the order, so "Sem data" only remains when neither EXIF nor folder has a day. `taken_at` keeps meaning "what the camera recorded" (the viewer still shows it as such).
2. **API (admin):** `GET /api/assets` — live, non-hidden photos and videos across all folders, newest `day` first then `id DESC`, cursor-paginated the way folder assets are (same item shape as the folder list). Query params: `from`, `to` (YYYY-MM-DD, inclusive, on `day`), `camera` (exact `Make` + " " + `Model` as stored in `exif_json`, or a separate `make`/`model` pair: pick one and keep it simple), `lens` (exact `LensModel`), `kind` (`photo` | `video`), `favorite=1`. Bad values → the repo's 400 field errors in pt-BR. `GET /api/assets/facets` → `{"cameras":[{"value","count"}],"lenses":[...]}` from `exif_json` of live assets (json_extract), for the filter menus.
3. **UI:** a new nav item **"Fotos"** (route `/fotos`, between Galeria and Álbuns in both the sidebar and the tab bar; check the tab bar still fits on a 360 px phone). The page: day headings and the same grid and viewer as a folder (reuse the components, do not copy them), infinite loading like the folder view. A filter bar above the grid: "De" / "Até" date inputs, "Câmera" and "Lente" selects (`Todas` first), "Tipo" (`Fotos e vídeos`, `Só fotos`, `Só vídeos`), a "Só favoritas" toggle, and "Limpar filtros" when any is set. Filters live in the URL query string (reload and share keep them). Empty states: `Nenhuma foto ainda. Envie fotos ou indexe o armazenamento em Ajustes.` with no filters; `Nenhuma foto com esses filtros.` with filters. On the phone the filters collapse behind a "Filtros" button (a Sheet, house component).
4. **Out of scope:** Lightroom ratings/labels (waiting on Gustavo's XMP answer), full-text search, map, GPS filters.

## Tests

- Go: migration on an existing database; `day` from EXIF, from the key, NULL when neither; backfill idempotent; thumbnails updating `taken_at` also update `day`; folder view groups by `day` (a no-EXIF file under `2026-09-06_Rio/` shows under that day); `/api/assets` order, pagination across pages, each filter and their combination, trash and hidden excluded, presets/other excluded; facets counts; 400 on a bad date or kind; 401 without a session.
- Web (vitest): the nav item; filters write the URL and refetch; the selects come from facets; both empty states; "Limpar filtros".
- e2e (desktop and phone): open Fotos, see the seeded photos by day, filter by kind and favorites, open one in the viewer.

## Done when

gofmt, vet, `go test -race ./...`, web lint/typecheck/vitest/build, e2e pass; golangci-lint in CI. README lists the new page.
