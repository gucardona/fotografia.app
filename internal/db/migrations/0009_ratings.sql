-- 0009_ratings: Lightroom stars and color labels (version 8 -> 9). Additive: two nullable columns and a re-kind. The
-- index used to call every .xmp a preset; only the ones under _presets/ are. The sidecars that sit next to a photo
-- become kind 'other'. assets.rating is 0..5 (NULL unknown), assets.label the text Lightroom wrote (NULL none). The
-- server copies a sidecar's values to its photo at start and after each index run (library.LinkSidecars).
--
-- Rollback (the previous binary refuses schema version 9): stop the service, restore <db>.pre-v8.bak, which the first
-- start with this migration saved before it ran, and start the previous binary. Restoring loses what was written
-- after the migration. The same effect by hand loses only the stars and colors (the previous binary ignores them, and
-- would call the sidecars presets again on its next index run): ALTER TABLE assets DROP COLUMN rating;
-- ALTER TABLE assets DROP COLUMN label; PRAGMA user_version = 8;
ALTER TABLE assets ADD COLUMN rating INTEGER;
ALTER TABLE assets ADD COLUMN label TEXT;
-- The sidecars indexed before this column existed are read again by the next index run: an empty etag never matches
-- the bucket's, so the index downloads them (they are small) and parses their stars and color.
UPDATE assets SET kind = 'other', etag = '' WHERE kind = 'preset' AND key NOT LIKE '\_presets/%' ESCAPE '\';
UPDATE assets SET etag = '' WHERE kind = 'other' AND lower(key) LIKE '%.xmp' AND key NOT LIKE '\_presets/%' ESCAPE '\';
