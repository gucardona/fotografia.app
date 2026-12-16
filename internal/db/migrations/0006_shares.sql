-- 0006_shares: the links that share a folder, an album or one photo with visitors (version 5 -> 6). Additive: it only
-- creates a table. Only the SHA-256 of a token is stored (token_hash), never the token: the link is shown once, when it
-- is made. target_id points at folders, albums or assets by target_type, with no foreign key (one column, three
-- tables). SQLite reuses ids, so deleting an album or purging a photo revokes its links in the same transaction
-- (no path deletes a folder). Failed password attempts are counted in memory,
-- not here (see docs/decisions.md).
--
-- Rollback (the previous binary refuses schema version 6): stop the service, restore <db>.pre-v5.bak, which the
-- first start with this migration saved before it ran, and start the previous binary. Restoring loses what was
-- written after the migration. The same effect by hand, with no copy, loses only the links (every link stops
-- working, which is also what a revoke does): DROP TABLE shares; PRAGMA user_version = 5;
CREATE TABLE shares (
  id            INTEGER PRIMARY KEY,
  token_hash    BLOB NOT NULL UNIQUE,
  target_type   TEXT NOT NULL CHECK (target_type IN ('folder','asset','album')),
  target_id     INTEGER NOT NULL,
  password_hash TEXT,
  can_download  TEXT NOT NULL DEFAULT 'none' CHECK (can_download IN ('none','jpeg','original')),
  strip_gps     INTEGER NOT NULL DEFAULT 1,
  expires_at    TEXT,
  revoked_at    TEXT,
  created_at    TEXT NOT NULL
);
