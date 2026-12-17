-- 0008_asset_day: the day an asset belongs to, for the timeline and the day headings (version 7 -> 8). Additive: a
-- nullable column and an index. day is YYYY-MM-DD: the date part of taken_at when the camera wrote one, else the day
-- folder of the key (2026-09-06_Rio/), else NULL. Existing rows start NULL; the server fills them at start
-- (library.BackfillDays), so this migration stays fast and the fill can be repeated.
--
-- Rollback (the previous binary refuses schema version 8): stop the service, restore <db>.pre-v7.bak, which the first
-- start with this migration saved before it ran, and start the previous binary. Restoring loses what was written
-- after the migration. The same effect by hand, with no copy, loses only the day (the previous binary ignores it
-- anyway): DROP INDEX assets_day; ALTER TABLE assets DROP COLUMN day; PRAGMA user_version = 7;
ALTER TABLE assets ADD COLUMN day TEXT;
CREATE INDEX assets_day ON assets(COALESCE(day, '') DESC, id DESC) WHERE deleted_at IS NULL AND hidden = 0;
