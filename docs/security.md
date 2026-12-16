# Security

A short threat model for fotografia.app: what it protects, from whom, how, and what is still open. Each feature adds its own lines when it lands.

To report a vulnerability, use GitHub's private reporting (Security > Report a vulnerability). Do not open a public issue.

## What it protects

- The photos and videos in the private Backblaze B2 bucket, 
- The one admin account: password (bcrypt) and session tokens (only the SHA-256 is stored).
- The production server and the deploy path into it.

## From whom

- Someone on the internet with no account.
- A malicious or hijacked dependency, GitHub Action or npm package.
- A coding agent with too much access to secrets on the developer's machine.

## Controls in place

**HTTP** (`internal/api/server.go`, `internal/api/middleware.go`, `internal/api/auth/`, `internal/api/httpx/`)

- Security headers on every response: CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, and HSTS when cookies are secure. The CSP's `connect-src` is `'self'` plus the bucket's origin (from `FOTOGRAFIA_B2_ENDPOINT`), because the browser PUTs upload parts straight to it.
- Uploads: only the admin can start one; the key is built by the server from validated fields (`library.BuildKey`: file type allow-list, sanitized names, always under the chosen folder) and an existing key is refused, never overwritten. Presigned part URLs last one hour and are never logged. The browser's sha256 only decides "already there"; the asset is saved with an empty ETag so the next index run reads the bytes and corrects the hash.
- CSRF: the session cookie is `SameSite=Lax` and `HttpOnly`, writes accept only JSON, and unsafe requests from another site are rejected by `Sec-Fetch-Site`.
- Login takes only a password. Every attempt from an address, successful ones included, uses one of its 10 slots per 15 minutes. Failed attempts also count against one account-wide limit of 10 per 15 minutes, which answers 429 only to a failed attempt, so it never refuses the right password and nobody can lock the admin out for good. With no admin yet, a wrong password takes as long and gets the same answer.
- JSON bodies are capped at 1 MB and reject unknown fields.
- `ReadHeaderTimeout` against slow clients.

**Authorization**

- There is one admin and no sign-up and no invite flow: the account is created on the server with `fotografia admin set-password` (the password comes from stdin, at least 12 characters; running it again replaces the password and ends every session). Every route except `/healthz` and the login needs the session.

**Sharing** (`internal/share`, `internal/api/shares.go`, `internal/api/visitor.go`)

The visitor surface is the only public one besides the login: `/s/<token>` (the page) and `/api/s/<token>/...`. A visitor holds a link, not a session, and every route checks the link.

- The token is 32 random bytes (base64url). Only its SHA-256 is stored, the lookup is by hash, and the admin sees the address once, at creation. The admin list never carries a token or a password.
- One answer for everything that is not there: an unknown, revoked or expired link, an asset outside the link (another folder, trashed, hidden, removed from the album), a bad thumbnail size. Same status, same body. A trashed or hidden asset is never listed, served, downloaded or zipped. A revoke acts on the next request.
- The password is bcrypt (cost like the login, 6 to 72 bytes). Until it is entered every route of the link, thumbnails and downloads included, answers 401 `password_required`. A right password sets a signed cookie scoped to that link's path; a cookie cannot open another link and cannot be edited.
- Wrong passwords: 5 against a link, or from one address, lock both for 15 minutes (429 with `Retry-After`). Unknown tokens count against the address in the same way and answer like a wrong password, so the lock does not say whether a token exists. The counts are in memory. Every public route also has a budget of 1200 requests a minute per address. The address is the peer's, or `X-Forwarded-For` only from a proxy on loopback.
- What a visitor learns about a photo: id, file name, kind, size in pixels and the day it was taken. Never the key, the folder path, the hash, the camera data or the position. The JSON has no field for them.
- Downloads: `none` is a 403. `jpeg` sends a JPEG as it is, or the 1920 px preview of anything else; a non-JPEG with no preview is not downloadable and is left out of the ZIP. `original` redirects to a presigned URL that lives 5 minutes (under the 10 allowed), saved under a cleaned file name. With `strip_gps` (the default) no original that may hold a position leaves unstripped: JPEGs are rewritten by exiftool (`-gps:all= -location:all= -xmp:geotag=`, which also clears the IPTC extension LocationCreated and LocationShown positions) on a private temporary copy (fixed argv, `--`, a timeout, the shared two worker slots, released before the bytes are sent); anything else is refused. The ZIP streams in store mode with no temporary files, stops when the visitor leaves, and is cut (not ended cleanly) if a file fails half way.
- Load: at most 8 public downloads or ZIPs stream at once and 2 ZIPs per address (503 or 429 with `Retry-After`, a generic pt-BR message); each write has a 1 minute deadline, so a stalled reader is cut. The storage object is opened only after a slot is taken. IPv6 addresses count by their /64.
- Ids: SQLite reuses ids, so deleting an album or purging a photo revokes its links in the same transaction (no path deletes a folder). The public JSON exposes sequential asset ids.
- Logs: the access log and the error log write `/api/s/:token/...`, never the token; passwords, cookies and presigned URLs are never logged (a test runs the flows and searches the log).
- Browser: visitor responses carry `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex, nofollow` and `Cache-Control: private, no-store` (thumbnails `private, max-age=300`), and set no cookie but the unlock one. The CSP is unchanged: images come from the app's own origin and the original download is a navigation.
- The visitor page is its own bundle (`web/src/visitor/`), which imports nothing of the admin; the SPA router keeps the admin routes out of `/s/`.

**Data**

- SQLite on the server, with daily local backups kept by the app.
- `schema.sql` is frozen after the first deploy; later changes are additive migrations, with a copy of the database saved before the first pending one runs.

**Supply chain** (OWASP Top 10 2025, A03)

- Every GitHub Action is pinned to a commit SHA. Workflows default to `contents: read`. Checkouts do not keep the token.
- zizmor audits the workflows, CodeQL scans Go and TypeScript, golangci-lint runs gosec, `govulncheck` and `npm audit` run on every push.
- npm install scripts are off, and no dependency version younger than 7 days is taken (`web/.npmrc`, Dependabot cooldown).
- The release binary is built without a dependency cache.
- Deploys need the `production` environment, and only master deploys.

**Development machine**

- `.claude/settings.json` keeps the default plugins on. Keys, tokens and the domain never go into the repository.

## Threats

What the attacker gets, what stops it, what is left. Details are in the sections above.

| Threat | Attacker gets | Stops it | Left |
| --- | --- | --- | --- |
| Leaked share link | What that one link shows: its folder or album, and downloads as its permissions allow. Nothing else. | Optional bcrypt password (thumbnails and downloads need it too), expiry, revoke acting on the next request, GPS stripped from downloads by default. | A link is a bearer secret until it ends; a password can only be replaced by a new link. |
| Guessed token | Nothing: 32 random bytes cannot be enumerated. | Only the SHA-256 is stored; unknown, revoked and expired links answer the same; unknown tokens count against the address like wrong passwords; a per-address budget. | Counts are in memory and a restart forgets them. |
| Hotlinked thumbnail | Without the link's cookie (when it has a password) or the token: nothing. With them: the thumbnail, which the link already shows. | Every thumbnail route checks the link; assets outside it answer like "not found"; `Referrer-Policy: no-referrer`, `noindex`, `private` caching; thumbnails carry no GPS (test `TestThumbnailsCarryNoGPS`). | A browser may keep thumbnails for 5 minutes after a revoke. |
| GPS leak | The place a photo was taken, from a downloaded original. | `strip_gps` (default) rewrites JPEGs with exiftool and refuses anything it cannot strip; the visitor JSON has no position field. | Positions in MPF images, Motion Photo trailers, maker notes and captions survive. Do not call a stripped file position-free. |
| Admin password guessing | The admin session, so everything. | Login takes only a password (12+ characters, bcrypt); 10 attempts per address and 10 failed per account per 15 minutes; the account limit never refuses the right password. | A determined attacker over many addresses gets 10 tries per 15 minutes: keep the password long and unique. |
| Stolen session | The admin, until the session ends. | Only the SHA-256 of the token is stored; the cookie is `HttpOnly`, `SameSite=Lax`, secure over HTTPS; `fotografia admin set-password` ends every session; expired sessions are removed daily. | A session lasts 30 days and is renewed on use once it is older than 15 days (`internal/api/auth/session.go`), so a stolen cookie that keeps being used never expires on its own. Only `fotografia admin set-password` ends all sessions; sign-out removes only the current one. No per-device list. |
| Leaked B2 key | The app key (in `/etc/fotografia/production.env`, root 600): read, write and delete on the one bucket. The PC key: read and write on the same bucket, no permanent delete. | Keys limited to one bucket; the PC key has no `deleteFiles` and the sync uses `rclone copy` only; the bucket keeps all versions, so an overwrite or delete the app makes (no VersionId) is recoverable in the console; the bucket stays private and presigned URLs last minutes to an hour (upload parts one hour). | The app key can permanently delete versions (`deleteFiles`, and object lock is off): against a leaked app key or a compromised VPS only the SSD copy protects the originals (object lock could later). Whoever holds the PC key can read every original and add or overwrite objects (old versions stay), and probably hide objects too (assumption to verify on the real bucket: `b2_hide_file` needs only `writeFiles`; hidden objects keep their versions). Rotate a key in the B2 console and update its one place. The PC's `rclone.conf` is not encrypted unless Gustavo sets an rclone config password. |
| Public repository | Source code and workflows, no secrets. | Keys, tokens and the domain never go into the repository; workflows pinned and audited (see Supply chain); secrets live in `/etc/fotografia/production.env` and GitHub's `production` environment. | The code is public, so security must not depend on hiding it. |
| The VPS | If compromised: the app key and the database. | Service runs as its own user, which cannot read the env file; deploys need the `production` environment and only master; backups of the database stay local. | Backups are on the same machine; a full VPS compromise loses the app key until it is rotated. |

## Known gaps

- A link is a bearer secret: whoever has it (and the password, if any) sees what it shows until it ends or is revoked. Passwords are not recoverable or changeable: make a new link.
- The lock counts per address and per link, in memory: a visitor can lock a link for 15 minutes by guessing wrong on purpose (the price of the per-link limit), and a restart forgets the counts.
- A visitor's thumbnails may sit in their browser for 5 minutes after a revoke (`max-age=300`).
- exiftool removes the standard EXIF, XMP and IPTC extension position tags, but cannot rewrite everything: a position in MPF secondary images, in the MP4 trailer of a Motion Photo, in a maker note or in a caption is not touched. Do not call a stripped file position-free.
- The PC sync cannot delete, so deletes are two steps (app, then PC); a file purged in the app but left on the PC returns to the bucket and goes straight to the Lixeira ([ops/sync.md](ops/sync.md)). Names that differ only in case are not handled on the PC side.
- The visitor listing is one response (no paging): fine for thousands of photos per link.

## When to update this file

When a change adds a new kind of data, a new external service, a new way in (route, upload, webhook), or a new secret.
