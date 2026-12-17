package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"path"
	"strings"
	"time"

	"fotografia/internal/storage"
)

// Result counts what one Index run did: keys added, keys read again (size or ETag changed, or back from hidden),
// keys that left the bucket and were hidden, and keys that kept their content under a new name.
type Result struct {
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Hidden  int `json:"hidden"`
	Moved   int `json:"moved"`
	// Duplicates counts keys left out because another live asset has the same content; Failed, objects that could not be read.
	Duplicates int `json:"duplicates"`
	Failed     int `json:"failed"`
}

// _noFolder is the name of the folder for keys that do not follow the bucket layout, so Gustavo can fix them.
const _noFolder = "Sem pasta"

// row is an asset as the index remembers it from the database.
type row struct {
	id     int64
	key    string
	etag   string
	size   int64
	sha    string
	hidden bool
	live   bool // not in the trash
}

// Reading is how far the index is through the objects it has to read: the ones whose key is unknown or whose
// ETag or size changed, and that are not a remembered duplicate. Objects it skips in microseconds do not count.
type Reading struct {
	Done, Total           int
	DoneBytes, TotalBytes int64
}

// Index reconciles the database with the bucket: new keys become assets (hashed by streaming them once),
// keys whose size or ETag changed are read again, keys that left the bucket are hidden and the same content under
// a new key moves its row. It never deletes an asset row. Safe to run again at any time.
//
// A key whose content equals another live asset that is still in the bucket cannot have its own row (the live
// sha256 is unique): it is remembered in "skipped", counted in Duplicates and not downloaded again until its
// ETag or size changes. A trashed row whose key gets new content stays trashed. An object that cannot be read
// is logged by key, counted in Failed and left for the next run. Hiding only runs after a complete listing.
// onRead, when not nil, is called once the listing is done (nothing read yet) and after each object read.
func Index(ctx context.Context, store storage.Store, db *sql.DB, onRead func(Reading)) (Result, error) {
	var res Result
	byKey, byHash, err := load(ctx, db)
	if err != nil {
		return res, err
	}
	skipped, err := loadSkipped(ctx, db)
	if err != nil {
		return res, err
	}
	var objs []storage.Object
	listed := map[string]bool{}
	if err := store.List(ctx, "", func(o storage.Object) error {
		// a folder placeholder, or the marker B2's web console leaves in an "empty folder", is not a file;
		// Lightroom/ and Scripts/ hold the PC's catalog backups, presets and scripts, and fotografia.app/ the app's own
		// database backups; none of them are photos
		if !strings.HasSuffix(o.Key, "/") && path.Base(o.Key) != ".bzEmpty" &&
			!strings.HasPrefix(o.Key, "Lightroom/") && !strings.HasPrefix(o.Key, "Scripts/") && !strings.HasPrefix(o.Key, "fotografia.app/") {
			objs = append(objs, o)
			listed[o.Key] = true
		}
		return nil
	}); err != nil {
		return res, fmt.Errorf("list the bucket: %w", err)
	}
	var rd Reading
	for _, o := range objs {
		cur, known := byKey[o.Key]
		sk, wasSkipped := skipped[o.Key]
		indexed := known && cur.etag == o.ETag && cur.size == o.Size
		duplicate := wasSkipped && sk.etag == o.ETag && sk.size == o.Size
		if !indexed && !duplicate {
			rd.Total++
			rd.TotalBytes += o.Size
		}
	}
	if onRead != nil {
		onRead(rd)
	}
	folders := map[string]int64{}
	for _, o := range objs {
		cur, known := byKey[o.Key]
		if known && cur.etag == o.ETag && cur.size == o.Size {
			if cur.hidden {
				if _, err := db.ExecContext(ctx, `UPDATE assets SET hidden = 0 WHERE id = ?`, cur.id); err != nil {
					return res, err
				}
				res.Changed++
			}
			continue
		}
		sk, wasSkipped := skipped[o.Key]
		sha := sk.sha
		var stars *int
		var color string
		if !wasSkipped || sk.etag != o.ETag || sk.size != o.Size {
			sha, stars, color, err = hash(ctx, store, o.Key)
			rd.Done++
			rd.DoneBytes += o.Size
			if onRead != nil {
				onRead(rd)
			}
			if err != nil {
				slog.WarnContext(ctx, "index: cannot read object", "key", o.Key, "err", err)
				res.Failed++
				continue
			}
		}
		twin, twinned := byHash[sha]
		if twinned && twin.key != o.Key && listed[twin.key] {
			if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO skipped (key, etag, size, sha256) VALUES (?, ?, ?, ?)`, o.Key, o.ETag, o.Size, sha); err != nil {
				return res, err
			}
			if !wasSkipped {
				slog.WarnContext(ctx, "index: same content as another asset, skipped", "key", o.Key)
			}
			if known && cur.live { // the row described content this key no longer has: hide it, the twin keeps the content
				if _, err := db.ExecContext(ctx, `UPDATE assets SET hidden = 1 WHERE id = ?`, cur.id); err != nil {
					return res, err
				}
				if byHash[cur.sha].id == cur.id {
					delete(byHash, cur.sha)
				}
			}
			res.Duplicates++
			continue
		}
		id := cur.id
		switch {
		case known:
			_, err = db.ExecContext(ctx, `UPDATE assets SET sha256 = ?, size = ?, etag = ?, hidden = 0, thumb_failed = 0, width = NULL, height = NULL WHERE id = ?`, sha, o.Size, o.ETag, cur.id)
			res.Changed++
		case twinned:
			var fid int64
			if fid, err = folderOf(ctx, db, folders, o.Key); err == nil {
				_, err = db.ExecContext(ctx, `UPDATE assets SET key = ?, folder_id = ?, kind = ?, mime = ?, size = ?, etag = ?, hidden = 0, day = COALESCE(substr(taken_at, 1, 10), NULLIF(?, '')) WHERE id = ?`,
					o.Key, fid, kindOf(o.Key), mime.TypeByExtension(path.Ext(o.Key)), o.Size, o.ETag, DayOf(o.Key), twin.id)
			}
			id = twin.id
			delete(byKey, twin.key)
			res.Moved++
		default:
			var fid int64
			var added bool
			if fid, err = folderOf(ctx, db, folders, o.Key); err == nil {
				added, err = insert(ctx, db, fid, o, sha)
			}
			if added {
				res.Added++
			}
		}
		if err == nil && wasSkipped {
			_, err = db.ExecContext(ctx, `DELETE FROM skipped WHERE key = ?`, o.Key)
		}
		if err != nil {
			return res, fmt.Errorf("record %s: %w", o.Key, err)
		}
		if err == nil && isSidecar(o.Key) {
			_, err = db.ExecContext(ctx, `UPDATE assets SET rating = ?, label = NULLIF(?, '') WHERE key = ?`, stars, color, o.Key)
		}
		if err != nil {
			return res, fmt.Errorf("record %s: %w", o.Key, err)
		}
		r := row{id: id, key: o.Key, etag: o.ETag, size: o.Size, sha: sha, live: true}
		byKey[o.Key], byHash[sha] = r, r
	}
	for k, r := range byKey {
		if !listed[k] && !r.hidden {
			if _, err := db.ExecContext(ctx, `UPDATE assets SET hidden = 1 WHERE id = ?`, r.id); err != nil {
				return res, err
			}
			res.Hidden++
		}
	}
	for k := range skipped {
		if !listed[k] {
			if _, err := db.ExecContext(ctx, `DELETE FROM skipped WHERE key = ?`, k); err != nil {
				return res, err
			}
		}
	}
	if err := LinkSidecars(ctx, db); err != nil {
		return res, err
	}
	return res, LinkPairs(ctx, db)
}

// skip is what the index remembers of a duplicate it did not record as an asset.
type skip struct {
	etag string
	size int64
	sha  string
}

// loadSkipped reads the duplicates remembered from earlier runs, by key.
func loadSkipped(ctx context.Context, db *sql.DB) (map[string]skip, error) {
	rows, err := db.QueryContext(ctx, `SELECT key, etag, size, sha256 FROM skipped`)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := map[string]skip{}
	for rows.Next() {
		var k string
		var s skip
		if err := rows.Scan(&k, &s.etag, &s.size, &s.sha); err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, rows.Err()
}

// load reads every asset into a map by key and a map by content (live rows first, then trashed ones).
func load(ctx context.Context, db *sql.DB) (byKey, byHash map[string]row, err error) {
	rows, err := db.QueryContext(ctx, `SELECT id, key, etag, size, sha256, hidden, deleted_at IS NULL FROM assets`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close() //nolint:errcheck // read-only
	byKey, byHash = map[string]row{}, map[string]row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.key, &r.etag, &r.size, &r.sha, &r.hidden, &r.live); err != nil {
			return nil, nil, err
		}
		byKey[r.key] = r
		// a trashed row is a twin too (a leftover copy of a moved or trashed photo must not come back as a live row),
		// but a live one is preferred when the content is in both
		if old, ok := byHash[r.sha]; r.live || !ok || !old.live {
			byHash[r.sha] = r
		}
	}
	return byKey, byHash, rows.Err()
}

// hash streams the object once through SHA-256 and returns the hex digest. For a sidecar it also returns the stars
// and color the same bytes hold.
func hash(ctx context.Context, store storage.Store, key string) (sha string, stars *int, color string, err error) {
	rc, err := store.Get(ctx, key)
	if err != nil {
		return "", nil, "", err
	}
	defer rc.Close() //nolint:errcheck // read-only
	h := sha256.New()
	var w io.Writer = h
	var c capWriter
	if isSidecar(key) {
		w = io.MultiWriter(h, &c)
	}
	if _, err := io.Copy(w, rc); err != nil {
		return "", nil, "", err
	}
	if c.buf.Len() > 0 {
		stars, color = parseXMP(c.buf.Bytes())
	}
	return hex.EncodeToString(h.Sum(nil)), stars, color, nil
}

// insert records a new object and reports whether it did: a row that a concurrent run just made (same key or
// content) is left alone. A content that was purged goes straight to the trash instead of the gallery.
func insert(ctx context.Context, db *sql.DB, folderID int64, o storage.Object, sha string) (bool, error) {
	r, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO assets (folder_id, key, kind, sha256, size, etag, mime, day, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), CASE WHEN EXISTS (SELECT 1 FROM purged WHERE sha256 = ?) THEN ? END)`,
		folderID, o.Key, kindOf(o.Key), sha, o.Size, o.ETag, mime.TypeByExtension(path.Ext(o.Key)), DayOf(o.Key), sha, time.Now().UTC().Format("2006-01-02T15:04:05Z"))
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// kindOf classifies a key by its prefix and extension.
func kindOf(key string) string {
	switch strings.ToLower(path.Ext(key)) {
	case ".xmp":
		if strings.HasPrefix(key, "_presets/") {
			return "preset"
		}
		return "other" // a sidecar of a photo; its stars and color go to the photo (LinkSidecars)
	case ".arw", ".jpg", ".jpeg", ".heic", ".png":
		return "photo"
	case ".mp4", ".mov":
		return "video"
	}
	if strings.HasPrefix(key, "_presets/") {
		return "preset"
	}
	return "other"
}

// folderOf returns the id of the folder the key lives in, creating it and its parents. Keys that do not follow the
// bucket layout go to the folder "Sem pasta". cache holds the ids found during this run.
func folderOf(ctx context.Context, db *sql.DB, cache map[string]int64, key string) (int64, error) {
	if _, ok := ParseKey(key); !ok {
		return ensureFolder(ctx, db, cache, "")
	}
	return ensureFolder(ctx, db, cache, path.Dir(key))
}

// Refolder moves the assets still in "Sem pasta" whose key now follows the layout (the nested sub folders an older
// version did not accept) to their folder. The index skips unchanged keys, so it would never move them.
func Refolder(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT a.id, a.key FROM assets a JOIN folders f ON f.id = a.folder_id WHERE f.path = ''`)
	if err != nil {
		return err
	}
	moves := map[int64]string{}
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			_ = rows.Close()
			return err
		}
		if p, ok := ParseKey(key); ok && !p.Preset {
			moves[id] = key
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	cache := map[string]int64{}
	for id, key := range moves {
		fid, err := folderOf(ctx, db, cache, key)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `UPDATE assets SET folder_id = ? WHERE id = ?`, fid, id); err != nil {
			return err
		}
	}
	return nil
}

// ensureFolder returns the id of the folder with this bucket prefix (without the final slash), creating it and its
// parents when missing. The empty prefix is "Sem pasta".
func ensureFolder(ctx context.Context, db *sql.DB, cache map[string]int64, p string) (int64, error) {
	if id, ok := cache[p]; ok {
		return id, nil
	}
	var parent sql.NullInt64
	name := _noFolder
	if p != "" {
		name = path.Base(p)
		if dir := path.Dir(p); dir != "." {
			id, err := ensureFolder(ctx, db, cache, dir)
			if err != nil {
				return 0, err
			}
			parent = sql.NullInt64{Int64: id, Valid: true}
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO folders (parent_id, name, path) VALUES (?, ?, ?)`, parent, name, p); err != nil {
		return 0, err
	}
	var id int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM folders WHERE path = ?`, p).Scan(&id); err != nil {
		return 0, err
	}
	cache[p] = id
	return id, nil
}

// AddUploaded records an object the browser just sent and the server verified: its folder is made from the key like
// the index does, its etag stays empty so the next index run reads the bytes once and checks the hash the browser
// claimed. It returns the new asset's id; a taken key or a live twin comes back as a UNIQUE error.
func AddUploaded(ctx context.Context, db *sql.DB, key string, size int64, sha string) (int64, error) {
	fid, err := folderOf(ctx, db, map[string]int64{}, key)
	if err != nil {
		return 0, err
	}
	var id int64
	err = db.QueryRowContext(ctx, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag, mime, day) VALUES (?, ?, ?, ?, ?, '', ?, NULLIF(?, '')) RETURNING id`,
		fid, key, kindOf(key), sha, size, mime.TypeByExtension(path.Ext(key)), DayOf(key)).Scan(&id)
	return id, err
}
