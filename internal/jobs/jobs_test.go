package jobs_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"fotografia/internal/db"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
	"fotografia/internal/testutil"
)

const (
	_day1 = "2026/2026-09_Serra/2026-09-06_Rio/01-Originals/"
	_day2 = "2026/2026-09_Serra/2026-09-07_Lago/"
	_ts   = "2006-01-02T15:04:05Z"
)

// flaky fails the copies and deletes of the keys it is told to.
type flaky struct {
	storage.Store
	failCopy, failDelete map[string]bool
}

func (f *flaky) Copy(ctx context.Context, from, to string) error {
	if f.failCopy[to] {
		return errors.New("boom")
	}
	return f.Store.Copy(ctx, from, to)
}

func (f *flaky) Delete(ctx context.Context, key string) error {
	if f.failDelete[key] {
		return errors.New("boom")
	}
	return f.Store.Delete(ctx, key)
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// setup indexes a bucket of three photos (two in one day, one in another) and returns it with its store and database.
func setup(t *testing.T) (*fakes3.Server, *flaky, *sql.DB) {
	t.Helper()
	fake := fakes3.New(t, "b")
	st, err := storage.NewS3(storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	fake.Put(_day1+"a.jpg", []byte("aaa"))
	fake.Put(_day1+"b.jpg", []byte("bbbb"))
	fake.Put(_day2+"c.jpg", []byte("ccccc"))
	s := &flaky{Store: st, failCopy: map[string]bool{}, failDelete: map[string]bool{}}
	if _, err := library.Index(context.Background(), s, d, nil); err != nil {
		t.Fatal(err)
	}
	return fake, s, d
}

func exec(t *testing.T, d *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func count(t *testing.T, d *sql.DB, q string, args ...any) (n int) {
	t.Helper()
	if err := d.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func id(t *testing.T, d *sql.DB, key string) int64 {
	t.Helper()
	var n int64
	if err := d.QueryRow(`SELECT id FROM assets WHERE key = ?`, key).Scan(&n); err != nil {
		t.Fatalf("%s: %v", key, err)
	}
	return n
}

func TestPurgeRemovesOnlyWhatHasBeenTrashedFor30Days(t *testing.T) {
	fake, st, d := setup(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	thumbs := testutil.TempDir(t)
	old, recent, live := id(t, d, _day1+"a.jpg"), id(t, d, _day1+"b.jpg"), id(t, d, _day2+"c.jpg")
	exec(t, d, `UPDATE assets SET deleted_at = ? WHERE id = ?`, now.AddDate(0, 0, -31).Format(_ts), old)
	exec(t, d, `UPDATE assets SET deleted_at = ? WHERE id = ?`, now.AddDate(0, 0, -29).Format(_ts), recent)
	exec(t, d, `INSERT INTO albums (id, name) VALUES (1, 'x')`)
	exec(t, d, `INSERT INTO album_assets (album_id, asset_id, position) VALUES (1, ?, 0), (1, ?, 1)`, old, live)
	exec(t, d, `UPDATE folders SET cover_asset_id = ?`, old)
	for _, i := range []int64{old, recent} {
		dir := filepath.Join(thumbs, strconv.FormatInt(i, 10))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "small.jpg"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	n, err := jobs.Purge(context.Background(), st, d, thumbs, now)
	if err != nil || n != 1 {
		t.Fatalf("Purge = %d, %v; want 1, nil", n, err)
	}
	if _, ok := fake.Data(_day1 + "a.jpg"); ok {
		t.Error("the object of the purged asset is still in the bucket")
	}
	for _, k := range []string{_day1 + "b.jpg", _day2 + "c.jpg"} {
		if _, ok := fake.Data(k); !ok {
			t.Errorf("%s was deleted", k)
		}
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE id = ?`, old) != 0 || count(t, d, `SELECT COUNT(*) FROM assets`) != 2 {
		t.Error("only the purged asset's row should be gone")
	}
	if count(t, d, `SELECT COUNT(*) FROM purged WHERE sha256 = ?`, sum("aaa")) != 1 || count(t, d, `SELECT COUNT(*) FROM purged`) != 1 {
		t.Error("the purged sha256, and only it, should be remembered")
	}
	if count(t, d, `SELECT COUNT(*) FROM album_assets`) != 1 || count(t, d, `SELECT COUNT(*) FROM folders WHERE cover_asset_id = ?`, old) != 0 {
		t.Error("the album membership and the cover of the purged asset should be gone")
	}
	if _, err := os.Stat(filepath.Join(thumbs, strconv.FormatInt(old, 10))); !os.IsNotExist(err) {
		t.Error("the thumbnails of the purged asset are still on disk")
	}
	if _, err := os.Stat(filepath.Join(thumbs, strconv.FormatInt(recent, 10), "small.jpg")); err != nil {
		t.Error("the thumbnails of an asset still in the trash were deleted")
	}

	if n, err := jobs.Purge(context.Background(), st, d, thumbs, now); err != nil || n != 0 {
		t.Errorf("a second run = %d, %v; want 0, nil", n, err)
	}

	// the same content coming back from the PC goes straight to the trash
	fake.Put(_day1+"a.jpg", []byte("aaa"))
	if _, err := library.Index(context.Background(), st, d, nil); err != nil {
		t.Fatal(err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key = ? AND deleted_at IS NOT NULL`, _day1+"a.jpg") != 1 {
		t.Error("a purged hash that came back should be in the trash")
	}
}

func TestPurgeKeepsTheRowWhenTheObjectCannotBeDeleted(t *testing.T) {
	fake, st, d := setup(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	exec(t, d, `UPDATE assets SET deleted_at = ? WHERE key IN (?, ?)`, now.AddDate(0, 0, -40).Format(_ts), _day1+"a.jpg", _day1+"b.jpg")
	st.failDelete[_day1+"a.jpg"] = true

	n, err := jobs.Purge(context.Background(), st, d, testutil.TempDir(t), now)
	if n != 1 || err == nil {
		t.Fatalf("Purge = %d, %v; want 1 and an error naming the failure", n, err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key = ?`, _day1+"a.jpg") != 1 || count(t, d, `SELECT COUNT(*) FROM purged WHERE sha256 = ?`, sum("aaa")) != 0 {
		t.Error("an asset whose object was not deleted must stay, and its hash must not be remembered")
	}
	if _, ok := fake.Data(_day1 + "b.jpg"); ok {
		t.Error("the run stopped at the first failure instead of going on")
	}
	delete(st.failDelete, _day1+"a.jpg")
	if n, err := jobs.Purge(context.Background(), st, d, testutil.TempDir(t), now); err != nil || n != 1 {
		t.Errorf("the next run = %d, %v; want it to finish the job", n, err)
	}
}

func TestMoveFolderCopiesVerifiesUpdatesThenDeletes(t *testing.T) {
	fake, st, d := setup(t)
	a, c := id(t, d, _day1+"a.jpg"), id(t, d, _day2+"c.jpg")
	exec(t, d, `INSERT INTO albums (id, name) VALUES (1, 'x')`)
	exec(t, d, `INSERT INTO album_assets (album_id, asset_id, position) VALUES (1, ?, 0)`, a)
	exec(t, d, `UPDATE assets SET favorite = 1 WHERE id = ?`, a)
	var fid int64
	if err := d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra'`).Scan(&fid); err != nil {
		t.Fatal(err)
	}

	if err := jobs.MoveFolder(context.Background(), st, d, fid, "2026/2026-09_Serra Azul"); err != nil { // sanitized on the way
		t.Fatal(err)
	}
	moved := strings.Replace(_day1, "Serra", "Serra-Azul", 1)
	for old, data := range map[string]string{_day1 + "a.jpg": "aaa", _day1 + "b.jpg": "bbbb", _day2 + "c.jpg": "ccccc"} {
		if _, ok := fake.Data(old); ok {
			t.Errorf("%s is still in the bucket", old)
		}
		if got, ok := fake.Data(strings.Replace(old, "Serra", "Serra-Azul", 1)); !ok || string(got) != data {
			t.Errorf("%s was not copied", old)
		}
	}
	var key, etag string
	var fav bool
	if err := d.QueryRow(`SELECT key, etag, favorite FROM assets WHERE id = ?`, a).Scan(&key, &etag, &fav); err != nil || key != moved+"a.jpg" || !fav || etag == "" {
		t.Errorf("asset a: key %q, favorite %v, etag %q, %v", key, fav, etag, err)
	}
	if count(t, d, `SELECT COUNT(*) FROM album_assets WHERE asset_id = ?`, a) != 1 || id(t, d, moved+"a.jpg") != a || id(t, d, strings.Replace(_day2, "Serra", "Serra-Azul", 1)+"c.jpg") != c {
		t.Error("ids and album membership must survive the move")
	}
	if count(t, d, `SELECT COUNT(*) FROM folders WHERE path LIKE '2026/2026-09_Serra/%' OR path = '2026/2026-09_Serra'`) != 0 ||
		count(t, d, `SELECT COUNT(*) FROM folders WHERE path IN ('2026/2026-09_Serra-Azul', '2026/2026-09_Serra-Azul/2026-09-06_Rio/01-Originals')`) != 2 ||
		count(t, d, `SELECT COUNT(*) FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.key NOT LIKE f.path || '/%'`) != 0 {
		t.Error("folders must follow their assets to the new prefix")
	}
	// the index finds nothing new: same keys, same etags, nothing hidden
	if r, err := library.Index(context.Background(), st, d, nil); err != nil || r.Added+r.Changed+r.Hidden+r.Moved+r.Duplicates != 0 {
		t.Errorf("index after the move = %+v, %v; want no change", r, err)
	}
}

func TestMoveFolderLeavesTheOriginalsWhenACopyFails(t *testing.T) {
	fake, st, d := setup(t)
	var fid int64
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra'`).Scan(&fid)
	st.failCopy["2026/2026-09_Azul/2026-09-07_Lago/c.jpg"] = true

	err := jobs.MoveFolder(context.Background(), st, d, fid, "2026/2026-09_Azul")
	if err == nil {
		t.Fatal("want the copy error")
	}
	for _, k := range []string{_day1 + "a.jpg", _day1 + "b.jpg", _day2 + "c.jpg"} {
		if _, ok := fake.Data(k); !ok {
			t.Errorf("%s was deleted", k)
		}
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/a.jpg"); ok {
		t.Error("a partial copy made by the job was left in the bucket")
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key LIKE '2026/2026-09_Azul/%'`) != 0 || count(t, d, `SELECT COUNT(*) FROM folders WHERE path LIKE '%Azul%'`) != 0 {
		t.Error("the library must not change when a copy fails")
	}
}

func TestMoveFolderKeepsOldKeyWhenItsDeleteFails(t *testing.T) {
	fake, st, d := setup(t)
	var fid int64
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra'`).Scan(&fid)
	st.failDelete[_day1+"a.jpg"] = true
	if err := jobs.MoveFolder(context.Background(), st, d, fid, "2026/2026-09_Azul"); err != nil {
		t.Fatalf("a failed delete of an old key is only logged: %v", err)
	}
	if _, ok := fake.Data(_day1 + "a.jpg"); !ok {
		t.Fatal("the failing delete should have left the old key")
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key LIKE '2026/2026-09_Azul/%'`) != 3 {
		t.Error("the library must point at the new keys")
	}
	// the leftover is the same content as a live asset: the next index calls it a duplicate and leaves the library alone
	if r, err := library.Index(context.Background(), st, d, nil); err != nil || r.Duplicates != 1 || r.Added != 0 || r.Hidden != 0 {
		t.Errorf("index = %+v, %v; want one duplicate", r, err)
	}
}

func TestMoveFolderRefuses(t *testing.T) {
	fake, st, d := setup(t)
	var ev, day int64
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra'`).Scan(&ev)
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra/2026-09-06_Rio'`).Scan(&day)
	fake.Put("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/b.jpg", []byte("elsewhere")) // an object the library does not know
	exec(t, d, `INSERT INTO folders (name, path) VALUES ('2026-09_Lua', '2026/2026-09_Lua')`)
	var lua int64
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Lua'`).Scan(&lua)
	exec(t, d, `INSERT INTO folders (name, path) VALUES ('2026-09-06_Rio', '2026/2026-09_Lua/2026-09-06_Rio')`)
	var ref *jobs.Refused

	for name, c := range map[string]struct {
		folder   int64
		to       string
		conflict bool
	}{
		"into itself":           {ev, "2026/2026-09_Serra/2026-09-08_X", false},
		"not in the layout":     {ev, "../etc", false},
		"the same place":        {ev, "2026/2026-09_Serra", false},
		"a folder that exists":  {day, "2026/2026-09_Lua/2026-09-06_Rio", true},
		"a key in the bucket":   {ev, "2026/2026-09_Azul", true},
		"a deeper layout":       {day, "2026/2026-09_Serra/2026-09-06_Rio/01-Originals", false},
		"a folder that is gone": {999, "2026/2026-09_Y", false},
	} {
		err := jobs.MoveFolder(context.Background(), st, d, c.folder, c.to)
		if c.folder == 999 {
			if !errors.Is(err, sql.ErrNoRows) {
				t.Errorf("%s: %v, want no rows", name, err)
			}
			continue
		}
		if !errors.As(err, &ref) || ref.Conflict != c.conflict {
			t.Errorf("%s: %v, want a refusal (conflict %v)", name, err, c.conflict)
		}
	}
	if _, ok := fake.Data(_day1 + "a.jpg"); !ok || count(t, d, `SELECT COUNT(*) FROM assets WHERE key LIKE '2026/2026-09_Serra/%'`) != 3 {
		t.Error("a refused move must change nothing")
	}
	// the store copies in one request, up to 5 GB
	exec(t, d, `UPDATE assets SET size = ? WHERE key = ?`, 6<<30, _day2+"c.jpg")
	if err := jobs.MoveFolder(context.Background(), st, d, ev, "2026/2026-09_Big"); !errors.As(err, &ref) || ref.Conflict {
		t.Errorf("a file over 5 GB: %v, want a refusal", err)
	}
	exec(t, d, `UPDATE assets SET size = 5 WHERE key = ?`, _day2+"c.jpg")
	// a library key that differs only in case is taken too
	exec(t, d, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag) VALUES (?, '2026/2026-09_Up/2026-09-06_Rio/01-Originals/A.JPG', 'photo', 'zz', 1, '')`, lua)
	if err := jobs.MoveFolder(context.Background(), st, d, ev, "2026/2026-09_Up"); !errors.As(err, &ref) || !ref.Conflict {
		t.Errorf("a destination key taken in another case: %v", err)
	}
}

func TestMoveJobs(t *testing.T) {
	fake, st, d := setup(t)
	ctx := context.Background()
	var ev int64
	_ = d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra'`).Scan(&ev)

	job, err := jobs.StartMove(ctx, d, ev, "2026/2026-09_Azul")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.StartMove(ctx, d, ev, "2026/2026-09_Outro"); !errors.Is(err, jobs.ErrBusy) {
		t.Errorf("a second job while one is unfinished: %v, want ErrBusy", err)
	}
	jobs.RunMove(ctx, st, d, job)
	var status, msg string
	_ = d.QueryRow(`SELECT status, error FROM move_jobs WHERE id = ?`, job).Scan(&status, &msg)
	if status != "done" || msg != "" {
		t.Errorf("job = %s %q, want done", status, msg)
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-07_Lago/c.jpg"); !ok {
		t.Error("the job did not move the folder")
	}

	// a failing job is marked failed with the reason, and frees the slot
	st.failCopy["2026/2026-09_Fim/2026-09-07_Lago/c.jpg"] = true
	job, err = jobs.StartMove(ctx, d, ev, "2026/2026-09_Fim")
	if err != nil {
		t.Fatal(err)
	}
	jobs.RunMove(ctx, st, d, job)
	_ = d.QueryRow(`SELECT status, error FROM move_jobs WHERE id = ?`, job).Scan(&status, &msg)
	if status != "failed" || !strings.Contains(msg, "boom") {
		t.Errorf("job = %s %q, want failed with the error", status, msg)
	}

	// a restart marks what was running as interrupted
	if job, err = jobs.StartMove(ctx, d, ev, "2026/2026-09_Outro"); err != nil {
		t.Fatal(err)
	}
	exec(t, d, `UPDATE move_jobs SET status = 'running' WHERE id = ?`, job)
	if err := jobs.FailInterrupted(ctx, d); err != nil {
		t.Fatal(err)
	}
	_ = d.QueryRow(`SELECT status, error FROM move_jobs WHERE id = ?`, job).Scan(&status, &msg)
	if status != "failed" || msg != "interrompido" {
		t.Errorf("job = %s %q, want failed, interrompido", status, msg)
	}
}

// hook runs fn after the n-th Copy, and fails the Copies of the keys in fail from then on.
type hook struct {
	storage.Store
	n, at  int
	fn     func()
	fail   map[string]bool
	sizeUp bool // Stat of a moved key lies about the size
	onDel  func()
}

func (h *hook) Copy(ctx context.Context, from, to string) error {
	if h.fail[to] {
		return errors.New("boom")
	}
	err := h.Store.Copy(ctx, from, to)
	if h.n++; h.n == h.at && h.fn != nil {
		h.fn()
	}
	return err
}

func (h *hook) Stat(ctx context.Context, key string) (storage.Object, error) {
	o, err := h.Store.Stat(ctx, key)
	if h.sizeUp && err == nil && strings.Contains(key, "Azul") {
		o.Size++
	}
	return o, err
}

func (h *hook) Delete(ctx context.Context, key string) error {
	if h.onDel != nil {
		h.onDel()
	}
	return h.Store.Delete(ctx, key)
}

func serraID(t *testing.T, d *sql.DB, p string) (n int64) {
	t.Helper()
	if err := d.QueryRow(`SELECT id FROM folders WHERE path = ?`, p).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPurgeOfAnAssetRestoredMidDeleteIsAnErrorAndKeepsTheRow(t *testing.T) {
	_, st, d := setup(t)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	a := id(t, d, _day1+"a.jpg")
	exec(t, d, `UPDATE assets SET deleted_at = ? WHERE id = ?`, now.AddDate(0, 0, -40).Format(_ts), a)
	h := &hook{Store: st.Store, onDel: func() { exec(t, d, `UPDATE assets SET deleted_at = NULL WHERE id = ?`, a) }} // the restore lands between the check and the delete
	n, err := jobs.Purge(context.Background(), h, d, testutil.TempDir(t), now)
	if n != 0 || err == nil {
		t.Fatalf("Purge = %d, %v; want 0 and an error", n, err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE id = ? AND deleted_at IS NULL`, a) != 1 || count(t, d, `SELECT COUNT(*) FROM purged`) != 0 {
		t.Error("the restored asset must stay live and its hash must not be remembered")
	}
}

func TestRollbackKeepsACopyThatARowPointsAt(t *testing.T) {
	fake, st, d := setup(t)
	ev := serraID(t, d, "2026/2026-09_Serra")
	h := &hook{Store: st.Store, at: 1, fail: map[string]bool{"2026/2026-09_Azul/2026-09-07_Lago/c.jpg": true}}
	h.fn = func() { // a row now uses the key just copied
		exec(t, d, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag) VALUES (?, '2026/2026-09_Azul/2026-09-06_Rio/01-Originals/a.jpg', 'photo', 'zz', 1, '')`, ev)
	}
	if err := jobs.MoveFolder(context.Background(), h, d, ev, "2026/2026-09_Azul"); err == nil {
		t.Fatal("want the copy error")
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/a.jpg"); !ok {
		t.Error("an object a row points at was deleted by the rollback")
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/b.jpg"); ok {
		t.Error("an unreferenced partial copy was left")
	}
}

func TestIndexDoesNotBringATrashedPhotoBackAfterAMove(t *testing.T) {
	fake, st, d := setup(t)
	a := id(t, d, _day1+"a.jpg")
	exec(t, d, `UPDATE assets SET deleted_at = '2026-12-01T00:00:00Z' WHERE id = ?`, a)
	st.failDelete[_day1+"a.jpg"] = true // the old key stays
	if err := jobs.MoveFolder(context.Background(), st, d, serraID(t, d, "2026/2026-09_Serra"), "2026/2026-09_Azul"); err != nil {
		t.Fatal(err)
	}
	// a copy an interrupted move left, of the same trashed content
	fake.Put("2026/2026-09_Lua/2026-09-06_Rio/a.jpg", []byte("aaa"))
	r, err := library.Index(context.Background(), st, d, nil)
	if err != nil || r.Duplicates != 2 || r.Added != 0 {
		t.Errorf("index = %+v, %v; want the two leftovers as duplicates", r, err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE sha256 = ?`, sum("aaa")) != 1 || count(t, d, `SELECT COUNT(*) FROM assets WHERE id = ? AND deleted_at IS NOT NULL AND key LIKE '%Azul%'`, a) != 1 {
		t.Error("the trashed photo must stay one trashed row at its new key")
	}
	if _, err := d.Exec(`UPDATE assets SET deleted_at = NULL WHERE id = ?`, a); err != nil {
		t.Errorf("restoring it: %v", err)
	}
}

func TestMoveFolderCommitFailureRemovesTheCopies(t *testing.T) {
	fake, st, d := setup(t)
	ev := serraID(t, d, "2026/2026-09_Serra")
	h := &hook{Store: st.Store, at: 3, fn: func() { // an upload lands in the folder after the list was read
		exec(t, d, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag) VALUES (?, ?, 'photo', 'new', 1, '')`, ev, "2026/2026-09_Serra/d.jpg")
	}}
	err := jobs.MoveFolder(context.Background(), h, d, ev, "2026/2026-09_Azul")
	if err == nil || !strings.Contains(err.Error(), "mudou durante") {
		t.Fatalf("err = %v", err)
	}
	for _, k := range []string{_day1 + "a.jpg", _day1 + "b.jpg", _day2 + "c.jpg"} {
		if _, ok := fake.Data(k); !ok {
			t.Errorf("%s was deleted", k)
		}
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key LIKE '%Azul%'`) != 0 || count(t, d, `SELECT COUNT(*) FROM folders WHERE path LIKE '%Azul%'`) != 0 {
		t.Error("the library changed")
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-07_Lago/c.jpg"); ok {
		t.Error("the copies were left in the bucket")
	}
}

func TestMoveFolderStatSizeMismatchFailsAndCleansUp(t *testing.T) {
	fake, st, d := setup(t)
	h := &hook{Store: st.Store, sizeUp: true}
	err := jobs.MoveFolder(context.Background(), h, d, serraID(t, d, "2026/2026-09_Serra"), "2026/2026-09_Azul")
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := fake.Data(_day1 + "a.jpg"); !ok {
		t.Error("the original was deleted")
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/a.jpg"); ok {
		t.Error("the bad copy was left")
	}
}

func TestMoveFolderKeepsATrashedAssetConsistentAndLeavesSiblingsAlone(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put("2026/2026-09_Serra-Catarinense/2026-09-06_Rio/s.jpg", []byte("sib"))
	if _, err := library.Index(context.Background(), st, d, nil); err != nil {
		t.Fatal(err)
	}
	exec(t, d, `UPDATE assets SET deleted_at = '2026-12-01T00:00:00Z' WHERE key = ?`, _day2+"c.jpg")
	if err := jobs.MoveFolder(context.Background(), st, d, serraID(t, d, "2026/2026-09_Serra"), "2026/2026-09_Azul"); err != nil {
		t.Fatal(err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.key NOT LIKE f.path || '/%'`) != 0 {
		t.Error("an asset's key is outside its folder")
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE key = '2026/2026-09_Azul/2026-09-07_Lago/c.jpg' AND deleted_at IS NOT NULL`) != 1 {
		t.Error("the trashed asset should be trashed at the new key")
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-07_Lago/c.jpg"); !ok {
		t.Error("its object was not copied")
	}
	if _, ok := fake.Data("2026/2026-09_Serra-Catarinense/2026-09-06_Rio/s.jpg"); !ok || count(t, d, `SELECT COUNT(*) FROM assets WHERE key = '2026/2026-09_Serra-Catarinense/2026-09-06_Rio/s.jpg'`) != 1 {
		t.Error("the sibling folder was touched")
	}
}

func TestRunMoveFreesTheSlotWhenItCannotStart(t *testing.T) {
	_, st, d := setup(t)
	ev := serraID(t, d, "2026/2026-09_Serra")
	job, err := jobs.StartMove(context.Background(), d, ev, "2026/2026-09_Azul")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, d, `UPDATE move_jobs SET status = 'running' WHERE id = ?`, job) // not "queued": RunMove cannot take it
	jobs.RunMove(context.Background(), st, d, job)
	if count(t, d, `SELECT COUNT(*) FROM move_jobs WHERE status = 'failed'`) != 1 {
		t.Error("a job that could not start must be marked failed")
	}
	if _, err := jobs.StartMove(context.Background(), d, ev, "2026/2026-09_Azul"); err != nil {
		t.Errorf("the next move is blocked: %v", err)
	}
}

// The day of an asset without a camera date follows its key when the day folder is renamed; a dated one keeps the camera's.
func TestMoveFolderUpdatesTheDayFromTheNewKey(t *testing.T) {
	_, st, d := setup(t)
	exec(t, d, `UPDATE assets SET day = '2026-09-06' WHERE key LIKE ?`, _day1+"%")
	exec(t, d, `UPDATE assets SET taken_at = '2025-01-02T03:04:05', day = '2025-01-02' WHERE key = ?`, _day1+"b.jpg")
	var fid int64
	if err := d.QueryRow(`SELECT id FROM folders WHERE path = '2026/2026-09_Serra/2026-09-06_Rio'`).Scan(&fid); err != nil {
		t.Fatal(err)
	}
	if err := jobs.MoveFolder(context.Background(), st, d, fid, "2026/2026-09_Serra/2026-09-09_Rio"); err != nil {
		t.Fatal(err)
	}
	var a, b string
	if err := d.QueryRow(`SELECT (SELECT day FROM assets WHERE key LIKE '%09_Rio/01-Originals/a.jpg'), (SELECT day FROM assets WHERE key LIKE '%09_Rio/01-Originals/b.jpg')`).Scan(&a, &b); err != nil {
		t.Fatal(err)
	}
	if a != "2026-09-09" || b != "2025-01-02" {
		t.Errorf("days after the move = %q and %q, want 2026-09-09 and 2025-01-02", a, b)
	}
}

func TestMovingTheExportToAnotherEventUnpairsTheRAW(t *testing.T) {
	_, st, d := setup(t)
	a := id(t, d, _day1+"a.jpg")
	exec(t, d, `INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) SELECT 100, id, ?, 'photo', 'raw', 1, 'e' FROM folders WHERE path = ?`,
		_day2+"a.ARW", strings.TrimSuffix(_day2, "/"))
	if err := library.LinkPairs(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE id = 100 AND edit_id = ?`, a) != 1 {
		t.Fatal("the RAW is not linked to its export before the move")
	}
	job, err := jobs.StartMove(context.Background(), d, serraID(t, d, "2026/2026-09_Serra/2026-09-06_Rio"), "2026/2026-10_Mar/2026-10-06_Rio")
	if err != nil {
		t.Fatal(err)
	}
	jobs.RunMove(context.Background(), st, d, job)
	if count(t, d, `SELECT COUNT(*) FROM move_jobs WHERE id = ? AND status = 'done'`, job) != 1 {
		t.Fatal("the move did not finish")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM assets WHERE id = 100 AND edit_id IS NOT NULL`); n != 0 {
		t.Error("the RAW is still linked to an export moved to another event")
	}
}
