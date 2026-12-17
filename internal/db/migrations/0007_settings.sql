-- 0007_settings: settings the person changes in Ajustes, one row per key (version 6 -> 7). Additive: it only creates a
-- table. Keys today: auto_index (off, hourly, every6h or daily), auto_index_hour (0 to 23, used by daily) and
-- auto_index_last (the last automatic start, UTC, in the stored timestamp layout). No row means the default.
--
-- Rollback (the previous binary refuses schema version 7): stop the service, restore <db>.pre-v6.bak, which the first
-- start with this migration saved before it ran, and start the previous binary. Restoring loses what was written
-- after the migration. The same effect by hand, with no copy, loses only the settings (the defaults come back):
-- DROP TABLE settings; PRAGMA user_version = 6;
CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
