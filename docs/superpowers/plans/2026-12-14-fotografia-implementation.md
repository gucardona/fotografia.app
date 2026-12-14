# fotografia.app Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship the photo app on Backblaze B2 from the design spec, as a sibling of gastos.app, in ten tasks that each end in something deployed or testable.

**Architecture:** One Go binary (`net/http`, SQLite, embedded React build) in front of a private B2 bucket. The browser uploads straight to B2 with presigned multipart URLs; the server only authorizes, records metadata and serves thumbnails. The bucket is the hub; a PC task (Task 10) keeps `D:\Fotos` equal to it.

**Tech Stack:** Go + `net/http` + `log/slog`, `modernc.org/sqlite`, `aws-sdk-go-v2` S3 client (B2 is S3-compatible), `exiftool` and `ffmpeg` on the VPS, React 19 + Vite + TypeScript, TanStack Query, Vitest, Playwright.

**Spec:** `docs/superpowers/specs/2026-12-14-fotografia-design.md`

## Global Constraints

- Everything follows the `gucardona:app-standard` skill; gastos.app is the reference for layout, tokens, components, CI and deploy. Copy, do not restyle.
- Go latest stable with the go.mod floor of gastos, `net/http` method routing, `slog` JSON, no web framework, `CGO_ENABLED=0`; doc comment on every declaration; golangci-lint with gosec.
- Frontend: React 19, TypeScript strict, TanStack Query, `react-router`, Biome, no UI kit, no CSS framework, Geist Variable, tokens copied from gastos.
- UI copy in pt-BR; code, comments, tests, docs, commits, PRs in English. Dates `YYYY-MM-DD`.
- API errors: `{"error":{"code","message","fields"}}`, message in pt-BR.
- Session cookie httpOnly, SameSite=Lax, bcrypt, rate-limited login. One admin; no sign-up, no invites.
- Env prefix `FOTOGRAFIA_`; port 8003 on 127.0.0.1; `fotografia.<domain>` (never write the domain). System user, dirs and unit named `fotografia`.
- `schema.sql` is frozen after the first deploy (Task 1); every later schema change is a new additive migration with a documented, tested rollback.
- Tests come with the change: `go test -race` with real SQLite via httptest and a fake S3 server (no real bucket in CI); Vitest by role and name; Playwright on desktop and Pixel 5; dates relative to now.
- Never put keys, tokens or the domain in the repo. B2 keys live in `/etc/fotografia/production.env` (root:root 600).
- Every task is one issue and one PR (`Closes #N`, branch `feat/<topic>` from `master`). Merge only after green CI and Gustavo's ok.

## Review Focus

1. A file whose sha256 matches an asset in the trash: upload answers "está na lixeira" and offers "Restaurar", never a second copy. (Task 6)
2. Filenames with accents, spaces, `#`, `..` or a leading `/`: the key stays inside the chosen day folder, or the upload is refused with a field error. (Task 6)
3. A share for one folder asked for an asset id (or thumbnail) outside it, or after revoke/expiry: 404, same body as an unknown token. (Task 8)
4. A bucket listing with more than 1000 keys, and keys that do not follow the naming pattern: all are indexed, the odd ones in "Sem pasta". (Task 3)
5. An upload interrupted after part N: reload resumes from the missing parts; abandoned ones are aborted by the daily job. (Tasks 6 and 9)

---

### Task 1: Skeleton from gastos, deployed

**Files:** everything in "Skeleton to copy from gastos.app" of `references/ops.md`, renamed `gastos` to `fotografia` and `GASTOS_` to `FOTOGRAFIA_`; finance packages and screens deleted; `.claude/settings.json`, `AGENTS.md`, `CLAUDE.md` already exist on `master`; add `LICENSE` (AGPL-3.0-only), `docs/security.md`, `docs/decisions.md`, `README.md` and `README.pt-BR.md`, `docs/ops/vps-setup.md`.

**Interfaces:**
- Produces: `internal/db` with `schema.sql` (only `users`, `sessions`), `baseVersion = 1`, empty `migrations`; `internal/api` server with `/healthz`; the web shell with an empty Galeria; CI, CodeQL and deploy workflows.

- [ ] **Step 1:** Attach gastos.app read-only (`add_repo gucardona/gastos.app`), clone it to a scratch folder outside this repo, copy the skeleton, rename, delete finance code, drop the invite and sign-up code.
- [ ] **Step 2:** Test first: `internal/api` `TestHealthz` expects 200 and body `ok`; web `structure.test.ts` copied unchanged.
- [ ] **Step 3:** Run the "Before a PR" commands of `references/ops.md`; all pass locally.
- [ ] **Step 4:** Gustavo runs `docs/ops/vps-setup.md` on the VPS (user, dirs, unit, Caddy block, sudoers, env file) and sets the repository secrets and `PUBLIC_URL`. Confirm the port with `ss -ltnp` first.
- [ ] **Step 5:** PR; after Gustavo's ok, merge and check the master run, then `curl https://fotografia.<domain>/healthz` returns `ok`.

### Task 2: Single-admin login

**Files:** Modify `internal/api/auth.go`, `internal/db`, `web/src/app` login screen. Create `cmd/fotografia/admin.go` (`fotografia-admin set-password`). Test: `internal/api/auth_test.go`, `web/e2e/login.spec.ts`.

**Interfaces:**
- Produces: `POST /api/session` (login), `DELETE /api/session`, `GET /api/me`; middleware `requireAdmin(next http.Handler) http.Handler`; `admin set-password` reads the password from stdin, creates or updates the single `users` row.

- [ ] **Step 1:** Tests: wrong password returns 401 with the pt-BR error shape; ten failures from one IP in 15 minutes returns 429, and ten failures from any IPs make the next failed attempt 429 while the right password still works; correct login sets the cookie (httpOnly, SameSite=Lax) and `/api/me` returns 200; every `/api/*` route except login and `/healthz` returns 401 without it; no sign-up route exists (404).
- [ ] **Step 2:** Implement by trimming gastos auth: delete sign-up and invites, keep bcrypt, cookie and rate limit.
- [ ] **Step 3:** Playwright: login, wrong password message ("Senha incorreta"), logout, on desktop and Pixel 5.
- [ ] **Step 4:** Commit and PR.

### Task 3: Storage, library schema and bucket index

**Files:** Create `internal/storage/{storage.go,s3.go}`, `internal/storage/fakes3/` (fake S3 server for tests), `internal/library/{keys.go,index.go}`, migration `0002_library.sql` (`folders`, `assets` with `hidden` and `thumb_failed`, `purged`) with documented rollback. Test files beside each.

**Interfaces:**
- Produces:
  - `storage.Store` interface: `List(ctx, prefix string, fn func(Object) error) error`, `Get(ctx, key string) (io.ReadCloser, error)`, `Copy(ctx, from, to string) error`, `Delete(ctx, key string) error`, `PresignGet(ctx, key string, ttl time.Duration, filename string) (string, error)`, `CreateMultipart(ctx, key string) (uploadID string, err error)`, `PresignPart(ctx, key, uploadID string, part int, ttl time.Duration) (string, error)`, `CompleteMultipart(ctx, key, uploadID string, parts []Part) error`, `AbortMultipart(ctx, key, uploadID string) error`, `ListUnfinished(ctx) ([]Unfinished, error)`. `Object{Key string; Size int64; ETag string; Modified time.Time}`.
  - `library.ParseKey(key string) (Parsed, bool)` with `Parsed{Year, Event, Day, Place, Sub string}`.
  - `library.Index(ctx, store storage.Store, db *sql.DB) (Result, error)`; `Result{Added, Changed, Hidden, Moved int}`.
  - Config: `FOTOGRAFIA_B2_ENDPOINT`, `_B2_BUCKET`, `_B2_KEY_ID`, `_B2_APP_KEY`.

- [ ] **Step 1:** `TestParseKey` table: `2026/2026-09_Serra-Catarinense/2026-09-06_Serra-do-Rio-do-Rastro/01-Originals/DSC00001.ARW` parses with `Sub` `01-Originals`; `.../2026-09-xx_Criciuma/02-Exports/a.jpg` parses with Day `xx`; `2026/2026-12_Troca-Faixa-Preta-Gabi/a.jpg` parses (event only); `_presets/look.xmp` is a preset; `random/file.jpg` returns false.
- [ ] **Step 2:** `TestIndex` against the fake S3: 2500 keys (pagination) all land; keys that fail the pattern land in the folder "Sem pasta"; a second run with one key gone sets `hidden` and never deletes the row; the same sha256 at a new key counts as `Moved`; a key whose ETag changed is re-read.
- [ ] **Step 3:** Implement `S3Store` over `aws-sdk-go-v2` with path-style off and the configured endpoint; implement `Index` (hash by streaming once, store `sha256`).
- [ ] **Step 4:** Add the `index` subcommand of `fotografia-admin` and `POST /api/index` (admin).
- [ ] **Step 5:** Commit and PR.

### Task 4: Thumbnails and EXIF

**Files:** Create `internal/thumbs/{thumbs.go,exec.go}`, handler `GET /api/assets/{id}/thumb/{size}` in `internal/api/assets.go`. Test beside each; a tiny ARW/JPEG/MP4 fixture set under `internal/thumbs/testdata/`.

**Interfaces:**
- Consumes: `storage.Store.Get`, `library` assets.
- Produces: `thumbs.Generate(ctx, r io.Reader, mime string) (Result, error)` with `Result{Small, Large []byte; Width, Height int; TakenAt time.Time; EXIF map[string]string}`; sizes `small` (480 px) and `large` (1920 px); thumbs stored at `<data>/thumbs/<id>/<size>.jpg`; `Generate` shells out to `exiftool` (ARW preview, EXIF) and `ffmpeg` (HEIC, video frame).

- [ ] **Step 1:** Tests: JPEG fixture returns both sizes and a `TakenAt` from `DateTimeOriginal`; ARW fixture returns the embedded preview; MP4 returns a frame; a corrupt file returns an error and marks the asset `thumb_failed`, never panics.
- [ ] **Step 2:** Handler test: no session returns 401; an unknown id returns 404; a trashed asset returns 404.
- [ ] **Step 3:** Implement with a worker pool of 2 started by the index; regenerate on demand if the file is missing from disk.
- [ ] **Step 4:** Document `exiftool` and `ffmpeg` in `docs/ops/vps-setup.md`; Gustavo installs them.
- [ ] **Step 5:** Commit and PR.

### Task 5: Gallery, folders, albums and favorites

**Files:** Create `internal/api/{folders,assets,albums}.go`, migration `0003_albums.sql`, web `src/screens/{Gallery,Albums,Viewer}`, using the house components (`Sheet`, `ListGroup`, `Segmented`, `ConfirmButton`).

**Interfaces:**
- Produces: `GET /api/folders` (tree with counts and cover), `GET /api/folders/{id}/assets?cursor=`, `GET /api/assets/{id}` (metadata: lens, ISO, shutter), `GET /api/assets/{id}/download` (admin, redirects to a presigned URL), `PATCH /api/assets/{id}` (`favorite`), `PATCH /api/folders/{id}` (`cover_asset_id`), `/api/albums` CRUD and `/api/albums/{id}/assets`.

- [ ] **Step 1:** Go tests per route (shape, auth, pagination over 500 assets, cover must belong to the folder or 422 in pt-BR).
- [ ] **Step 2:** Vitest: grid renders by folder and date, viewer shows ISO and shutter, favorite toggles. Navigation: Galeria, Álbuns, Links, Lixeira; Ajustes only through the avatar; "+" opens the upload sheet (Task 6).
- [ ] **Step 3:** Playwright on both viewports: open a folder, open a photo, favorite it, make an album.
- [ ] **Step 4:** Commit and PR.

### Task 6: Upload

**Files:** Create `internal/api/uploads.go`, `internal/library/keybuilder.go`, migration `0004_uploads.sql`, web `src/screens/Upload` and `src/lib/hash.ts`. Test beside each.

**Interfaces:**
- Consumes: `storage.Store` multipart methods, `library.ParseKey`.
- Produces: `library.BuildKey(year, event, day, place, sub, filename string) (string, error)`; `POST /api/uploads` (`{name,size,sha256,folder}` returns `{status:"exists"|"trashed"|"upload", parts:[{n,url}], id}`), `POST /api/uploads/{id}/complete`, `GET /api/uploads` (resume); web `sha256Hex(file: File) => Promise<string>`.

- [ ] **Step 1:** `TestBuildKey`: filenames with accents, spaces, `#`, `..`, a leading `/` and 300 characters are sanitized or refused with a field error; the result always starts with the chosen folder prefix; extensions outside the allow-list (ARW, JPEG, JPG, HEIC, PNG, MP4, MOV, XMP) return `fields.name` "Tipo de arquivo não aceito".
- [ ] **Step 2:** API tests: existing hash returns `exists`; a trashed hash returns `trashed` with the asset id; part count follows size (10 MB parts); `complete` verifies the object exists in the fake S3 before recording the asset and queueing the thumb.
- [ ] **Step 3:** Sheet UI: year, event and place fields with a date suggested from EXIF, `01-Originals` or `02-Exports` suggested by type; per-file progress, 3 parallel parts, per-part retry, resume after reload from `GET /api/uploads`.
- [ ] **Step 4:** Playwright with small files against the fake S3: two files, one duplicate ("Já existe"), reload mid-upload and finish.
- [ ] **Step 5:** Commit and PR.

### Task 7: Trash, purge and folder moves

**Files:** Create `internal/jobs/{purge.go,move.go}`, `internal/api/trash.go`, migration `0005_move_jobs.sql`; web `src/screens/Trash`. Test beside each.

**Interfaces:**
- Produces: `DELETE /api/assets/{id}` (soft), `POST /api/assets/{id}/restore`, `GET /api/trash`, `POST /api/folders/{id}/move` (`{newPath}` returns 202 with a job id), `jobs.Purge(ctx, store, db, now time.Time) (int, error)`, `jobs.MoveFolder(ctx, store, db, folderID int64, newPath string) error`.

- [ ] **Step 1:** Tests: `Purge` removes only assets trashed more than 30 days before `now`, deletes the object, and inserts the sha256 into `purged`; a purged hash reappearing in the index goes straight to the trash; `MoveFolder` copies every object, updates keys, then deletes the old ones, and on a copy failure leaves the originals and reports the error.
- [ ] **Step 2:** UI: two-step `ConfirmButton` ("Excluir foto" then "Confirmar exclusão"), "Desfazer" toast, "movendo…" on a folder under way.
- [ ] **Step 3:** Run `Purge` daily from the existing housekeeping timer.
- [ ] **Step 4:** Commit and PR.

### Task 8: Sharing and the visitor page

**Files:** Create `internal/share/share.go`, `internal/api/{shares,visitor}.go`, migration `0006_shares.sql`, web `src/visitor/` (separate route `/s/{token}`, no admin shell), `src/screens/Links`. Test beside each.

**Interfaces:**
- Produces: `share.NewToken() string` (32 random bytes, base64url); `POST /api/shares`, `GET /api/shares`, `DELETE /api/shares/{id}` (revoke); public `GET /api/s/{token}`, `POST /api/s/{token}/unlock` (password), `GET /api/s/{token}/assets/{id}/thumb/{size}`, `GET /api/s/{token}/assets/{id}/download`, `GET /api/s/{token}/zip`.

- [ ] **Step 1:** Security tests (the spec's list): unknown, revoked and expired tokens return the same 404 body; a folder share asked for an asset outside the folder returns 404, also for thumbs; the wrong password returns the same generic error, and 5 wrong attempts per link or per IP locks for 15 minutes; a view-only share has no download route (403); token and password never appear in logs.
- [ ] **Step 2:** Download tests: `jpeg` mode serves the asset itself when it is a JPEG, otherwise the 1920 px `large` thumbnail, `original` redirects to a presigned URL that lives under 10 minutes; `strip_gps` removes GPS tags from the served JPEG (exiftool on the fixture); the ZIP streams in store mode and contains every non-trashed asset of the folder.
- [ ] **Step 3:** Visitor page: clean grid, full screen view, password form, good on Pixel 5, nothing from the admin; Playwright covers password link, revoke and expiry (clock frozen in Go tests, relative dates in e2e).
- [ ] **Step 4:** Commit and PR.

### Task 9: Ops jobs and CORS

**Files:** Create `internal/jobs/abort.go`, `docs/ops/b2-setup.md`; modify housekeeping. Test: `internal/jobs/abort_test.go`.

**Interfaces:**
- Consumes: `storage.Store.ListUnfinished`, `AbortMultipart`.
- Produces: `jobs.AbortStale(ctx, store, db, now time.Time, maxAge time.Duration) (int, error)`.

- [ ] **Step 1:** Test: multipart uploads older than 24 h are aborted and their `uploads` row marked `aborted`; newer ones stay.
- [ ] **Step 2:** Write `docs/ops/b2-setup.md`: the CORS rule (PUT from `https://fotografia.<domain>`, expose `ETag`), the app key capabilities (read, write, list, delete on the one bucket), where the key goes (`/etc/fotografia/production.env`), and the lifecycle "keep all versions". Gustavo applies them in the B2 console.
- [ ] **Step 3:** Real-bucket smoke test, run by hand once by Gustavo and not in CI: upload one file from the browser and see it in the gallery.
- [ ] **Step 4:** Commit and PR.

### Task 10: PC sync task and security doc

**Files:** Create `scripts/sync.ps1`, `docs/ops/sync.md`; complete `docs/security.md` with the threat model of the spec (leaked link, guessed token, hotlinked thumbnail, GPS leak).

- [ ] **Step 1:** `scripts/sync.ps1` runs `rclone copy D:\Fotos b2:gustavo-fotos --update` then the reverse, never `sync` and never `--delete*`; the remote name and path come from parameters with those as defaults.
- [ ] **Step 2:** `docs/ops/sync.md`: create the second key (list, read, write, no `deleteFiles`), `rclone config`, the Task Scheduler entry (at logon and hourly), "Sincronizar pasta" in Lightroom, and the two-step delete.
- [ ] **Step 3:** Dry run by Gustavo (`rclone copy --dry-run`) before the first real run; the plan's "Done when" list from the spec is walked through once and each item ticked in the PR.
- [ ] **Step 4:** Commit and PR.

---

## Self-review

- **Spec coverage:** upload and resume (6), indexing and the naming pattern (3), thumbnails and EXIF (4), gallery, albums, covers, favorites (5), trash, purge and folder moves (7), sharing, passwords, expiry, revoke, ZIP, GPS strip, visitor page (8), CORS and abandoned uploads (9), sync and security doc (10), login (2), deploy (1). Presets are indexed as `kind preset` (3); their download goes through the asset download route (5), no separate screen. The spec's "Done when" list is checked in Task 10.
- **Type consistency:** `storage.Store` methods are named once in Task 3 and used with those names in Tasks 4, 6, 7 and 9; `library.ParseKey` and `BuildKey` share the key pattern.
- **Left to the executor:** the Go module path and the exact file names inside copied gastos packages follow what is in gastos at the time.
