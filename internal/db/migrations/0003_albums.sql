-- 0003_albums: free collections of photos (version 2 -> 3). Additive: it only creates tables. Favorites
-- (assets.favorite) and covers (folders.cover_asset_id) already exist since 0002.
--
-- Rollback (the previous binary refuses schema version 3): stop the service, restore <db>.pre-v2.bak, which the
-- first start with this migration saved before it ran, and start the previous binary. Restoring loses what was
-- written after the migration. The same effect by hand, with no copy, loses only the albums:
-- DROP TABLE album_assets; DROP TABLE albums; PRAGMA user_version = 2;
CREATE TABLE albums (
  id             INTEGER PRIMARY KEY,
  name           TEXT NOT NULL,
  cover_asset_id INTEGER REFERENCES assets(id) ON DELETE SET NULL
);

CREATE TABLE album_assets (
  album_id INTEGER NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
  asset_id INTEGER NOT NULL REFERENCES assets(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  PRIMARY KEY (album_id, asset_id)
) WITHOUT ROWID;
CREATE INDEX album_assets_order ON album_assets(album_id, position);
