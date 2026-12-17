# fotografia.app: design

Status: draft, waiting for Gustavo's approval. No code before it.

## Goal

A personal app to upload, organize and share photos kept in Gustavo's Backblaze B2 bucket. It looks like a photographer's site for visitors, with a full admin for Gustavo only. It is a sibling of gastos.app (stack, layout, tokens, UX, tests, deploy all copied; see the `app-standard` skill).

## Decisions

| Topic | Decision |
|---|---|
| Name, URL, port | `fotografia`, `fotografia.<domain>`, port 8003 |
| Stack | Go + `net/http`, SQLite (`modernc.org/sqlite`), React 19 + Vite, one binary with `web/dist` embedded. Copied from gastos |
| Files | Originals live only in B2 (private bucket, S3-compatible API). SQLite holds metadata only |
| Upload | Browser sends straight to B2 with presigned multipart URLs. The server never carries the bytes |
| Download of originals | Server checks permission, then redirects (302) to a short-lived presigned GET |
| Thumbnails | Generated on the VPS, stored on its disk (`/var/lib/fotografia/production/thumbs`), regenerable, served by Go after the permission check |
| Tools on the VPS | `exiftool` (embedded JPEG of ARW, EXIF) and `ffmpeg` (HEIC, MP4 frames). Allowed by Gustavo |
| Accounts | One admin. No sign-up, no invite flow. Created with `fotografia admin set-password` (password from stdin, run as the service user). Same session cookie, bcrypt and rate-limited login as gastos |
| Shared container | None (personal app): no wallets, no members |
| Main action | The round "+" (and `N` on desktop) is "Enviar fotos" |
| Destinations | Galeria, Álbuns, Links, Lixeira. "Ajustes" only through the avatar |

Ops. CORS on the bucket allows `PUT` from `https://fotografia.<domain>` and exposes `ETag`. A daily job aborts multipart uploads left unfinished for more than a day (they are billed and invisible in the gallery).

Why direct upload: a 24 MP ARW is 25 to 50 MB and a MP4 can be GBs. Through the VPS they would cost its bandwidth and time, and a failed request would lose the whole file. Multipart direct to B2 retries per part and resumes. Downloads redirect for the same reason. B2 requires CORS rules on the bucket (PUT, ETag exposed) for this.

## The bucket today (from Gustavo's console)

`gustavo-fotos`: private, server-side encryption on, lifecycle "keep all versions", object lock off, S3 endpoint `s3.us-east-005.backblazeb2.com` (config, not hard-coded). 768 files, 11.5 GB, so indexing and hashing everything once is cheap. CORS rules are not set up for the app yet (see Ops).

## Bucket layout (from Gustavo's print)

```text
gustavo-fotos/
  2026/
    2026-09_Serra-Catarinense/            trip or event: YYYY-MM_<Slug>
      2026-09-06_Serra-do-Rio-do-Rastro/  day or place: YYYY-MM-DD_<Slug>
        01-Originals/                     ARW and MP4, untouched camera files
        02-Exports/                       JPEGs exported from Lightroom
      2026-09-xx_Criciuma/                day unknown: xx
    2026-12_Troca-Faixa-Preta-Gabi/       an event without day folders also exists (contents unknown)
```

- Pattern: `<year>/<YYYY-MM>_<Event>/<YYYY-MM-DD>_<Place>/<file>`. Slugs use hyphens and keep accents out; `xx` replaces an unknown day.
- Upload asks for year, event and place, suggests the date from the EXIF `DateTimeOriginal`, and builds the key. The app never invents a different layout.
- Inside a day folder: `01-Originals` and `02-Exports`, as in Gustavo's local `Fotos` folder. Upload suggests `01-Originals` for ARW and video, `02-Exports` for JPEG, and he can change it. Indexing accepts both shapes (day folders or event only), and sub folders at any depth under them (`02-Exports/1-JPG`); upload and folder moves write only the named sub folders.
- Presets (`.xmp`) and other files go under a `_presets/` prefix at the root, until Gustavo says otherwise.

## Sync: PC, B2 and the app

Gustavo wants the SSD (`D:\Fotos`), the bucket and the app to hold the same files. The bucket is the hub: the app reads and writes it directly, and a scheduled task on the PC keeps `D:\Fotos` equal to it. The VPS cannot see the SSD, so the PC does the sync, and only while it is on.

- **PC task** (Windows Task Scheduler, at logon and hourly; tool proposed: rclone, to be confirmed in the plan): two additive copies, `D:\Fotos` to the bucket, then the bucket to `D:\Fotos`, both skipping files that are newer at the destination. A photo sent from the phone through the app reaches `01-Originals` on the SSD at the next run.
- **Additive only.** Nothing is deleted and no rename is carried across by the sync. A rename on the PC creates the new key in B2 (the index sees the same sha256 at a new key and calls it a move); the old key stays until Gustavo deletes it in the app.
- **Deleting takes two steps, by design:** in the app (trash, then purge after 30 days) and in Lightroom. If the file is still on the PC after a purge, the sync brings it back; the index finds the purged sha256 (`purged(sha256, purged_at)`) and puts it straight into the trash instead of the gallery.
- **Same key edited on both sides** (a re-exported JPEG): the newer wins and the older stays as a version in B2.
- **Lightroom** does not see files pulled into `D:\Fotos` until the folder is synchronized (Biblioteca, right click on the folder, "Sincronizar pasta").
- **Key for the PC task:** list, read and write on the bucket, no `deleteFiles`, so a wrong setting fails instead of deleting. The app has its own key with delete.
- **Bucket lifecycle stays "keep all versions"**, so an overwrite or a delete by any tool is recoverable in the B2 console.
- **Indexing is not one-off.** A button in Ajustes and a daily job list the bucket and reconcile it: new keys appear, changed ones (size or ETag) are re-read, keys that vanished are hidden, not deleted from the database. Only the trash job removes objects.

## Data model (additive migrations, `schema.sql` frozen)

- `users`, `sessions`: as in gastos, one row in `users`.
- `folders(id, parent_id, name, path, cover_asset_id)`: mirrors the B2 prefixes.
- `assets(id, folder_id, key, kind photo|video|preset|other, sha256, size, mime, width, height, taken_at, exif_json, favorite, deleted_at)`. `sha256` is unique among rows with `deleted_at` null.
- `albums(id, name, cover_asset_id)`, `album_assets(album_id, asset_id, position)`: free collections across folders. Folders are where files live; albums are only groupings.
- `shares(id, token, target_type folder|asset|album, target_id, password_hash, can_download none|jpeg|original, strip_gps, expires_at, revoked_at, failed_attempts)`.
- `uploads(id, key, upload_id, sha256, state)`: multipart sessions, for resuming.
- `purged(sha256, purged_at)`: hashes removed from the trash, so a file that returns from the PC goes back to the trash.

## Flows

**Upload.** The browser hashes each file (SHA-256, Web Crypto), asks `POST /api/uploads` with name, size and hash. If the hash exists, the server answers "já existe" and nothing is sent. Otherwise it creates the multipart upload and returns presigned part URLs; the browser sends parts in parallel, retries failed ones, then calls `complete`. The server confirms the object exists, records the asset, and queues the thumbnail job. Progress is per file; a reload resumes from `uploads`.

**Indexing the bucket.** `fotografia-admin index` and a button in Ajustes list the bucket by prefix, parse folders by the pattern above, record each object, hash it by streaming it once, and create the missing thumbnails. Idempotent; keys that do not follow the pattern land in a folder named "Sem pasta" for Gustavo to fix, never skipped silently. The one exception: `Lightroom/` and `Scripts/` at the bucket root (catalog backups, presets and scripts the PC backs up there) and `fotografia.app/` (the app's own area: the daily database backups) are not indexed at all (decided 2026-12-17).

**Thumbnails.** Job on the server: download the original (B2 egress is free up to a multiple of what is stored; Gustavo to confirm current terms), extract the embedded preview with `exiftool` (ARW) or decode with `ffmpeg` (HEIC, video frame), resize to two JPEG sizes. EXIF is read once and stored.

**Folders.** B2 has no rename. Rename or move = server-side copy of every object to the new prefix, then delete the old ones, in a background job; the folder shows "movendo…" until done. The bucket stays the source of truth.

**Trash.** Delete sets `deleted_at` (the object stays in place, hidden). "Restaurar" clears it. A daily job deletes the object and row after 30 days. "Excluir" is the two-step `ConfirmButton`, plus the "Desfazer" toast.

**Sharing.** A link has a 32-byte random token (base64url), optional password (bcrypt), view only or view plus download (JPEG or original), optional expiry, "Revogar". Folder ZIP is streamed from B2 in store mode (no compression) by the server. The visitor page `/s/{token}` is a separate, clean route with the same tokens and font, nothing from the admin, good on phone. `strip_gps` rewrites JPEG downloads without GPS tags.

## Security

- Every route checks the session (admin) or the share (visitor) on the server: pages, thumbnails, presigned URLs, ZIPs.
- Share password: bcrypt, attempts limited per link and per IP, generic error. Tokens never in logs.
- B2 application key restricted to this one bucket, in `/etc/fotografia/production.env` (root, 600). Presigned URLs live minutes, not hours. Bucket stays private.
- Upload keys are built by the server from validated fields; the browser never picks a key. Filename and mime are checked against an allow-list (ARW, JPEG, HEIC, PNG, MP4, MOV, XMP).
- `docs/security.md` threat model as in gastos, plus: leaked link, guessed token, hotlinked thumbnail, GPS leak.
- CI/CD supply chain exactly as gastos (pinned actions, zizmor, CodeQL, gosec, govulncheck, npm audit).

## Out of scope for v1

RAW editor in the browser (editing stays in Lightroom); visitor favorites selection, watermark, public portfolio, applying a look to JPEG.

## Done when

- 200 photos sent from the iPhone: none lost, none duplicated.
- The old bucket photos show in the gallery after indexing.
- A password link opens on another device; without the password nothing loads, including thumbnails.
- A revoked or expired link stops working.
- A whole folder downloads as ZIP.
- A restored original has the same hash.
- A moved folder ends with the right keys in B2 and no leftovers.

## Tests

Go: `go test -race` with real SQLite via httptest and a fake S3 server for B2 (no real bucket in CI). Vitest by role and name. Playwright on desktop and Pixel 5 against the real binary: upload (small files), share with password, revoke, trash and restore. Dates are relative to now.

## Open items

1. Is `fotografia.<domain>` public, or should the visitor routes use a shorter host?
2. Is 30 days the right time in the trash?
