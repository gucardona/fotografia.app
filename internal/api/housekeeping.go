package api

import (
	"context"
	"time"

	"fotografia/internal/db"

	"fotografia/internal/api/httpx"
)

// Housekeeping removes expired sessions and ensures a daily backup, until ctx is cancelled.
func (s *Server) Housekeeping(ctx context.Context, every time.Duration) {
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
