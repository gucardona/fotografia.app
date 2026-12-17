package library_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	"fotografia/internal/db"
	"fotografia/internal/library"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
	"fotografia/internal/testutil"
)

// countingStore counts the Get calls, the downloads the index pays for.
type countingStore struct {
	storage.Store
	gets int
}

func (c *countingStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	c.gets++
	return c.Store.Get(ctx, key)
}

// setup returns a fake bucket, a store over it and an empty database.
func setup(t *testing.T) (*fakes3.Server, *countingStore, *sql.DB) {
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
	return fake, &countingStore{Store: st}, d
}

func run(t *testing.T, st storage.Store, d *sql.DB) library.Result {
	t.Helper()
	r, err := library.Index(context.Background(), st, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func one(t *testing.T, d *sql.DB, q string, args ...any) (s string) {
	t.Helper()
	if err := d.QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return s
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

const _day = "2026/2026-09_Serra/2026-09-06_Rastro/01-Originals/"

func TestIndexPaginatesPlacesFoldersAndIsIdempotent(t *testing.T) {
	fake, st, d := setup(t)
	for i := 0; i < 2500; i++ {
		fake.Put(fmt.Sprintf("%sDSC%05d.ARW", _day, i), []byte(fmt.Sprint("photo-", i)))
	}
	fake.Put("random/file.jpg", []byte("stray"))
	fake.Put("_presets/look.xmp", []byte("preset"))
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("event only"))

	if r := run(t, st, d); r.Added != 2503 || r.Changed+r.Hidden+r.Moved != 0 {
		t.Fatalf("first run = %+v, want 2503 added", r)
	}
	if n := one(t, d, `SELECT COUNT(*) FROM assets`); n != "2503" {
		t.Fatalf("%s assets", n)
	}
	if got := one(t, d, `SELECT f.name FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.key = 'random/file.jpg'`); got != "Sem pasta" {
		t.Errorf("stray key in folder %q, want Sem pasta", got)
	}
	if got := one(t, d, `SELECT kind FROM assets WHERE key = '_presets/look.xmp'`); got != "preset" {
		t.Errorf("preset kind = %q", got)
	}
	if got := one(t, d, `SELECT f.name || '<' || p.name || '<' || g.name FROM assets a JOIN folders f ON f.id = a.folder_id
		JOIN folders p ON p.id = f.parent_id JOIN folders g ON g.id = p.parent_id WHERE a.key = ?`, _day+"DSC00000.ARW"); got != "01-Originals<2026-09-06_Rastro<2026-09_Serra" {
		t.Errorf("folder chain = %q", got)
	}
	if got := one(t, d, `SELECT kind || sha256 FROM assets WHERE key = ?`, _day+"DSC00007.ARW"); got != "photo"+sum("photo-7") {
		t.Errorf("kind and sha256 = %q", got)
	}

	gets := st.gets
	if r := run(t, st, d); r != (library.Result{}) || st.gets != gets {
		t.Fatalf("second run = %+v with %d new downloads, want nothing", r, st.gets-gets)
	}
}

func TestIndexHidesGoneKeysAndNeverDeletesRows(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.ARW", []byte("a"))
	fake.Put(_day+"b.ARW", []byte("b"))
	run(t, st, d)

	fake.Delete(_day + "a.ARW")
	if r := run(t, st, d); r.Hidden != 1 {
		t.Fatalf("run = %+v, want 1 hidden", r)
	}
	if got := one(t, d, `SELECT COUNT(*) || hidden FROM assets WHERE key = ?`, _day+"a.ARW"); got != "11" {
		t.Errorf("row of the gone key: count and hidden = %q, want the row kept with hidden 1", got)
	}
	if r := run(t, st, d); r != (library.Result{}) {
		t.Errorf("hiding twice: %+v", r)
	}

	fake.Put(_day+"a.ARW", []byte("a"))
	if r := run(t, st, d); r.Changed != 1 {
		t.Errorf("a key that came back = %+v, want 1 changed", r)
	}
	if got := one(t, d, `SELECT hidden FROM assets WHERE key = ?`, _day+"a.ARW"); got != "0" {
		t.Errorf("hidden = %s after the key came back", got)
	}
}

func TestIndexCountsTheSameContentAtANewKeyAsMoved(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.ARW", []byte("same"))
	run(t, st, d)
	id := one(t, d, `SELECT id FROM assets`)

	fake.Delete(_day + "a.ARW")
	fake.Put("2026/2026-09_Serra/2026-09-xx_Criciuma/01-Originals/a.ARW", []byte("same"))
	if r := run(t, st, d); r.Moved != 1 || r.Added != 0 || r.Hidden != 0 {
		t.Fatalf("run = %+v, want 1 moved", r)
	}
	if got := one(t, d, `SELECT id || key FROM assets`); got != id+"2026/2026-09_Serra/2026-09-xx_Criciuma/01-Originals/a.ARW" {
		t.Errorf("the same row should follow the content to the new key, got %q", got)
	}
	if got := one(t, d, `SELECT COUNT(*) FROM assets`); got != "1" {
		t.Errorf("%s rows after a move", got)
	}
}

func TestIndexReadsAgainWhenTheETagChanges(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("v1"))
	run(t, st, d)
	if _, err := d.Exec(`UPDATE assets SET width = 5, height = 5`); err != nil { // as if its thumbnail was made
		t.Fatal(err)
	}
	fake.Put(_day+"a.jpg", []byte("version two"))
	if r := run(t, st, d); r.Changed != 1 || r.Added != 0 {
		t.Fatalf("run = %+v, want 1 changed", r)
	}
	if got := one(t, d, `SELECT sha256 || size FROM assets`); got != sum("version two")+"11" {
		t.Errorf("sha256 and size = %q", got)
	}
	if got := one(t, d, `SELECT COUNT(*) FROM assets WHERE width IS NULL`); got != "1" {
		t.Errorf("a changed asset keeps its old dimensions, so its thumbnail is never made again")
	}
}

func TestIndexSendsAPurgedHashStraightToTheTrash(t *testing.T) {
	fake, st, d := setup(t)
	if _, err := d.Exec(`INSERT INTO purged (sha256, purged_at) VALUES (?, '2026-01-01T00:00:00Z')`, sum("back")); err != nil {
		t.Fatal(err)
	}
	fake.Put(_day+"back.jpg", []byte("back"))
	fake.Put(_day+"new.jpg", []byte("new"))
	run(t, st, d)
	if got := one(t, d, `SELECT COUNT(*) FROM assets WHERE deleted_at IS NOT NULL AND key = ?`, _day+"back.jpg"); got != "1" {
		t.Error("the purged file came back to the gallery")
	}
	if got := one(t, d, `SELECT COUNT(*) FROM assets WHERE deleted_at IS NULL`); got != "1" {
		t.Errorf("%s live assets, want only new.jpg", got)
	}
}

func TestIndexCountsDuplicatesAndDoesNotDownloadThemAgain(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("twin"))
	fake.Put(_day+"b.jpg", []byte("twin"))
	if r := run(t, st, d); r.Added != 1 || r.Duplicates != 1 {
		t.Fatalf("run = %+v, want 1 added and 1 duplicate", r)
	}
	gets := st.gets
	if r := run(t, st, d); r.Duplicates != 1 || r.Added+r.Changed != 0 || st.gets != gets {
		t.Fatalf("second run = %+v with %d downloads, want the duplicate counted and none read", r, st.gets-gets)
	}

	fake.Delete(_day + "b.jpg") // the twin leaves: nothing is remembered about it
	run(t, st, d)
	if got := one(t, d, `SELECT COUNT(*) FROM skipped`); got != "0" {
		t.Errorf("%s skipped rows after the twin left", got)
	}
	fake.Put(_day+"b.jpg", []byte("twin"))
	fake.Delete(_day + "a.jpg") // now b is the only holder of the content: the old row moves to it
	if r := run(t, st, d); r.Moved != 1 || r.Duplicates != 0 {
		t.Errorf("run = %+v, want a move", r)
	}
}

func TestIndexKnownKeyThatBecomesATwinKeepsNoStaleRow(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("one"))
	fake.Put(_day+"b.jpg", []byte("two"))
	run(t, st, d)
	fake.Put(_day+"b.jpg", []byte("one")) // b now equals a
	if r := run(t, st, d); r.Duplicates != 1 || r.Changed != 0 {
		t.Fatalf("run = %+v, want 1 duplicate", r)
	}
	if got := one(t, d, `SELECT hidden FROM assets WHERE key = ?`, _day+"b.jpg"); got != "1" {
		t.Errorf("b's row still shows content it no longer has (hidden = %s)", got)
	}
	fake.Put(_day+"b.jpg", []byte("three")) // and then changes again
	if r := run(t, st, d); r.Changed != 1 || r.Duplicates != 0 {
		t.Fatalf("run = %+v, want b back as changed", r)
	}
	if got := one(t, d, `SELECT hidden || sha256 FROM assets WHERE key = ?`, _day+"b.jpg"); got != "0"+sum("three") {
		t.Errorf("b = %q", got)
	}
}

// failingStore fails to read one key.
type failingStore struct {
	storage.Store
	bad string
}

func (f failingStore) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if key == f.bad {
		return nil, fmt.Errorf("boom")
	}
	return f.Store.Get(ctx, key)
}

func TestIndexGoesOnWhenOneObjectCannotBeRead(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("a"))
	fake.Put(_day+"b.jpg", []byte("b"))
	if r := run(t, failingStore{st, _day + "a.jpg"}, d); r.Failed != 1 || r.Added != 1 {
		t.Fatalf("run = %+v, want 1 failed and 1 added", r)
	}
	if r := run(t, st, d); r.Added != 1 {
		t.Fatalf("next run = %+v, want the failed key added", r)
	}
}

func TestIndexIgnoresB2FolderMarkers(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+".bzEmpty", []byte{})
	fake.Put(_day+"a.jpg", []byte("a"))
	if r := run(t, st, d); r.Added != 1 {
		t.Fatalf("run = %+v, want only a.jpg", r)
	}
}

func TestIndexIgnoresTheLightroomAndScriptsPrefixes(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put("Lightroom/Gustavo Photos/Backups/2026-12-01.zip", []byte("zip"))
	fake.Put("Lightroom/Presets/warm.xmp", []byte("xmp"))
	fake.Put("Scripts/backup-b2.bat", []byte("bat"))
	fake.Put("2026/Lightroom/x.jpg", []byte("x")) // only the bucket root is ignored
	fake.Put(_day+"a.jpg", []byte("a"))
	if r := run(t, st, d); r.Added != 2 {
		t.Fatalf("run = %+v, want only a.jpg and 2026/Lightroom/x.jpg", r)
	}
}

func TestIndexIgnoresTheAppsOwnPrefix(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put("fotografia.app/_backups/fotografia-20261217-030000.db", []byte("db"))
	fake.Put("2026/fotografia.app/x.jpg", []byte("x")) // only the bucket root is ignored
	fake.Put(_day+"a.jpg", []byte("a"))
	if r := run(t, st, d); r.Added != 2 {
		t.Fatalf("run = %+v, want only a.jpg and 2026/fotografia.app/x.jpg", r)
	}
}

// An uploaded asset keeps the hash the browser claimed until the index reads the bytes: a wrong claim is corrected.
func TestIndexRehashesAnUploadedAsset(t *testing.T) {
	fake, st, d := setup(t)
	key := "2026/2026-09_Serra/a.jpg"
	fake.Put(key, []byte("real bytes"))
	id, err := library.AddUploaded(context.Background(), d, key, 10, "claimed")
	if err != nil {
		t.Fatal(err)
	}
	var folder string
	if err := d.QueryRow(`SELECT f.path FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.id = ?`, id).Scan(&folder); err != nil || folder != "2026/2026-09_Serra" {
		t.Fatalf("folder %q, %v", folder, err)
	}
	if r := run(t, st, d); r.Changed != 1 || st.gets != 1 {
		t.Fatalf("result %+v, %d downloads", r, st.gets)
	}
	sum := sha256.Sum256([]byte("real bytes"))
	var sha string
	if err := d.QueryRow(`SELECT sha256 FROM assets WHERE id = ?`, id).Scan(&sha); err != nil || sha != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha %q, %v", sha, err)
	}
}

func TestIndexReportsReadingOnlyForWhatItReads(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("aa"))
	fake.Put(_day+"b.jpg", []byte("bbb"))
	run(t, st, d)
	fake.Put(_day+"c.jpg", []byte("cccc"))
	fake.Put(_day+"copy.jpg", []byte("aa")) // a duplicate is read once, then remembered

	var got []library.Reading
	if _, err := library.Index(context.Background(), st, d, func(r library.Reading) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	want := []library.Reading{{Total: 2, TotalBytes: 6}, {Done: 1, Total: 2, DoneBytes: 2, TotalBytes: 6}, {Done: 2, Total: 2, DoneBytes: 6, TotalBytes: 6}}
	if len(got) != len(want) {
		t.Fatalf("calls = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] && i != 1 { // the two new objects may be read in either order
			t.Errorf("call %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	got = nil
	if _, err := library.Index(context.Background(), st, d, func(r library.Reading) { got = append(got, r) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != (library.Reading{}) {
		t.Errorf("third run calls = %+v, want one empty report (the duplicate is remembered)", got)
	}
}

func TestIndexWritesTheDayFromTheKeyAndMovesItWithTheAsset(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_day+"a.jpg", []byte("a"))
	fake.Put("2026/2026-12_Evento/b.jpg", []byte("b"))
	fake.Put("2026/2026-09_Serra/2026-09-xx_Rio/c.jpg", []byte("c"))
	run(t, st, d)
	for key, want := range map[string]string{_day + "a.jpg": "2026-09-06", "2026/2026-12_Evento/b.jpg": "", "2026/2026-09_Serra/2026-09-xx_Rio/c.jpg": ""} {
		if got := one(t, d, `SELECT COALESCE(day, '') FROM assets WHERE key = ?`, key); got != want {
			t.Errorf("day of %s = %q, want %q", key, got, want)
		}
	}
	// the same content under another day folder: the row moves and its day follows, unless the camera dated it
	fake.Delete(_day + "a.jpg")
	fake.Put("2026/2026-09_Serra/2026-09-07_Rio/a.jpg", []byte("a"))
	run(t, st, d)
	if got := one(t, d, `SELECT day FROM assets WHERE key = '2026/2026-09_Serra/2026-09-07_Rio/a.jpg'`); got != "2026-09-07" {
		t.Errorf("day after the move = %q", got)
	}
	if _, err := d.Exec(`UPDATE assets SET taken_at = '2025-01-02T03:04:05' WHERE key LIKE '%2026-09-07_Rio/a.jpg'`); err != nil {
		t.Fatal(err)
	}
	fake.Delete("2026/2026-09_Serra/2026-09-07_Rio/a.jpg")
	fake.Put("2026/2026-09_Serra/2026-09-08_Rio/a.jpg", []byte("a"))
	run(t, st, d)
	if got := one(t, d, `SELECT day FROM assets WHERE key LIKE '%2026-09-08_Rio/a.jpg'`); got != "2025-01-02" {
		t.Errorf("day of a dated asset after the move = %q, want the camera's", got)
	}
}

func TestAddUploadedWritesTheDay(t *testing.T) {
	_, _, d := setup(t)
	id, err := library.AddUploaded(context.Background(), d, _day+"u.jpg", 1, "h")
	if err != nil {
		t.Fatal(err)
	}
	if got := one(t, d, `SELECT day FROM assets WHERE id = ?`, id); got != "2026-09-06" {
		t.Errorf("day = %q", got)
	}
}

func TestBackfillDaysFillsWhatIsEmptyOnceAndLeavesTheRest(t *testing.T) {
	_, _, d := setup(t)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := d.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO folders (id, name, path) VALUES (1, 'x', '')`)
	for i, r := range [][2]any{{_day + "a.jpg", nil}, {_day + "b.jpg", "2025-01-02T03:04:05"}, {"2026/2026-12_Evento/c.jpg", nil}} {
		exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag, taken_at) VALUES (1, ?, 'photo', ?, 1, 'e', ?)`, r[0], fmt.Sprint("h", i), r[1])
	}
	exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag, day) VALUES (1, '2026/2026-12_Evento/d.jpg', 'photo', 'hd', 1, 'e', '2000-01-01')`)
	for range 2 { // the second run changes nothing
		if err := library.BackfillDays(context.Background(), d); err != nil {
			t.Fatal(err)
		}
		got := one(t, d, `SELECT group_concat(COALESCE(day, '-'), ',') FROM (SELECT day FROM assets ORDER BY id)`)
		if got != "2026-09-06,2025-01-02,-,2000-01-01" {
			t.Fatalf("days = %s", got)
		}
	}
}

func TestRefolderMovesTheAssetsOfNestedSubFoldersOutOfSemPasta(t *testing.T) {
	_, _, d := setup(t)
	if _, err := d.Exec(`INSERT INTO folders (id, name, path) VALUES (1, 'Sem pasta', '')`); err != nil {
		t.Fatal(err)
	}
	for i, k := range []string{"2026/2026-09_Serra/2026-09-06_Rio/02-Exports/1-JPG/a.jpg", "stray.jpg"} {
		if _, err := d.Exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag) VALUES (1, ?, 'photo', ?, 1, 'e')`, k, fmt.Sprint("h", i)); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // the second run changes nothing
		if err := library.Refolder(context.Background(), d); err != nil {
			t.Fatal(err)
		}
		got := one(t, d, `SELECT group_concat(f.path, ',') FROM (SELECT folder_id FROM assets ORDER BY id) a JOIN folders f ON f.id = a.folder_id`)
		if got != "2026/2026-09_Serra/2026-09-06_Rio/02-Exports/1-JPG," {
			t.Fatalf("folders = %q", got)
		}
	}
	if n := one(t, d, `SELECT COUNT(*) FROM folders WHERE path = '2026/2026-09_Serra/2026-09-06_Rio/02-Exports'`); n != "1" {
		t.Fatalf("parent folder made %s times", n)
	}
}

const _sidecarDir = "2026/2026-09_Serra/2026-09-06_Rastro/01-Originals/"

func xmpRating(stars int, label string) []byte {
	return []byte(fmt.Sprintf(`<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/" xmp:Rating="%d" xmp:Label="%s"/></rdf:RDF></x:xmpmeta>`, stars, label))
}

func rating(t *testing.T, d *sql.DB, key string) string {
	t.Helper()
	return one(t, d, `SELECT COALESCE(rating, 'null') || '/' || COALESCE(label, 'null') FROM assets WHERE key = ?`, key)
}

func TestIndexLinksASidecarToItsPhoto(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_sidecarDir+"DSC00815.ARW", []byte("raw"))
	fake.Put(_sidecarDir+"dsc00815.jpg", []byte("jpg, another case"))
	fake.Put(_sidecarDir+"DSC00815.xmp", xmpRating(3, "Vermelho"))
	fake.Put(_sidecarDir+"DSC00816.ARW", []byte("other raw"))
	fake.Put(_sidecarDir+"DSC008150.ARW", []byte("a longer name"))
	run(t, st, d)
	if got := one(t, d, `SELECT kind FROM assets WHERE key LIKE '%.xmp'`); got != "other" {
		t.Errorf("sidecar kind = %q, want other", got)
	}
	for key, want := range map[string]string{
		_sidecarDir + "DSC00815.xmp": "3/Vermelho", _sidecarDir + "DSC00815.ARW": "3/Vermelho", _sidecarDir + "dsc00815.jpg": "3/Vermelho",
		_sidecarDir + "DSC00816.ARW": "null/null", _sidecarDir + "DSC008150.ARW": "null/null",
	} {
		if got := rating(t, d, key); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}

	// the sidecar changes: the photo follows
	fake.Put(_sidecarDir+"DSC00815.xmp", xmpRating(5, "Azul"))
	run(t, st, d)
	if got := rating(t, d, _sidecarDir+"DSC00815.ARW"); got != "5/Azul" {
		t.Errorf("after the sidecar changed = %s, want 5/Azul", got)
	}

	// the sidecar goes: the photo keeps what it had
	fake.Delete(_sidecarDir + "DSC00815.xmp")
	run(t, st, d)
	if got := rating(t, d, _sidecarDir+"DSC00815.ARW"); got != "5/Azul" {
		t.Errorf("after the sidecar left = %s, want the last values", got)
	}
}

func TestIndexLinksASidecarIndexedBeforeItsPhoto(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_sidecarDir+"DSC00815.xmp", xmpRating(2, ""))
	run(t, st, d)
	fake.Put(_sidecarDir+"DSC00815.ARW", []byte("raw"))
	run(t, st, d)
	if got := rating(t, d, _sidecarDir+"DSC00815.ARW"); got != "2/null" {
		t.Errorf("photo = %s, want 2/null", got)
	}
}

func TestLinkSidecarsIsIdempotentAndLeavesEmbeddedValuesAlone(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_sidecarDir+"DSC00815.ARW", []byte("raw"))
	fake.Put(_sidecarDir+"DSC00815.xmp", []byte("<x:xmpmeta/>")) // a sidecar with neither value
	run(t, st, d)
	if _, err := d.Exec(`UPDATE assets SET rating = 4, label = 'Verde' WHERE key LIKE '%.ARW'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := library.LinkSidecars(context.Background(), d); err != nil {
			t.Fatal(err)
		}
	}
	if got := rating(t, d, _sidecarDir+"DSC00815.ARW"); got != "4/Verde" {
		t.Errorf("photo = %s, want 4/Verde (a sidecar without stars or color leaves the photo as it is)", got)
	}
}

// A sidecar indexed before the ratings migration (kind preset, no stars, etag cleared by the migration) is read by
// the next run, which gives its photo the stars without counting it as a duplicate or hiding it.
func TestIndexReadsAgainTheSidecarsIndexedBeforeRatingsExisted(t *testing.T) {
	fake, st, d := setup(t)
	fake.Put(_sidecarDir+"DSC00815.ARW", []byte("raw"))
	fake.Put(_sidecarDir+"DSC00815.xmp", xmpRating(4, "Verde"))
	run(t, st, d)
	if _, err := d.Exec(`UPDATE assets SET rating = NULL, label = NULL; UPDATE assets SET kind = 'preset' WHERE key LIKE '%.xmp';
		UPDATE assets SET kind = 'other', etag = '' WHERE kind = 'preset'`); err != nil { // what 0009 does to such rows
		t.Fatal(err)
	}
	if r := run(t, st, d); r.Changed != 1 || r.Duplicates != 0 || r.Hidden != 0 {
		t.Errorf("run = %+v, want the sidecar read again once", r)
	}
	if got := rating(t, d, _sidecarDir+"DSC00815.ARW"); got != "4/Verde" {
		t.Errorf("photo = %s, want 4/Verde", got)
	}
	if got := one(t, d, `SELECT hidden FROM assets WHERE key LIKE '%.xmp'`); got != "0" {
		t.Errorf("sidecar hidden = %s", got)
	}
}
