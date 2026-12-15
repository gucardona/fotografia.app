package api_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

const _day = "2026/2026-09_Serra/2026-09-06_Rio/01-Originals"

type upFolder struct {
	Year  string `json:"year"`
	Event string `json:"event"`
	Day   string `json:"day"`
	Place string `json:"place"`
	Sub   string `json:"sub"`
}

type upReq struct {
	Name   string   `json:"name"`
	Size   int64    `json:"size"`
	SHA256 string   `json:"sha256"`
	Folder upFolder `json:"folder"`
}

type upRes struct {
	Status   string `json:"status"`
	ID       int64  `json:"id"`
	PartSize int64  `json:"part_size"`
	Parts    []struct {
		N   int    `json:"n"`
		URL string `json:"url"`
	} `json:"parts"`
	Done []struct {
		N    int    `json:"n"`
		ETag string `json:"etag"`
	} `json:"done"`
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func newUploadApp(t *testing.T) (*apitest.App, *apitest.Client, *fakes3.Server) {
	t.Helper()
	fake := fakes3.New(t, "b")
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	return app, app.AddAdmin(), fake
}

func request(name string, data []byte) upReq {
	return upReq{Name: name, Size: int64(len(data)), SHA256: sum(data), Folder: upFolder{"2026", "2026-09_Serra", "2026-09-06", "Rio", "01-Originals"}}
}

func putPart(t *testing.T, url string, data []byte) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPut, url, bytes.NewReader(data))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("PUT part: %v %v", res, err)
	}
	_ = res.Body.Close()
	return res.Header.Get("ETag")
}

func TestUploadAnExistingHashIsNotSentAgain(t *testing.T) {
	app, c, _ := newUploadApp(t)
	db := app.Server().DB
	mustExec(t, db, `INSERT INTO folders (id, name, path) VALUES (1, 'x', 'x')`)
	mustExec(t, db, `INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES (7, 1, 'x/live.jpg', 'photo', ?, 1, 'e'), (8, 1, 'x/bin.jpg', 'photo', ?, 1, 'e')`, sum([]byte("live")), sum([]byte("bin")))
	mustExec(t, db, `UPDATE assets SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = 8`)

	var res upRes
	c.Do("POST", "/api/uploads", request("a.jpg", []byte("live")), 200, &res)
	if res.Status != "exists" || res.ID != 7 || len(res.Parts) != 0 {
		t.Fatalf("live hash: %+v", res)
	}
	c.Do("POST", "/api/uploads", request("a.jpg", []byte("bin")), 200, &res)
	if res.Status != "trashed" || res.ID != 8 {
		t.Fatalf("trashed hash: %+v", res)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM uploads`); n != 0 {
		t.Fatalf("%d upload rows for files that are not sent", n)
	}
}

func TestUploadPartsFollowTheSize(t *testing.T) {
	_, c, _ := newUploadApp(t)
	for size, want := range map[int64]int{1: 1, 10 << 20: 1, 10<<20 + 1: 2, 25 << 20: 3} {
		req := upReq{Name: "a.mp4", Size: size, SHA256: sum([]byte(itoa(size))), Folder: request("", nil).Folder}
		req.Name = strings.Repeat("v", int(size%7)) + "a.mp4" // another key each time
		var res upRes
		c.Do("POST", "/api/uploads", req, 200, &res)
		if res.Status != "upload" || len(res.Parts) != want || res.PartSize != 10<<20 || res.Parts[want-1].N != want || !strings.Contains(res.Parts[0].URL, "partNumber=1") {
			t.Fatalf("size %d: %+v, want %d parts", size, res, want)
		}
	}
}

func TestUploadRefusesBadInput(t *testing.T) {
	_, c, fake := newUploadApp(t)
	fake.Put(_day+"/taken.jpg", []byte("other"))
	cases := []struct {
		name  string
		edit  func(*upReq)
		field string
	}{
		{"type", func(r *upReq) { r.Name = "a.exe" }, "name"},
		{"too big", func(r *upReq) { r.Size = 10000*10<<20 + 1 }, "size"},
		{"empty", func(r *upReq) { r.Size = 0 }, "size"},
		{"hash", func(r *upReq) { r.SHA256 = "abc" }, "sha256"},
		{"event", func(r *upReq) { r.Folder.Event = "Serra" }, "event"},
		{"key taken in the bucket", func(r *upReq) { r.Name = "taken.jpg" }, "name"},
	}
	for _, tc := range cases {
		req := request("a.jpg", []byte("x"))
		tc.edit(&req)
		var body struct {
			Error struct{ Fields map[string]string }
		}
		if st := c.DoRaw("POST", "/api/uploads", req, &body); st != 400 || body.Error.Fields[tc.field] == "" {
			t.Errorf("%s: status %d, fields %v, want a %q field error", tc.name, st, body.Error.Fields, tc.field)
		}
	}
	// the same key already recorded as an asset (even trashed or hidden) is refused too
	mustExec(t, c.App().Server().DB, `INSERT INTO folders (id, name, path) VALUES (1, 'x', 'x')`)
	mustExec(t, c.App().Server().DB, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag, hidden) VALUES (1, ?, 'photo', 'z', 1, 'e', 1)`, _day+"/known.jpg")
	if st := c.Status("POST", "/api/uploads", request("known.jpg", []byte("x"))); st != 400 {
		t.Errorf("a recorded key: status %d, want 400", st)
	}
	if r := c.Status("POST", "/api/uploads", map[string]any{"name": "a.jpg", "extra": 1}); r != 400 {
		t.Errorf("unknown field: status %d, want 400", r)
	}
}

func TestUploadCompleteVerifiesTheObjectThenRecordsTheAsset(t *testing.T) {
	app, c, fake := newUploadApp(t)
	jpg, err := os.ReadFile("../thumbs/testdata/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	var up upRes
	c.Do("POST", "/api/uploads", request("Rio 01.jpg", jpg), 200, &up)
	if up.Status != "upload" || len(up.Parts) != 1 {
		t.Fatalf("%+v", up)
	}
	path := "/api/uploads/" + itoa(up.ID) + "/complete"

	if st := c.Status("POST", path, map[string]any{"parts": []map[string]any{}}); st != 400 {
		t.Fatalf("complete with no parts: status %d, want 400", st)
	}

	// nothing was sent: the joined object is empty, so it is not the file and nothing is recorded
	body := map[string]any{"parts": []map[string]any{{"n": 1, "etag": "x"}}}
	if st := c.Status("POST", path, body); st != 422 {
		t.Fatalf("complete without the bytes: status %d, want 422", st)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets`); n != 0 {
		t.Fatal("an asset was recorded for an object that is not complete")
	}

	// a fresh upload, this time with the bytes
	fake.Delete(_day + "/Rio-01.jpg")
	c.Do("POST", "/api/uploads", request("Rio 01.jpg", jpg), 200, &up)
	etag := putPart(t, up.Parts[0].URL, jpg)
	var done struct {
		ID int64 `json:"id"`
	}
	c.Do("POST", "/api/uploads/"+itoa(up.ID)+"/complete", map[string]any{"parts": []map[string]any{{"n": 1, "etag": etag}}}, 200, &done)
	if b, ok := fake.Data(_day + "/Rio-01.jpg"); !ok || !bytes.Equal(b, jpg) {
		t.Fatal("the object is not in the bucket")
	}
	var key, kind, sha, folder string
	if err := app.Server().DB.QueryRow(`SELECT a.key, a.kind, a.sha256, f.path FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.id = ?`, done.ID).Scan(&key, &kind, &sha, &folder); err != nil {
		t.Fatal(err)
	}
	if key != _day+"/Rio-01.jpg" || kind != "photo" || sha != sum(jpg) || folder != _day {
		t.Fatalf("asset = %s %s %s in %s", key, kind, sha, folder)
	}
	app.Server().WaitThumbs()
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE width IS NOT NULL`); n != 1 {
		t.Fatal("the thumbnail was not queued")
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM uploads WHERE status = 'done'`); n != 1 {
		t.Fatal("the upload row is not done")
	}
	// the same file again is now "exists"
	var again upRes
	c.Do("POST", "/api/uploads", request("other.jpg", jpg), 200, &again)
	if again.Status != "exists" || again.ID != done.ID {
		t.Fatalf("%+v", again)
	}
}

func TestUploadResumesWithTheMissingParts(t *testing.T) {
	_, c, _ := newUploadApp(t)
	data := bytes.Repeat([]byte("v"), 10<<20+5)
	var first upRes
	c.Do("POST", "/api/uploads", request("clip.mov", data), 200, &first)
	etag := putPart(t, first.Parts[0].URL, data[:10<<20])

	var list []struct {
		ID, Size int64
		Name     string
		Key      string
	}
	c.Do("GET", "/api/uploads", nil, 200, &list)
	if len(list) != 1 || list[0].ID != first.ID || list[0].Name != "clip.mov" || list[0].Key != _day+"/clip.mov" {
		t.Fatalf("list = %+v", list)
	}

	var again upRes
	c.Do("POST", "/api/uploads", request("clip.mov", data), 200, &again)
	if again.ID != first.ID || len(again.Parts) != 1 || again.Parts[0].N != 2 || len(again.Done) != 1 || again.Done[0].N != 1 || again.Done[0].ETag != etag {
		t.Fatalf("resume = %+v, want the same upload with part 2 left and part 1 done", again)
	}
	// the same name with other content must not take over the open upload
	if st := c.Status("POST", "/api/uploads", request("clip.mov", []byte("different"))); st != 400 {
		t.Fatalf("same key, other content: status %d, want 400", st)
	}
}

func TestUploadListDropsUploadsThatLeftTheBucketAndDeleteAborts(t *testing.T) {
	app, c, _ := newUploadApp(t)
	var a, b upRes
	c.Do("POST", "/api/uploads", request("a.jpg", []byte("a")), 200, &a)
	c.Do("POST", "/api/uploads", request("b.jpg", []byte("b")), 200, &b)

	c.Do("DELETE", "/api/uploads/"+itoa(a.ID), nil, 204, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM uploads WHERE status = 'aborted'`); n != 1 {
		t.Fatal("DELETE did not mark the upload aborted")
	}
	// b vanishes from the bucket (a lifecycle rule, an abort elsewhere): the list stops offering it
	mustExec(t, app.Server().DB, `UPDATE uploads SET upload_id = 'gone' WHERE id = ?`, b.ID)
	var list []map[string]any
	c.Do("GET", "/api/uploads", nil, 200, &list)
	if len(list) != 0 {
		t.Fatalf("list = %v, want none", list)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM uploads WHERE status = 'aborted'`); n != 2 {
		t.Fatal("the vanished upload was not marked aborted")
	}
	if st := c.Status("DELETE", "/api/uploads/999", nil); st != 404 {
		t.Fatalf("unknown upload: status %d, want 404", st)
	}
}

func TestUploadWithoutABucketIs503(t *testing.T) {
	c := apitest.New(t).AddAdmin()
	if st := c.Status("POST", "/api/uploads", request("a.jpg", []byte("x"))); st != 503 {
		t.Fatalf("status %d, want 503", st)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatal(err)
	}
}

// A key that appears between the start and the complete (a sync from the PC) is not overwritten.
func TestUploadCompleteRefusesAKeyThatAppearedMeanwhile(t *testing.T) {
	app, c, fake := newUploadApp(t)
	var up upRes
	c.Do("POST", "/api/uploads", request("a.jpg", []byte("mine")), 200, &up)
	etag := putPart(t, up.Parts[0].URL, []byte("mine"))
	fake.Put(_day+"/a.jpg", []byte("theirs"))
	var body struct {
		Error struct{ Fields map[string]string }
	}
	st := c.DoRaw("POST", "/api/uploads/"+itoa(up.ID)+"/complete", map[string]any{"parts": []map[string]any{{"n": 1, "etag": etag}}}, &body)
	if st != 400 || body.Error.Fields["name"] == "" {
		t.Fatalf("status %d, %v", st, body.Error.Fields)
	}
	if b, _ := fake.Data(_day + "/a.jpg"); string(b) != "theirs" {
		t.Fatalf("the object was overwritten with %q", b)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM uploads WHERE status = 'aborted'`); n != 1 {
		t.Fatal("the upload was not aborted")
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets`); n != 0 {
		t.Fatal("an asset was recorded")
	}
}

// Keys that differ only in case are the same key: the PC's file system does not tell them apart.
func TestUploadKeysCollideWhateverTheirCase(t *testing.T) {
	app, c, _ := newUploadApp(t)
	mustExec(t, app.Server().DB, `INSERT INTO folders (id, name, path) VALUES (1, 'x', 'x')`)
	mustExec(t, app.Server().DB, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag) VALUES (1, ?, 'photo', 'z', 1, 'e')`, _day+"/IMG_1.jpg")
	if st := c.Status("POST", "/api/uploads", request("IMG_1.JPG", []byte("a"))); st != 400 {
		t.Errorf("IMG_1.JPG against IMG_1.jpg: status %d, want 400", st)
	}
	other := request("IMG_1.jpg", []byte("b"))
	other.Folder.Event = "2026-09_serra" // the folder differs only in case
	if st := c.Status("POST", "/api/uploads", other); st != 400 {
		t.Errorf("folder differing in case: status %d, want 400", st)
	}

	data := bytes.Repeat([]byte("v"), 10<<20+1)
	var first, again upRes
	c.Do("POST", "/api/uploads", request("clip.mov", data), 200, &first)
	if st := c.Status("POST", "/api/uploads", request("CLIP.MOV", []byte("other"))); st != 400 {
		t.Errorf("open upload under another case with other content: status %d, want 400", st)
	}
	c.Do("POST", "/api/uploads", request("CLIP.MOV", data), 200, &again) // the same file: it resumes the open one
	if again.ID != first.ID || len(again.Parts) != 2 {
		t.Errorf("resume under another case: %+v", again)
	}
}

// Presets go to _presets/ whatever the folder fields are.
func TestUploadPresetGoesUnderPresets(t *testing.T) {
	_, c, _ := newUploadApp(t)
	var up upRes
	c.Do("POST", "/api/uploads", request("Meu Preset.xmp", []byte("<x/>")), 200, &up)
	var list []struct{ Key string }
	c.Do("GET", "/api/uploads", nil, 200, &list)
	if len(list) != 1 || list[0].Key != "_presets/Meu-Preset.xmp" {
		t.Fatalf("list = %+v", list)
	}
}
