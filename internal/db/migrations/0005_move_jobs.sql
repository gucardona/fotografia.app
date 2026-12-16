-- 0005_move_jobs: the folder moves and renames that run in the background (version 4 -> 5). Additive: it only
-- creates a table. A job is "queued" when requested, "running" while its objects are copied and "done" or "failed"
-- after; a restart marks the unfinished ones failed ("interrompido"). The unique index lets only one job be
-- unfinished at a time.
--
-- Rollback (the previous binary refuses schema version 5): stop the service, restore <db>.pre-v4.bak, which the
-- first start with this migration saved before it ran, and start the previous binary. Restoring loses what was
-- written after the migration. The same effect by hand, with no copy, loses only the job history:
-- DROP TABLE move_jobs; PRAGMA user_version = 4;
CREATE TABLE move_jobs (
  id          INTEGER PRIMARY KEY,
  folder_id   INTEGER NOT NULL REFERENCES folders(id),
  new_path    TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','done','failed')),
  error       TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  finished_at TEXT
);
CREATE UNIQUE INDEX move_jobs_one_unfinished ON move_jobs((1)) WHERE status IN ('queued','running');
