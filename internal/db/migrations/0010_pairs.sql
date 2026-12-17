-- 0010_pairs: a RAW points to its exported edit (version 9 -> 10). Additive: one nullable column and an index.
-- assets.edit_id is set on the RAW (.ARW) whose edit (.jpg, .jpeg, .png) sits in the same event with the same name; the
-- server computes it at start and after each index run (library.LinkPairs). ON DELETE SET NULL: a purged edit unlinks.
--
-- Rollback (the previous binary refuses schema version 10): stop the service, restore <db>.pre-v9.bak, which the first
-- start with this migration saved before it ran, and start the previous binary. Restoring loses what was written
-- after the migration. The same effect by hand loses nothing the previous binary uses: DROP INDEX assets_edit_id;
-- ALTER TABLE assets DROP COLUMN edit_id; PRAGMA user_version = 9;
ALTER TABLE assets ADD COLUMN edit_id INTEGER REFERENCES assets(id) ON DELETE SET NULL;
CREATE INDEX assets_edit_id ON assets(edit_id);
