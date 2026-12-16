// Package jobs holds the background work that changes the bucket: purging the trash and moving folders.
package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"fotografia/internal/storage"
)

// TrashDays is how long a photo stays in the trash before Purge removes it for good.
const TrashDays = 30

// _ts is the layout of every stored timestamp (UTC, second precision).
const _ts = "2006-01-02T15:04:05Z"

// Purge removes the assets that were trashed more than TrashDays before now: the object (B2 keeps its versions,
// on purpose), the thumbnails under thumbDir, the row and its album entries; the sha256 goes to "purged" so the
// same file coming back from the PC lands in the trash. It is safe to run again at any time: an asset whose object
// cannot be deleted is logged by id and counted, its row stays for the next run, and the run goes on. It returns
// how many assets were purged, and an error when any failed.
func Purge(ctx context.Context, store storage.Store, db *sql.DB, thumbDir string, now time.Time) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM assets WHERE deleted_at IS NOT NULL AND deleted_at < ? ORDER BY id`,
		now.AddDate(0, 0, -TrashDays).UTC().Format(_ts))
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	done, failed := 0, 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return done, ctx.Err()
		}
		if err := PurgeOne(ctx, store, db, thumbDir, id, now); err != nil {
			slog.ErrorContext(ctx, "purge: asset kept for the next run", "asset", id, "err", err)
			failed++
			continue
		}
		done++
	}
	if failed > 0 {
		return done, fmt.Errorf("purge: %d of %d assets failed", failed, len(ids))
	}
	return done, nil
}

// PurgeOne removes one trashed asset for good, the way Purge does; an asset that is not in the trash is a sql.ErrNoRows.
func PurgeOne(ctx context.Context, store storage.Store, db *sql.DB, thumbDir string, id int64, now time.Time) error {
	var key, sha string
	if err := db.QueryRowContext(ctx, `SELECT key, sha256 FROM assets WHERE id = ? AND deleted_at IS NOT NULL`, id).Scan(&key, &sha); err != nil {
		return err
	}
	var live int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE key = ? AND id <> ? AND deleted_at IS NULL`, key, id).Scan(&live); err != nil {
		return err
	} else if live > 0 { // guard: the unique key makes it unlikely, but a live row's object is never deleted
		return fmt.Errorf("key %q is also used by a live asset", key)
	}
	// look again right before the delete: a restore since the read above must keep the object
	var still int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE id = ? AND key = ? AND deleted_at IS NOT NULL`, id, key).Scan(&still); err != nil {
		return err
	} else if still == 0 {
		return sql.ErrNoRows
	}
	if err := store.Delete(ctx, key); err != nil {
		return err
	}
	// a thumbnail that cannot be removed is only disk left behind: the row goes anyway
	if err := os.RemoveAll(filepath.Join(thumbDir, strconv.FormatInt(id, 10))); err != nil {
		slog.WarnContext(ctx, "purge: thumbnails left on disk", "asset", id, "err", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()                                                                                                //nolint:errcheck // a no-op after Commit
	res, err := tx.ExecContext(ctx, `DELETE FROM assets WHERE id = ? AND key = ? AND deleted_at IS NOT NULL`, id, key) // album entries go with it (cascade)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 { // restored after the check: the object is gone and the row lives
		slog.ErrorContext(ctx, "purge: object deleted but the asset is no longer in the trash", "asset", id, "key", key)
		return fmt.Errorf("asset %d was restored while it was being purged", id)
	}
	// SQLite reuses ids: a link to this photo must die with it, or it would open the next photo that gets the id
	if _, err := tx.ExecContext(ctx, `UPDATE shares SET revoked_at = COALESCE(revoked_at, ?) WHERE target_type = 'asset' AND target_id = ?`, now.UTC().Format(_ts), id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO purged (sha256, purged_at) VALUES (?, ?)`, sha, now.UTC().Format(_ts)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE folders SET cover_asset_id = NULL WHERE cover_asset_id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
