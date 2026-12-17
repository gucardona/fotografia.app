# Daily database backup copied to the bucket

Decided with Gustavo on 2026-12-17. Today the daily SQLite backup (`internal/api/housekeeping.go`, `internal/db/backup.go`) only lives on the VPS disk, next to the database. Losing the VPS loses favorites, albums, shares, the trash and the admin password; the photos survive in B2, the organisation does not.

## Design

1. **Where:** the same bucket, under `fotografia.app/_backups/<backup file name>` (the same name `db.Backup` writes, e.g. `fotografia-2026-12-17T030000Z.db`). `fotografia.app/` is the app's own area of the bucket.
2. **`storage.Store` gains `Put(ctx, key string, r io.Reader, size int64) error`** (a plain S3 PutObject; the backup is a few MB). The S3 implementation, `internal/storage/fakes3` and any test fakes implement it.
3. **When:** in the housekeeping loop, when the bucket is configured, after the local backup step: if the newest local backup has not been copied yet (in memory: the name last copied; at start nothing is copied, so the newest local file goes up once), upload it. A failure is logged (`offsite backup`, with the error) and retried at the next hourly check. Success logs `offsite backup` with the key.
4. **Retention:** after a successful upload, list `fotografia.app/_backups/` and delete all but the 30 newest (by key name, which sorts by time). A delete that fails is logged and left for the next run. The bucket keeps deleted versions ("Keep all versions"), which is intended.
5. **The index ignores `fotografia.app/`** at the bucket root, like `Lightroom/` and `Scripts/` (`internal/library/index.go`), with the same kind of test.
6. **`scripts/sync.ps1` excludes `/fotografia.app/**`** (so `.db` files never come down into `D:\Fotos`); `docs/ops/sync.md` says so.
7. **Docs:** `docs/ops/vps-setup.md` gets a short "Restore the database" section: stop the service, download the newest `fotografia.app/_backups/*.db` (B2 console or `rclone copy`), put it at `FOTOGRAFIA_DB_PATH` owned by `fotografia`, run `fotografia admin index` with the service stopped (as the doc already says after a restore), start the service. `docs/ops/b2-setup.md` mentions the prefix and that the app key's `writeFiles`/`deleteFiles` cover it. The design spec notes the exception in the "never skipped silently" line.
8. **Out of scope:** a separate bucket, encryption beyond the bucket's SSE-B2, a restore command, backups of thumbnails (they are rebuilt by the index).

## Tests

- storage: `Put` against fakes3 round-trips (Get returns the bytes).
- housekeeping: with a bucket, the newest local backup is uploaded under `fotografia.app/_backups/`; not uploaded twice; a failed Put is retried at the next run; with 32 backups in the prefix only the 30 newest stay; without a bucket nothing is uploaded and the local backup still happens.
- library: keys under `fotografia.app/` are not indexed; `2026/fotografia.app/x.jpg` still is.

## Done when

`gofmt`, `go vet`, `go test -race ./...` pass (golangci-lint in CI); web untouched unless needed; docs updated.
