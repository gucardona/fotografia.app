-- 0002_library: the library mirrored from the bucket (version 1 -> 2). Additive: it only creates tables.
--
-- Rollback (the previous binary refuses schema version 2): stop the service, restore <db>.pre-v1.bak, which the
-- first start with this migration saved before it ran, and start the previous binary. Restoring loses what was
-- written after the migration, but the bucket is the source of truth and `fotografia admin index` rebuilds the
-- library from it. The same effect by hand, with no copy: DROP TABLE skipped; DROP TABLE purged; DROP TABLE assets;
-- DROP TABLE folders; PRAGMA user_version = 1;
CREATE TABLE folders (
  id             INTEGER PRIMARY KEY,
  parent_id      INTEGER REFERENCES folders(id),
  name           TEXT NOT NULL,
  path           TEXT NOT NULL UNIQUE, -- the bucket prefix without the final slash; '' is "Sem pasta"
  cover_asset_id INTEGER
);

CREATE TABLE assets (
  id           INTEGER PRIMARY KEY,
  folder_id    INTEGER NOT NULL REFERENCES folders(id),
  key          TEXT NOT NULL UNIQUE,
  kind         TEXT NOT NULL CHECK (kind IN ('photo','video','preset','other')),
  sha256       TEXT NOT NULL,
  size         INTEGER NOT NULL,
  etag         TEXT NOT NULL,        -- the bucket's ETag when the object was last read
  mime         TEXT NOT NULL DEFAULT '',
  width        INTEGER,
  height       INTEGER,
  taken_at     TEXT,
  exif_json    TEXT,
  favorite     INTEGER NOT NULL DEFAULT 0,
  deleted_at   TEXT,                 -- in the trash
  hidden       INTEGER NOT NULL DEFAULT 0, -- the key is gone from the bucket; the row is never deleted by the index
  thumb_failed INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX assets_sha256_live ON assets(sha256) WHERE deleted_at IS NULL;
CREATE INDEX assets_folder ON assets(folder_id);

CREATE TABLE purged (
  sha256    TEXT PRIMARY KEY,
  purged_at TEXT NOT NULL
) WITHOUT ROWID;

-- Keys the index left out because another live asset has the same content. Remembered so they are counted, not
-- downloaded again, until their size or ETag changes.
CREATE TABLE skipped (
  key    TEXT PRIMARY KEY,
  etag   TEXT NOT NULL,
  size   INTEGER NOT NULL,
  sha256 TEXT NOT NULL
) WITHOUT ROWID;
