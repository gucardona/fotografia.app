package api

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"time"

	"fotografia/internal/db"
	"fotografia/internal/jobs"
	"fotografia/internal/storage"

	"fotografia/internal/api/httpx"
)

// Housekeeping removes expired sessions, ensures a daily backup, starts the scheduled index (precision: one check) and purges the trash and aborts stale uploads once a day (when the bucket is
// configured), until ctx is cancelled. A purge that fails is tried again at the next check.
func (s *Server) Housekeeping(ctx context.Context, every time.Duration) {
	var lastPurge, lastAbort time.Time
	var lastCopied string // the newest local backup already in the bucket; empty at start, so one copy goes up per start
	run := func() {
		now := s.Now().UTC()
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Format(httpx.TSLayout)); err != nil && ctx.Err() == nil {
			s.Log.Error("clean up sessions", "err", err)
		}
		if db.LastBackupAge(s.Cfg.BackupDir, now) > 24*time.Hour {
			if p, err := db.Backup(ctx, s.DB, s.Cfg.BackupDir, s.Cfg.BackupKeep, now); err != nil {
				if ctx.Err() == nil {
					s.Log.Error("backup", "err", err)
				}
			} else {
				s.Log.Info("backup", "path", p)
			}
		}
		if s.Cfg.B2.Bucket != "" {
			if name := newestBackup(s.Cfg.BackupDir); name != "" && name != lastCopied {
				if err := s.offsiteBackup(ctx, name); err != nil {
					if ctx.Err() == nil {
						s.Log.Error("offsite backup", "err", err)
					}
				} else {
					lastCopied = name
				}
			}
		}
		if s.Cfg.B2.Bucket != "" {
			s.autoIndex(ctx, now)
		}
		if s.Cfg.B2.Bucket != "" && now.Sub(lastPurge) >= 24*time.Hour {
			store, err := s.store()
			if err == nil {
				var n int
				if n, err = jobs.Purge(ctx, store, s.DB, s.Cfg.ThumbDir, now); n > 0 {
					s.Log.Info("trash purged", "assets", n)
				}
			}
			if err != nil && ctx.Err() == nil {
				s.Log.Error("purge the trash", "err", err)
			} else if err == nil {
				lastPurge = now
			}
		}
		if s.Cfg.B2.Bucket != "" && now.Sub(lastAbort) >= 24*time.Hour {
			store, err := s.store()
			if err == nil {
				var n int
				if n, err = jobs.AbortStale(ctx, store, s.DB, now, 24*time.Hour); n > 0 {
					s.Log.Info("stale uploads aborted", "uploads", n)
				}
			}
			if err != nil && ctx.Err() == nil {
				s.Log.Error("abort stale uploads", "err", err)
			} else if err == nil {
				lastAbort = now
			}
		}
	}
	run()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}

// _offsitePrefix is where the database backups live in the bucket; the index skips it.
const _offsitePrefix = "fotografia.app/_backups/"

// _offsiteKeep is how many backups stay in the bucket.
const _offsiteKeep = 30

// newestBackup is the file name of the newest local backup, or "" when there is none (the names sort by time).
func newestBackup(dir string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, "fotografia-*.db"))
	if len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return filepath.Base(matches[len(matches)-1])
}

// offsiteBackup uploads the local backup called name to the bucket and then drops all but the newest _offsiteKeep there.
// A delete that fails is only logged: the next upload lists again.
func (s *Server) offsiteBackup(ctx context.Context, name string) error {
	store, err := s.store()
	if err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(s.Cfg.BackupDir, name)) //nolint:gosec // name comes from globbing our own backup directory
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	key := _offsitePrefix + name
	if err := store.Put(ctx, key, f, info.Size()); err != nil {
		return err
	}
	s.Log.Info("offsite backup", "key", key)
	var keys []string
	if err := store.List(ctx, _offsitePrefix, func(o storage.Object) error { keys = append(keys, o.Key); return nil }); err != nil {
		s.Log.Error("offsite backup", "err", err)
		return nil
	}
	for len(keys) > _offsiteKeep {
		if err := store.Delete(ctx, keys[0]); err != nil && ctx.Err() == nil {
			s.Log.Error("offsite backup: delete an old copy", "key", keys[0], "err", err)
		}
		keys = keys[1:]
	}
	return nil
}
