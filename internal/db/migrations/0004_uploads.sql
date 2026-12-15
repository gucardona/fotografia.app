-- 0004_uploads: the multipart uploads the browser sends straight to the bucket (version 3 -> 4). Additive: it only
-- creates a table. A row is "open" from the moment the upload is authorized until it is completed ("done") or
-- discarded ("aborted"); open rows are what the upload sheet offers to resume after a reload.
--
-- Rollback (the previous binary refuses schema version 4): stop the service, restore <db>.pre-v3.bak, which the
-- first start with this migration saved before it ran, and start the previous binary. Restoring loses what was
-- written after the migration. The same effect by hand, with no copy, loses only the open upload rows (the
-- multipart uploads themselves stay in the bucket until aborted there): DROP TABLE uploads; PRAGMA user_version = 3;
CREATE TABLE uploads (
  id         INTEGER PRIMARY KEY,
  key        TEXT NOT NULL,
  upload_id  TEXT NOT NULL,          -- the bucket's multipart upload id
  name       TEXT NOT NULL,          -- the file name as saved (the key's last part)
  size       INTEGER NOT NULL,
  sha256     TEXT NOT NULL,          -- what the browser said; the index hashes the bytes later
  folder     TEXT NOT NULL,          -- the key without the file name
  part_size  INTEGER NOT NULL,
  status     TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','done','aborted')),
  created_at TEXT NOT NULL
);
-- keys collide whatever their case: the PC's file system does not tell IMG_1.JPG from IMG_1.jpg
CREATE UNIQUE INDEX uploads_open_key ON uploads(key COLLATE NOCASE) WHERE status = 'open';
