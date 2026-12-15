package api

import (
	"context"
	"time"

	"fotografia/internal/db"
	"fotografia/internal/jobs"

	"fotografia/internal/api/httpx"
)

// Housekeeping removes expired sessions, ensures a daily backup and purges the trash once a day (when the bucket is
// configured), until ctx is cancelled. A purge that fails is tried again at the next check.
func (s *Server) Housekeeping(ctx context.Context, every time.Duration) {
	var lastPurge time.Time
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
