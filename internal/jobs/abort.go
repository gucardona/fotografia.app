package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"fotografia/internal/storage"
)

// AbortStale aborts the multipart uploads in the bucket that were started more than maxAge before now, and marks
// their uploads rows "aborted". An upload is kept when its row exists and is younger than maxAge, even if the bucket
// says it is older. The age is measured from the start: uploads.created_at is written once and a resume does not
// bump it, so an upload resumed more than maxAge after it began can be aborted and then restarts from scratch (no
// data is lost, the file is still on the device). The check on both times only guards against clock skew. Any bucket
// upload older than maxAge with no row is aborted, other tools' included (rclone does not resume S3 multipart across
// runs, so one lasting 24 h or more is very unlikely). Open rows older than maxAge whose upload no longer exists in
// the bucket are marked "aborted" too. A failing abort is logged by upload id
// and counted, the run goes on, and the error says how many failed. It returns how many uploads it aborted; running
// it again is harmless.
func AbortStale(ctx context.Context, store storage.Store, db *sql.DB, now time.Time, maxAge time.Duration) (int, error) {
	cutoff := now.Add(-maxAge)
	cutoffTS := cutoff.UTC().Format(_ts)
	ups, err := store.ListUnfinished(ctx)
	if err != nil {
		return 0, err
	}
	inBucket := make(map[string]bool, len(ups))
	done, failed := 0, 0
	for _, u := range ups {
		inBucket[u.UploadID] = true
		if !u.Initiated.Before(cutoff) {
			continue
		}
		var rowAt string
		err := db.QueryRowContext(ctx, `SELECT created_at FROM uploads WHERE upload_id = ? AND status = 'open'`, u.UploadID).Scan(&rowAt)
		if err != nil && err != sql.ErrNoRows {
			return done, err
		}
		if err == nil && rowAt >= cutoffTS { // a young row: it is in use
			continue
		}
		if err := store.AbortMultipart(ctx, u.Key, u.UploadID); err != nil {
			slog.ErrorContext(ctx, "abort stale: upload kept for the next run", "upload", u.UploadID, "err", err)
			failed++
			continue
		}
		if _, err := db.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE upload_id = ? AND status = 'open'`, u.UploadID); err != nil {
			return done, err
		}
		done++
	}
	rows, err := db.QueryContext(ctx, `SELECT upload_id FROM uploads WHERE status = 'open' AND created_at < ?`, cutoffTS)
	if err != nil {
		return done, err
	}
	var gone []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return done, err
		}
		if !inBucket[id] {
			gone = append(gone, id)
		}
	}
	if err := rows.Close(); err != nil {
		return done, err
	}
	for _, id := range gone {
		if _, err := db.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE upload_id = ? AND status = 'open'`, id); err != nil {
			return done, err
		}
	}
	if failed > 0 {
		return done, fmt.Errorf("abort stale uploads: %d of %d failed", failed, failed+done)
	}
	return done, nil
}
