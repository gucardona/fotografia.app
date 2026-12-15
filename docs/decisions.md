# Decisions

Every lasting decision about fotografia.app, newest first, with a link to where it is argued. New decisions get a line here in the same PR that makes them. A decision that replaces an older one says so, and the older line stays.

## 2026-12

| Date | Decision | Where |
|---|---|---|
| 2026-12-14 | The skeleton is copied from the sibling app and renamed. Sign-up, invites and every finance package are left out; login, logout, me, sessions, bcrypt and the cookie stay. `schema.sql` holds only `users` and `sessions` (version 1) and is frozen after the first deploy: later changes are additive migrations. | [spec](superpowers/specs/2026-12-14-fotografia-design.md) |
| 2026-12-14 | One admin, created on the server, no sign-up and no invite flow. Admin commands will be subcommands of the one binary. | [spec](superpowers/specs/2026-12-14-fotografia-design.md) |
| 2026-12-14 | The license is AGPL-3.0-only, as in the sibling app. Every dependency that ships must be MIT, BSD, Apache-2.0, ISC, public domain or OFL (fonts). | `LICENSE` |
| 2026-12-14 | Port 8003 on 127.0.0.1 (8002 is taken by another app on the VPS); system user, directories and unit are all named `fotografia`. CI builds for linux/arm64, the VPS architecture. | [ops/vps-setup.md](ops/vps-setup.md) |
| 2026-12-14 | Originals live only in B2; the browser uploads straight to B2 and the server redirects downloads to short-lived presigned URLs. | [spec](superpowers/specs/2026-12-14-fotografia-design.md) |
| 2026-12-15 | Thumbnails are two JPEGs (long edge 480 and 1920, never upscaled) in `thumbs/<id>/<size>.jpg` next to the database, made with exiftool and ffmpeg run without a shell, and regenerated on demand if the file is gone. Only a small allow-list of EXIF tags is stored (GPS included; it is stripped only when sharing). A video thumbnail is a frame, not a playable preview. | [spec](superpowers/specs/2026-12-14-fotografia-design.md) |
| 2026-12-15 | `assets.taken_at` is the camera's wall-clock time as written, `YYYY-MM-DDTHH:MM:SS`, with no `Z` (EXIF has no zone); when the camera recorded `OffsetTimeOriginal` the offset is added (`-03:00`). `thumb_failed` is set only when the file itself cannot be decoded; storage, disk and shutdown errors leave the asset to be retried, and `admin index --retry-failed` clears the marks. Requests regenerate a missing thumbnail only for assets already made, sharing the two worker slots with the job. | [vps-setup](ops/vps-setup.md) |
| 2026-12-15 | A folder's grid lists its assets and those of every folder under it (so an event shows all its days), ordered by `taken_at` then id with an opaque cursor, 200 per page; the client groups by the day in `taken_at`. A folder's cover must be a live asset of that subtree (422 otherwise). The metadata endpoint says whether a photo has GPS (`has_location`) and never returns the coordinates. | [spec](superpowers/specs/2026-12-14-fotografia-design.md) |
