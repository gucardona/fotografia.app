package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"fotografia/internal/library"
	"fotografia/internal/storage"
)

// _maxCopy is the largest object one server-side copy can handle (S3 CopyObject, 5 GB). Store.Copy does not copy in
// parts, so a folder with a bigger file is refused up front instead of failing halfway.
const _maxCopy = 5 << 30

// ErrBusy means another folder move is queued or running; only one runs at a time.
var ErrBusy = errors.New("jobs: another folder move is running")

// Refused is a move that was not started and why, in pt-BR for the person; Conflict marks "something is already there".
type Refused struct {
	Msg      string
	Conflict bool
}

// Error returns the message.
func (e *Refused) Error() string { return e.Msg }

// moveItem is one asset of the subtree and where it goes.
type moveItem struct {
	id       int64
	from, to string
	size     int64
	hidden   bool // gone from the bucket: only the row changes
}

// subtree lists a folder and everything under it, with the folder id as its first parameter.
const subtree = `WITH RECURSIVE sub(id) AS (SELECT ? UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id)`

// plan checks a move against the library only (no bucket calls) and lists what it would touch. newPath comes back
// sanitized (library.CleanFolder). A folder that does not exist is a sql.ErrNoRows.
func plan(ctx context.Context, db *sql.DB, folderID int64, newPath string) (old, clean string, items []moveItem, err error) {
	if err = db.QueryRowContext(ctx, `SELECT path FROM folders WHERE id = ?`, folderID).Scan(&old); err != nil {
		return "", "", nil, err
	}
	if p, ok := library.ParseKey(old + "/x.jpg"); !ok || p.Preset {
		return "", "", nil, &Refused{Msg: "Esta pasta não pode ser movida"}
	}
	newPath, ok := library.CleanFolder(newPath)
	switch {
	case !ok:
		return "", "", nil, &Refused{Msg: "O novo lugar precisa seguir o padrão ano/AAAA-MM_Evento/AAAA-MM-DD_Local"}
	case newPath == old:
		return "", "", nil, &Refused{Msg: "A pasta já está nesse lugar"}
	case strings.HasPrefix(newPath, old+"/"):
		return "", "", nil, &Refused{Msg: "Não dá para mover uma pasta para dentro dela mesma"}
	}
	var taken int
	if err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM folders WHERE path = ?`, newPath).Scan(&taken); err != nil {
		return "", "", nil, err
	} else if taken > 0 {
		return "", "", nil, &Refused{Msg: "Já existe uma pasta nesse lugar", Conflict: true}
	}
	rows, err := db.QueryContext(ctx, subtree+` SELECT id, key, size, hidden FROM assets WHERE folder_id IN sub ORDER BY id`, folderID)
	if err != nil {
		return "", "", nil, err
	}
	defer rows.Close() //nolint:errcheck // read-only
	mine := map[string]bool{}
	for rows.Next() {
		var it moveItem
		if err = rows.Scan(&it.id, &it.from, &it.size, &it.hidden); err != nil {
			return "", "", nil, err
		}
		if !strings.HasPrefix(it.from, old+"/") {
			return "", "", nil, fmt.Errorf("asset %d: key %q is not under %q", it.id, it.from, old)
		}
		if it.to = newPath + it.from[len(old):]; !it.hidden && it.size > _maxCopy {
			return "", "", nil, &Refused{Msg: "Há arquivos maiores que 5 GB nesta pasta, que o armazenamento não copia de uma vez"}
		}
		if p, ok := library.ParseKey(it.to); !ok || p.Preset {
			return "", "", nil, &Refused{Msg: "Os arquivos não caberiam no padrão da biblioteca nesse lugar"}
		}
		mine[strings.ToLower(it.from)] = true
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		return "", "", nil, err
	}
	for _, it := range items {
		var k string
		err := db.QueryRowContext(ctx, `SELECT key FROM assets WHERE key = ? COLLATE NOCASE`, it.to).Scan(&k)
		if err == nil && !mine[strings.ToLower(k)] {
			return "", "", nil, &Refused{Msg: "Já existe um arquivo com o mesmo nome no destino: " + path.Base(it.to), Conflict: true}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", "", nil, err
		}
	}
	return old, newPath, items, nil
}

// MoveFolder moves a folder and everything under it to newPath (B2 has no rename): it copies every object to the
// new prefix server-side, checks each copy with Stat (present, same size), and only then, in one transaction, points
// the assets and folders at the new keys (asset ids stay, so albums and favorites survive). The old objects are
// deleted last; one that cannot be deleted is logged by key and stays, and the next index sees it as a duplicate of
// the moved asset, leaving the library alone. Nothing is ever overwritten: a destination key already in the bucket
// or the library refuses the move. If anything fails before the commit the originals stay, the copies this call made
// are deleted and the library does not change.
func MoveFolder(ctx context.Context, store storage.Store, db *sql.DB, folderID int64, newPath string) (err error) {
	old, newPath, items, err := plan(ctx, db, folderID, newPath)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.hidden {
			continue
		}
		if _, err := store.Stat(ctx, it.to); err == nil {
			return &Refused{Msg: "Já existe um arquivo no armazenamento com o mesmo nome no destino: " + path.Base(it.to), Conflict: true}
		} else if !errors.Is(err, storage.ErrNotFound) {
			return err
		}
	}

	var copied []string
	defer func() {
		if err == nil {
			return
		}
		for _, k := range copied { // only keys this call made: the loop above proved none existed
			var used int
			if qerr := db.QueryRowContext(context.WithoutCancel(ctx), `SELECT COUNT(*) FROM assets WHERE key = ?`, k).Scan(&used); qerr != nil || used > 0 {
				slog.Error("move: copy kept, a library row points at it", "key", k, "err", qerr) // never delete an object a row uses
				continue
			}
			if derr := store.Delete(context.WithoutCancel(ctx), k); derr != nil {
				slog.Warn("move: partial copy left in the bucket", "key", k, "err", derr)
			}
		}
	}()
	etags := map[int64]string{}
	for _, it := range items {
		if it.hidden {
			continue
		}
		copied = append(copied, it.to)
		if err = store.Copy(ctx, it.from, it.to); err != nil {
			return fmt.Errorf("copy %s: %w", it.from, err)
		}
		obj, serr := store.Stat(ctx, it.to)
		if serr != nil || obj.Size != it.size {
			return fmt.Errorf("copy %s: the copy does not match the original (%v)", it.from, serr)
		}
		etags[it.id] = obj.ETag
	}

	parent, err := library.EnsureFolder(ctx, db, path.Dir(newPath))
	if err != nil {
		return err
	}
	if err = commitMove(ctx, db, folderID, old, newPath, parent, items, etags); err != nil {
		return err
	}
	copied = nil // committed: the copies are the library now
	for _, it := range items {
		if it.hidden {
			continue
		}
		if derr := store.Delete(ctx, it.from); derr != nil {
			slog.Warn("move: old object kept, delete it by hand", "key", it.from, "err", derr)
		}
	}
	return nil
}

// commitMove rewrites the keys and folders in one transaction, and refuses if the folder's assets are no longer
// the ones that were copied (an upload or a purge during the move).
func commitMove(ctx context.Context, db *sql.DB, folderID int64, old, newPath string, parent int64, items []moveItem, etags map[int64]string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	var now int
	if err := tx.QueryRowContext(ctx, subtree+` SELECT COUNT(*) FROM assets WHERE folder_id IN sub`, folderID).Scan(&now); err != nil {
		return err
	}
	if now != len(items) {
		return errors.New("a pasta mudou durante a movimentação")
	}
	for _, it := range items {
		e, ok := etags[it.id]
		q := `UPDATE assets SET key = ?, day = COALESCE(substr(taken_at, 1, 10), NULLIF(?, '')) WHERE id = ? AND key = ?`
		args := []any{it.to, library.DayOf(it.to), it.id, it.from}
		if ok { // the copy's own ETag, so the index does not read the file again
			q, args = `UPDATE assets SET key = ?, etag = ?, day = COALESCE(substr(taken_at, 1, 10), NULLIF(?, '')) WHERE id = ? AND key = ?`, []any{it.to, e, library.DayOf(it.to), it.id, it.from}
		}
		if r, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		} else if n, _ := r.RowsAffected(); n != 1 {
			return errors.New("a pasta mudou durante a movimentação")
		}
	}
	rows, err := tx.QueryContext(ctx, subtree+` SELECT id, path FROM folders WHERE id IN sub`, folderID)
	if err != nil {
		return err
	}
	type fo struct {
		id   int64
		path string
	}
	var fs []fo
	for rows.Next() {
		var f fo
		if err := rows.Scan(&f.id, &f.path); err != nil {
			_ = rows.Close()
			return err
		}
		fs = append(fs, f)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, f := range fs {
		p := newPath + f.path[len(old):]
		q, args := `UPDATE folders SET path = ?, name = ? WHERE id = ?`, []any{p, path.Base(p), f.id}
		if f.id == folderID {
			q, args = `UPDATE folders SET path = ?, name = ?, parent_id = ? WHERE id = ?`, []any{p, path.Base(p), parent, f.id}
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StartMove queues a move after the library-only checks, or ErrBusy while another is unfinished, and returns the job id.
func StartMove(ctx context.Context, db *sql.DB, folderID int64, newPath string) (int64, error) {
	_, newPath, _, err := plan(ctx, db, folderID, newPath)
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.QueryRowContext(ctx, `INSERT INTO move_jobs (folder_id, new_path, created_at) VALUES (?, ?, ?) RETURNING id`,
		folderID, newPath, time.Now().UTC().Format(_ts)).Scan(&id)
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint") {
		return 0, ErrBusy
	}
	return id, err
}

// RunMove runs a queued job to the end and records how it ended; call it in the background. It finishes the
// record even when ctx is cancelled (shutdown), as a failure, and also when it cannot start, so one stuck job never
// blocks the next move.
func RunMove(ctx context.Context, store storage.Store, db *sql.DB, jobID int64) {
	finish := func(status, msg string) {
		if _, err := db.ExecContext(context.WithoutCancel(ctx), `UPDATE move_jobs SET status = ?, error = ?, finished_at = ? WHERE id = ? AND status IN ('queued','running')`,
			status, msg, time.Now().UTC().Format(_ts), jobID); err != nil {
			slog.ErrorContext(ctx, "move: cannot record the end", "job", jobID, "err", err)
		}
	}
	var folderID int64
	var newPath string
	if err := db.QueryRowContext(ctx, `SELECT folder_id, new_path FROM move_jobs WHERE id = ? AND status = 'queued'`, jobID).Scan(&folderID, &newPath); err != nil {
		slog.ErrorContext(ctx, "move: job not found", "job", jobID, "err", err)
		finish("failed", err.Error())
		return
	}
	if _, err := db.ExecContext(ctx, `UPDATE move_jobs SET status = 'running' WHERE id = ?`, jobID); err != nil {
		slog.ErrorContext(ctx, "move: cannot start", "job", jobID, "err", err)
		finish("failed", err.Error())
		return
	}
	if err := MoveFolder(ctx, store, db, folderID, newPath); err != nil {
		slog.ErrorContext(ctx, "move failed", "job", jobID, "err", err)
		finish("failed", err.Error())
		return
	}
	if err := library.LinkPairs(ctx, db); err != nil { // the keys changed; the next index run relinks if this fails
		slog.ErrorContext(ctx, "move: link the RAW pairs", "job", jobID, "err", err)
	}
	finish("done", "")
}

// MoveActive reports whether a move is queued or running. The index must not run then: it would see the half-made
// copies and the old objects as separate files.
func MoveActive(ctx context.Context, db *sql.DB) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM move_jobs WHERE status IN ('queued','running')`).Scan(&n)
	return n > 0, err
}

// FailInterrupted marks the jobs a restart left unfinished as failed, so nothing hangs in "movendo…".
// The copies such a job made stay in the bucket as extra keys the next index sees as duplicates; a new try refuses
// until they are deleted by hand.
func FailInterrupted(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `UPDATE move_jobs SET status = 'failed', error = 'interrompido', finished_at = ? WHERE status IN ('queued','running')`,
		time.Now().UTC().Format(_ts))
	return err
}
