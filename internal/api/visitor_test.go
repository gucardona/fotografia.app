package api_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

// vEnv is the library of libApp plus a fake bucket that holds its objects and thumbnails on disk, so every route of a
// visitor has something to serve. Extra assets: 7 is a RAW (no JPEG to send), 8 repeats the name b.jpg in another folder.
type vEnv struct {
	app    *apitest.App
	admin  *apitest.Client
	bucket *fakes3.Server
	photo  []byte // a JPEG with GPS, the content of every JPEG object and thumbnail
	now    time.Time
}

const vPassword = "segredo-123"

func newVEnv(t *testing.T, tweak func(*config.Config), logs io.Writer) *vEnv {
	t.Helper()
	fake := fakes3.New(t, "b")
	app := apitest.NewLogged(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
		if tweak != nil {
			tweak(c)
		}
	}, logs)
	c := seedLib(t, app)
	photo, err := os.ReadFile(filepath.Join("..", "thumbs", "testdata", "photo.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	db := app.Server().DB
	mustExec(t, db, `INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, taken_at, width, height) VALUES
		(7, 3, '2026/2026-09_Serra/2026-09-06_Rio/x.arw', 'photo', 'h7', 1, 'e', '2026-09-06T07:00:00', 600, 400),
		(8, 2, '2026/2026-09_Serra/b.jpg', 'photo', 'h8', 1, 'e', '2026-09-05T10:00:00', 600, 400)`)
	rows, err := db.Query(`SELECT id, key FROM assets`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // test
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			t.Fatal(err)
		}
		body := photo
		switch {
		case strings.HasSuffix(key, ".mp4"):
			body = []byte("video bytes")
		case strings.HasSuffix(key, ".arw"):
			body = []byte("raw bytes")
		}
		fake.Put(key, body)
		dir := filepath.Join(app.Server().Cfg.ThumbDir, strconv.FormatInt(id, 10))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{"small.jpg", "large.jpg"} {
			if err := os.WriteFile(filepath.Join(dir, f), photo, 0o600); err != nil { //nolint:gosec // a test directory
				t.Fatal(err)
			}
		}
	}
	e := &vEnv{app: app, admin: c, bucket: fake, photo: photo, now: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)}
	app.SetNow(func() time.Time { return e.now })
	return e
}

type vResp struct {
	status int
	body   []byte
	h      http.Header
}

var _noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// visit sends a request with no session and only the cookies given, like a visitor's browser.
func (e *vEnv) visit(method, path string, body any, hdr map[string]string, cookies ...*http.Cookie) vResp {
	e.app.T().Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.app.URL()+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := _noRedirect.Do(req)
	if err != nil {
		e.app.T().Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // test
	b, _ := io.ReadAll(res.Body)
	return vResp{res.StatusCode, b, res.Header}
}

// share creates a share as the admin and returns its token and id.
func (e *vEnv) share(t *testing.T, body map[string]any) (string, int64) {
	t.Helper()
	if _, ok := body["can_download"]; !ok {
		body["can_download"] = "none"
	}
	var out struct {
		Share shareOut `json:"share"`
		Path  string   `json:"path"`
	}
	e.admin.Do("POST", "/api/shares", body, 201, &out)
	return strings.TrimPrefix(out.Path, "/s/"), out.Share.ID
}

func folderShare(id int, extra map[string]any) map[string]any {
	m := map[string]any{"target_type": "folder", "target_id": id}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

type vItem struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	TakenAt  *string `json:"taken_at"`
	Download bool    `json:"download"`
}
type vMeta struct {
	Title       string  `json:"title"`
	Kind        string  `json:"kind"`
	CanDownload string  `json:"can_download"`
	Zip         bool    `json:"zip"`
	Assets      []vItem `json:"assets"`
}

func (e *vEnv) meta(t *testing.T, token string, cookies ...*http.Cookie) vMeta {
	t.Helper()
	r := e.visit("GET", "/api/s/"+token, nil, nil, cookies...)
	if r.status != 200 {
		t.Fatalf("meta: status %d: %s", r.status, r.body)
	}
	var m vMeta
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func ids(items []vItem) []int64 {
	out := []int64{}
	for _, a := range items {
		out = append(out, a.ID)
	}
	return out
}

func eq(a, b []int64) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

func TestAFolderShareListsTheSubtreeWithoutAnythingPrivate(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token, _ := e.share(t, folderShare(2, map[string]any{"can_download": "jpeg"}))
	r := e.visit("GET", "/api/s/"+token, nil, nil)
	var m vMeta
	_ = json.Unmarshal(r.body, &m)
	// the event's subtree by date: 8 (09-05), 7 (07:00), 2 (10:00), 1 (11:00), then the untimed video; never the trashed 5 or the hidden 6
	if !eq(ids(m.Assets), []int64{8, 7, 2, 1, 3}) || m.Title != "2026-09_Serra" || m.Kind != "folder" || m.CanDownload != "jpeg" || !m.Zip {
		t.Fatalf("meta = %+v", m)
	}
	if *m.Assets[3].TakenAt != "2026-09-06" || m.Assets[4].TakenAt != nil {
		t.Errorf("taken_at must be the date only: %v", m.Assets[3].TakenAt)
	}
	// nothing that identifies the library or the position: the JSON is the whole of what a visitor learns
	var keys []map[string]any
	var all map[string]json.RawMessage
	_ = json.Unmarshal(r.body, &all)
	_ = json.Unmarshal(all["assets"], &keys)
	for _, it := range keys {
		for k := range it {
			if k != "id" && k != "name" && k != "kind" && k != "width" && k != "height" && k != "taken_at" && k != "download" {
				t.Errorf("an asset carries %q", k)
			}
		}
	}
	for _, bad := range []string{"exif", "GPS", "gps", "lat", "lon", "sha256", "\"key\"", "2026/", "folder_path", "ILCE", "23.5", "-23", "hidden", "deleted", "t.jpg", "g.jpg"} {
		if strings.Contains(string(r.body), bad) {
			t.Errorf("the public listing contains %q: %s", bad, r.body)
		}
	}

	// the folder of one day, an album, one photo
	d := e.meta(t, mustShare(t, e, folderShare(3, nil)))
	if !eq(ids(d.Assets), []int64{7, 2, 1, 3}) {
		t.Errorf("day folder = %v", ids(d.Assets))
	}
	one := e.meta(t, mustShare(t, e, map[string]any{"target_type": "asset", "target_id": 4}))
	if one.Kind != "asset" || one.Title != "d.jpg" || !eq(ids(one.Assets), []int64{4}) || one.Zip {
		t.Errorf("asset share = %+v", one)
	}
}

func mustShare(t *testing.T, e *vEnv, body map[string]any) string {
	t.Helper()
	tok, _ := e.share(t, body)
	return tok
}

func TestAnAlbumShareFollowsTheAlbum(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	mustExec(t, e.app.Server().DB, `INSERT INTO albums (id, name) VALUES (1, 'Favoritas')`)
	for _, id := range []int{2, 1, 4} {
		e.admin.Do("POST", "/api/albums/1/assets", map[string]int{"asset_id": id}, 204, nil)
	}
	mustExec(t, e.app.Server().DB, `INSERT INTO album_assets (album_id, asset_id, position) VALUES (1, 5, 9)`) // trashed since
	token := mustShare(t, e, map[string]any{"target_type": "album", "target_id": 1, "can_download": "jpeg"})
	if m := e.meta(t, token); !eq(ids(m.Assets), []int64{2, 1, 4}) || m.Title != "Favoritas" || m.Kind != "album" || !m.Zip {
		t.Fatalf("album = %+v", m)
	}
	e.admin.Do("DELETE", "/api/albums/1/assets/1", nil, 204, nil)
	if m := e.meta(t, token); !eq(ids(m.Assets), []int64{2, 4}) {
		t.Errorf("after removing asset 1: %v", ids(m.Assets))
	}
	for _, p := range []string{"/assets/1/thumb/small", "/assets/1/download", "/assets/5/thumb/small"} {
		if r := e.visit("GET", "/api/s/"+token+p, nil, nil); r.status != 404 {
			t.Errorf("%s: status %d, want 404 (not in the album any more)", p, r.status)
		}
	}
	if r := e.visit("GET", "/api/s/"+token+"/assets/4/thumb/small", nil, nil); r.status != 200 {
		t.Errorf("an asset of the album: status %d", r.status)
	}
}

func TestUnknownRevokedAndExpiredLinksAnswerTheSameEverywhere(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	revoked, id := e.share(t, folderShare(3, map[string]any{"can_download": "original"}))
	expiring := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "expires_at": "2026-12-16T13:00:00Z"}))
	live := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original"}))
	if r := e.visit("GET", "/api/s/"+revoked, nil, nil); r.status != 200 {
		t.Fatalf("before the revoke: %d", r.status)
	}
	e.admin.Do("DELETE", fmt.Sprintf("/api/shares/%d", id), nil, 204, nil) // takes effect on the next request
	e.now = e.now.Add(2 * time.Hour)                                       // the second link has expired

	tampered := "x" + live[1:]
	if live[0] == 'x' { // a random token can start with x already
		tampered = "y" + live[1:]
	}
	routes := []string{"", "/assets/1/thumb/small", "/assets/1/download", "/zip"}
	for _, p := range routes {
		var first vResp
		for i, tok := range []string{revoked, expiring, tampered, "", strings.Repeat("a", 5000)} {
			r := e.visit("GET", "/api/s/"+tok+p, nil, nil)
			if tok == "" { // "/api/s//..." is no route at all: it must still not hand out anything
				if r.status == 200 {
					t.Errorf("empty token on %q: 200", p)
				}
				continue
			}
			if i == 0 {
				first = r
			}
			if r.status != 404 || !bytes.Equal(r.body, first.body) || r.h.Get("Content-Type") != first.h.Get("Content-Type") {
				t.Errorf("%q on %q: status %d, body %s; want the same 404 as the revoked one: %s", tok[:min(len(tok), 8)], p, r.status, r.body, first.body)
			}
		}
		if live := e.visit("GET", "/api/s/"+live+p, nil, nil); live.status == 404 {
			t.Errorf("the live link on %q is 404", p)
		}
	}
	// the unlock route says the same thing a wrong password does, so it cannot tell a dead link from a live one
	wrong := e.visit("POST", "/api/s/"+live+"/unlock", map[string]string{"password": "x"}, nil)
	for _, tok := range []string{revoked, expiring, "unknown-token"} {
		if r := e.visit("POST", "/api/s/"+tok+"/unlock", map[string]string{"password": "x"}, nil); r.status != wrong.status || !bytes.Equal(r.body, wrong.body) {
			t.Errorf("unlock on a dead link: %d %s; a live link without a password: %d %s", r.status, r.body, wrong.status, wrong.body)
		}
	}
}

func TestAnAssetOutsideTheShareIsNotFoundForThumbsDownloadsAndTheZip(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "strip_gps": false}))
	var first vResp
	for i, id := range []int{4, 5, 6, 99, 8} { // another event, trashed, hidden, unknown, another folder of the same event
		for _, p := range []string{"thumb/small", "thumb/large", "download"} {
			r := e.visit("GET", fmt.Sprintf("/api/s/%s/assets/%d/%s", token, id, p), nil, nil)
			if i == 0 && p == "download" {
				first = r
			}
			if r.status != 404 || (first.body != nil && !bytes.Equal(r.body, first.body)) {
				t.Errorf("asset %d %s: status %d %s", id, p, r.status, r.body)
			}
		}
	}
	if r := e.visit("GET", "/api/s/"+token+"/assets/abc/thumb/small", nil, nil); r.status != 404 {
		t.Errorf("a non-numeric id: %d", r.status)
	}
	for _, size := range []string{"huge", "original", "Small", "../small", "small.jpg", ""} {
		if r := e.visit("GET", "/api/s/"+token+"/assets/1/thumb/"+url.PathEscape(size), nil, nil); r.status == 200 {
			t.Errorf("size %q served", size)
		}
	}
	for _, size := range []string{"small", "large"} {
		r := e.visit("GET", "/api/s/"+token+"/assets/1/thumb/"+size, nil, nil)
		if r.status != 200 || r.h.Get("Content-Type") != "image/jpeg" || r.h.Get("Cache-Control") != "private, max-age=300" || !bytes.Equal(r.body, e.photo) {
			t.Errorf("%s: status %d, type %q, cache %q", size, r.status, r.h.Get("Content-Type"), r.h.Get("Cache-Control"))
		}
	}
	// the zip holds only what is in the share
	z := zipOf(t, e.visit("GET", "/api/s/"+token+"/zip", nil, nil))
	if len(z) != 4 { // 1, 2, 3 and 7; not the trashed 5 or the hidden 6
		t.Errorf("zip = %v", names(z))
	}
}

func zipOf(t *testing.T, r vResp) []*zip.File {
	t.Helper()
	if r.status != 200 {
		t.Fatalf("zip: status %d: %s", r.status, r.body)
	}
	zr, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	if err != nil {
		t.Fatal(err)
	}
	return zr.File
}

func names(fs []*zip.File) []string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

func read(t *testing.T, f *zip.File) []byte {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close() //nolint:errcheck // test
	b, _ := io.ReadAll(rc)
	return b
}

func cookieOf(r vResp) *http.Cookie {
	res := http.Response{Header: r.h}
	if cs := res.Cookies(); len(cs) > 0 {
		return cs[0]
	}
	return nil
}

func TestAPasswordLinkAnswersOneGenericErrorUntilUnlocked(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword, "can_download": "original"}))
	other := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword, "can_download": "original"})) // same password, another link
	var first vResp
	for i, p := range []string{"", "/assets/1/thumb/small", "/assets/1/download", "/assets/4/thumb/small", "/zip"} {
		r := e.visit("GET", "/api/s/"+token+p, nil, nil)
		if i == 0 {
			first = r
		}
		if r.status != 401 || !bytes.Equal(r.body, first.body) || !strings.Contains(string(r.body), "password_required") || !strings.Contains(string(r.body), "protegido por senha") {
			t.Errorf("%q: status %d, body %s", p, r.status, r.body)
		}
	}
	if c := cookieOf(e.visit("GET", "/api/s/"+token, nil, nil)); c != nil {
		t.Errorf("a locked answer set a cookie: %v", c)
	}

	bad := e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": "errada-errada"}, nil) //nolint:gosec // a deliberately wrong test password
	if bad.status != 401 || cookieOf(bad) != nil {
		t.Fatalf("wrong password: %d %s", bad.status, bad.body)
	}
	right := e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": vPassword}, nil)
	ck := cookieOf(right)
	if right.status != 204 || ck == nil || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/api/s/"+token || ck.Secure || !ck.Expires.Equal(e.now.Add(12*time.Hour)) {
		t.Fatalf("unlock: status %d, cookie %+v", right.status, ck)
	}
	if strings.Contains(ck.Value, token) || strings.Contains(ck.Value, vPassword) {
		t.Error("the cookie holds the token or the password")
	}
	if m := e.meta(t, token, ck); len(m.Assets) != 4 {
		t.Errorf("unlocked meta = %+v", m)
	}
	if r := e.visit("GET", "/api/s/"+token+"/assets/1/thumb/small", nil, nil, ck); r.status != 200 {
		t.Errorf("unlocked thumbnail: %d", r.status)
	}
	// the cookie belongs to its link and its expiry, and cannot be edited
	moved := &http.Cookie{Name: ck.Name, Value: ck.Value}                                                                                        //nolint:gosec // test cookies are sent as they are
	tampered := &http.Cookie{Name: ck.Name, Value: "9999999999" + ck.Value[strings.Index(ck.Value, "."):]}                                       //nolint:gosec // test cookies are sent as they are
	for name, c := range map[string]*http.Cookie{"another link": moved, "tampered expiry": tampered, "garbage": {Name: ck.Name, Value: "x.y"}} { //nolint:gosec // test cookies are sent as they are
		tok := token
		if name == "another link" {
			tok = other
		}
		if r := e.visit("GET", "/api/s/"+tok, nil, nil, c); r.status != 401 {
			t.Errorf("%s: status %d, want 401", name, r.status)
		}
	}
	e.now = e.now.Add(13 * time.Hour)
	if r := e.visit("GET", "/api/s/"+token, nil, nil, ck); r.status != 401 {
		t.Errorf("after 12 hours: status %d, want 401", r.status)
	}
}

func TestTheUnlockCookieEndsWithTheLinkAndIsSecureWhenSessionsAre(t *testing.T) {
	e := newVEnv(t, func(c *config.Config) { c.CookieSecure = true }, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword, "expires_at": "2026-12-16T14:00:00Z"}))
	ck := cookieOf(e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": vPassword}, nil))
	if ck == nil || !ck.Secure || !ck.Expires.Equal(time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("cookie = %+v", ck)
	}
}

func TestWrongPasswordsLockALinkOrAnAddressForFifteenMinutes(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	live := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword}))
	unlock := func(tok, ip, pw string) vResp {
		return e.visit("POST", "/api/s/"+tok+"/unlock", map[string]string{"password": pw}, map[string]string{"X-Forwarded-For": ip})
	}
	// the same six attempts from one address against a real link and an unknown one look alike, byte for byte
	series := map[string][]vResp{}
	for tok, ip := range map[string]string{live: "10.0.0.1", "unknown-token": "10.0.0.2"} {
		for range 6 {
			series[tok] = append(series[tok], unlock(tok, ip, "errada-errada"))
		}
	}
	for i := range 6 {
		want := 401
		if i == 5 {
			want = 429
		}
		a, b := series[live][i], series["unknown-token"][i]
		if a.status != want || b.status != want || !bytes.Equal(a.body, b.body) || a.h.Get("Retry-After") != b.h.Get("Retry-After") {
			t.Errorf("attempt %d: real %d %s, unknown %d %s; want %d from both", i+1, a.status, a.body, b.status, b.body, want)
		}
	}
	if series[live][5].h.Get("Retry-After") != "900" || series[live][0].h.Get("Retry-After") != "" {
		t.Errorf("Retry-After = %q / %q", series[live][5].h.Get("Retry-After"), series[live][0].h.Get("Retry-After"))
	}
	a, b := unlock(live, "10.0.0.1", "x"), unlock("unknown-token", "10.0.0.2", "x")
	if a.status != 429 || !bytes.Equal(a.body, b.body) {
		t.Errorf("locked answers differ: %d %s / %d %s", a.status, a.body, b.status, b.body)
	}
	// a locked address is refused even with the right password, for every link, until the 15 minutes pass
	if r := unlock(live, "10.0.0.1", vPassword); r.status != 429 {
		t.Errorf("right password while locked: %d", r.status)
	}
	e.now = e.now.Add(15*time.Minute + time.Second)
	if r := unlock(live, "10.0.0.1", vPassword); r.status != 204 {
		t.Errorf("after 15 minutes: %d", r.status)
	}

	// five addresses fail on one link: the link is locked for a sixth, which never failed
	other := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword}))
	for i := range 5 {
		unlock(other, fmt.Sprintf("10.1.0.%d", i), "x")
	}
	if r := unlock(other, "10.1.0.99", vPassword); r.status != 429 {
		t.Errorf("a locked link, a new address: %d", r.status)
	}
	if r := unlock(live, "10.1.0.99", vPassword); r.status != 204 {
		t.Errorf("the lock of one link must not reach another: %d", r.status)
	}
}

func TestDownloadModes(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	get := func(token, p string) vResp { return e.visit("GET", "/api/s/"+token+"/assets/"+p+"/download", nil, nil) }

	none := mustShare(t, e, folderShare(3, nil))
	if r := get(none, "1"); r.status != 403 {
		t.Errorf("view only: %d, want 403", r.status)
	}
	if r := e.visit("GET", "/api/s/"+none+"/zip", nil, nil); r.status != 403 {
		t.Errorf("view only zip: %d, want 403", r.status)
	}

	// jpeg, positions kept: a JPEG is the asset itself; a RAW is its 1920 px preview; a video has nothing to send
	jpeg := mustShare(t, e, folderShare(3, map[string]any{"can_download": "jpeg", "strip_gps": false}))
	r := get(jpeg, "1")
	if r.status != 200 || !bytes.Equal(r.body, e.photo) || r.h.Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(r.h.Get("Content-Disposition"), "attachment;") || !strings.Contains(r.h.Get("Content-Disposition"), "b.jpg") {
		t.Errorf("jpeg of a JPEG: %d %q", r.status, r.h.Get("Content-Disposition"))
	}
	r = get(jpeg, "7")
	if r.status != 200 || !bytes.Equal(r.body, e.photo) || !strings.Contains(r.h.Get("Content-Disposition"), "x.jpg") {
		t.Errorf("jpeg of a RAW: %d %q (want the large thumbnail named x.jpg)", r.status, r.h.Get("Content-Disposition"))
	}
	if r = get(jpeg, "3"); r.status != 403 {
		t.Errorf("jpeg of a video: %d", r.status)
	}
	m := e.meta(t, jpeg)
	flags := map[int64]bool{}
	for _, a := range m.Assets {
		flags[a.ID] = a.Download
	}
	if !flags[1] || !flags[7] || flags[3] {
		t.Errorf("download flags in jpeg mode = %v", flags)
	}

	// jpeg with strip_gps: both the JPEG and the preview leave without a position
	strip := mustShare(t, e, folderShare(3, map[string]any{"can_download": "jpeg", "strip_gps": true}))
	for _, id := range []string{"1", "7"} {
		r := get(strip, id)
		if r.status != 200 || gpsOf(t, r.body) != "" || len(r.body) < 1000 {
			t.Errorf("strip_gps jpeg of %s: status %d, GPS %q", id, r.status, gpsOf(t, r.body))
		}
	}
	if gpsOf(t, e.photo) == "" {
		t.Fatal("the fixture has no GPS, the test above proves nothing")
	}

	// original: a presigned redirect that lives under 10 minutes, saved under a clean name
	mustExec(t, e.app.Server().DB, `UPDATE assets SET key = '2026/2026-09_Serra/2026-09-06_Rio/"re;x\\y.jpg' WHERE id = 2`)
	orig := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "strip_gps": false}))
	r = get(orig, "2")
	loc, err := url.Parse(r.h.Get("Location"))
	if r.status != 302 || err != nil {
		t.Fatalf("original: status %d, location %q", r.status, r.h.Get("Location"))
	}
	if ttl, _ := strconv.Atoi(loc.Query().Get("X-Amz-Expires")); ttl <= 0 || ttl >= 600 {
		t.Errorf("the presigned URL lives %d s, want under 10 minutes", ttl)
	}
	if disp, params, err := mime.ParseMediaType(loc.Query().Get("response-content-disposition")); err != nil || disp != "attachment" || params["filename"] != "_re;x__y.jpg" {
		t.Errorf("content disposition = %v %v, %v; want the file name cleaned of quotes and separators", disp, params, err)
	}
	if r.h.Get("Cache-Control") != "private, no-store" {
		t.Errorf("the redirect can be cached: %q", r.h.Get("Cache-Control"))
	}

	// original with strip_gps: a JPEG leaves stripped (never a redirect), a RAW is refused, as is shown by the flag
	so := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "strip_gps": true}))
	if r = get(so, "1"); r.status != 200 || gpsOf(t, r.body) != "" || r.h.Get("Location") != "" {
		t.Errorf("original+strip of a JPEG: status %d, location %q, GPS %q", r.status, r.h.Get("Location"), gpsOf(t, r.body))
	}
	r = get(so, "7")
	if r.status != 403 || !strings.Contains(string(r.body), "localização") {
		t.Errorf("original+strip of a RAW: status %d %s, want 403 in pt-BR", r.status, r.body)
	}
	if r = get(so, "3"); r.status != 403 {
		t.Errorf("original+strip of a video: %d", r.status)
	}
	flags = map[int64]bool{}
	for _, a := range e.meta(t, so).Assets {
		flags[a.ID] = a.Download
	}
	if !flags[1] || flags[7] || flags[3] {
		t.Errorf("download flags in original+strip = %v", flags)
	}
}

// gpsOf lists the GPS tags exiftool finds in a JPEG.
func gpsOf(t *testing.T, jpg []byte) string {
	t.Helper()
	cmd := exec.Command("exiftool", "-a", "-G1", "-s", "-gps*", "-LocationCreated*", "-LocationShown*", "-") //nolint:gosec // fixed argv in a test
	cmd.Stdin = bytes.NewReader(jpg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("exiftool on %d bytes: %v", len(jpg), err)
	}
	return string(out)
}

func TestTheZipStreamsEveryLiveAssetInStoreModeWithUniqueNames(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(2, map[string]any{"can_download": "original", "strip_gps": false}))
	r := e.visit("GET", "/api/s/"+token+"/zip", nil, nil)
	files := zipOf(t, r)
	got := names(files)
	want := map[string]bool{"b.jpg": true, "b (2).jpg": true, "a.jpg": true, "c.mp4": true, "x.arw": true}
	if len(got) != 5 {
		t.Fatalf("zip = %v, want 5 files (never the trashed or the hidden one)", got)
	}
	for _, n := range got {
		if !want[n] {
			t.Errorf("unexpected entry %q in %v", n, got)
		}
		delete(want, n)
	}
	for _, f := range files {
		if f.Method != zip.Store {
			t.Errorf("%s: method %d, want Store", f.Name, f.Method)
		}
		if f.Name == "c.mp4" && string(read(t, f)) != "video bytes" || f.Name == "x.arw" && string(read(t, f)) != "raw bytes" || strings.HasSuffix(f.Name, ".jpg") && !bytes.Equal(read(t, f), e.photo) {
			t.Errorf("%s: wrong content", f.Name)
		}
	}
	if r.h.Get("Content-Type") != "application/zip" || !strings.Contains(r.h.Get("Content-Disposition"), "attachment") || !strings.Contains(r.h.Get("Content-Disposition"), "2026-09_Serra.zip") {
		t.Errorf("headers: %q %q", r.h.Get("Content-Type"), r.h.Get("Content-Disposition"))
	}
	res, err := http.Get(e.app.URL() + "/api/s/" + token + "/zip") //nolint:gosec,noctx // a test server
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.ContentLength != -1 {
		t.Errorf("Content-Length %d: the zip must stream, not be built first", res.ContentLength)
	}

	// strip_gps: only the JPEGs are in, and without a position
	strip := mustShare(t, e, folderShare(2, map[string]any{"can_download": "original", "strip_gps": true}))
	files = zipOf(t, e.visit("GET", "/api/s/"+strip+"/zip", nil, nil))
	if len(files) != 3 { // b.jpg, b (2).jpg, a.jpg
		t.Errorf("strip_gps zip = %v, want the three JPEGs only", names(files))
	}
	for _, f := range files {
		if gpsOf(t, read(t, f)) != "" {
			t.Errorf("%s carries GPS", f.Name)
		}
	}

	// jpeg mode: the RAW comes as its preview named .jpg, the video is left out
	jp := mustShare(t, e, folderShare(2, map[string]any{"can_download": "jpeg", "strip_gps": false}))
	got = names(zipOf(t, e.visit("GET", "/api/s/"+jp+"/zip", nil, nil)))
	if strings.Join(got, ",") != "b.jpg,x.jpg,a.jpg,b (2).jpg" { // assets 8, 7, 2, 1 by date; the video is left out
		t.Errorf("jpeg zip = %v", got)
	}

	// an album works too; a single photo has no zip
	mustExec(t, e.app.Server().DB, `INSERT INTO albums (id, name) VALUES (1, 'Dois')`)
	e.admin.Do("POST", "/api/albums/1/assets", map[string]int{"asset_id": 1}, 204, nil)
	e.admin.Do("POST", "/api/albums/1/assets", map[string]int{"asset_id": 4}, 204, nil)
	al := mustShare(t, e, map[string]any{"target_type": "album", "target_id": 1, "can_download": "original", "strip_gps": false})
	if got = names(zipOf(t, e.visit("GET", "/api/s/"+al+"/zip", nil, nil))); len(got) != 2 {
		t.Errorf("album zip = %v", got)
	}
	one := mustShare(t, e, map[string]any{"target_type": "asset", "target_id": 1, "can_download": "original"})
	if r := e.visit("GET", "/api/s/"+one+"/zip", nil, nil); r.status != 404 {
		t.Errorf("zip of one photo: %d, want 404", r.status)
	}
}

func TestVisitorResponsesAreNotCachedNotIndexedAndLeakNoReferrer(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "strip_gps": false}))
	for _, p := range []string{"/api/s/" + token, "/api/s/" + token + "/zip", "/api/s/" + token + "/assets/1/download", "/api/s/unknown-token", "/s/" + token, "/s/unknown-token/x"} {
		r := e.visit("GET", p, nil, nil)
		if r.h.Get("Referrer-Policy") != "no-referrer" || r.h.Get("X-Robots-Tag") != "noindex, nofollow" || r.h.Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: Referrer-Policy %q, X-Robots-Tag %q, Cache-Control %q", p, r.h.Get("Referrer-Policy"), r.h.Get("X-Robots-Tag"), r.h.Get("Cache-Control"))
		}
		if len(r.h.Values("Set-Cookie")) != 0 {
			t.Errorf("%s sets a cookie: %v", p, r.h.Values("Set-Cookie"))
		}
	}
	if r := e.visit("GET", "/s/"+token, nil, nil); r.status != 200 || !strings.Contains(string(r.body), "<title>") || r.h.Get("Cache-Control") == "" {
		t.Errorf("the visitor page: %d %q", r.status, r.h.Get("Cache-Control"))
	}
	if r := e.visit("GET", "/api/folders", nil, nil); r.h.Get("Referrer-Policy") != "same-origin" || r.h.Get("X-Robots-Tag") != "" {
		t.Errorf("the admin surface took the visitor headers: %q %q", r.h.Get("Referrer-Policy"), r.h.Get("X-Robots-Tag"))
	}
}

func TestPublicRoutesNeedNoSessionAndTheAdminOnesStillDo(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"can_download": "jpeg"}))
	for _, p := range []string{"", "/assets/1/thumb/small", "/assets/1/download", "/zip"} {
		if r := e.visit("GET", "/api/s/"+token+p, nil, nil); r.status != 200 {
			t.Errorf("GET /api/s/<token>%s with no session: %d", p, r.status)
		}
	}
	for _, p := range []string{"/api/folders", "/api/folders/3/assets", "/api/assets/1", "/api/assets/1/thumb/small", "/api/assets/1/download", "/api/shares", "/api/albums", "/api/trash"} {
		if r := e.visit("GET", p, nil, nil); r.status != 401 {
			t.Errorf("GET %s with no session: %d, want 401", p, r.status)
		}
	}
	if r := e.visit("POST", "/api/shares", map[string]any{"target_type": "folder", "target_id": 3, "can_download": "none"}, nil); r.status != 401 {
		t.Errorf("POST /api/shares with no session: %d", r.status)
	}
	if r := e.visit("DELETE", "/api/shares/1", nil, nil); r.status != 401 {
		t.Errorf("DELETE /api/shares/1 with no session: %d", r.status)
	}
}

// syncBuf is a log sink the server writes to from many goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestTokensPasswordsCookiesAndPresignedURLsNeverReachTheLog(t *testing.T) {
	var logs syncBuf
	e := newVEnv(t, nil, &logs)
	token, id := e.share(t, folderShare(3, map[string]any{"password": vPassword, "can_download": "original", "strip_gps": false}))
	e.visit("GET", "/api/s/"+token, nil, nil)
	e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": "errada-errada"}, nil) //nolint:gosec // a deliberately wrong test password
	ck := cookieOf(e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": vPassword}, nil))
	dl := e.visit("GET", "/api/s/"+token+"/assets/1/download", nil, nil, ck)
	e.visit("GET", "/api/s/"+token+"/assets/1/thumb/small", nil, nil, ck)
	e.visit("GET", "/api/s/"+token+"/zip", nil, nil, ck)
	e.visit("GET", "/s/"+token, nil, nil)
	e.visit("GET", "/api/s/some-other-token", nil, nil)
	// a failure inside a visitor route is logged as an error: the log must not carry the path with the token either
	e.bucket.Delete("2026/2026-09_Serra/2026-09-06_Rio/b.jpg")
	e.admin.Do("PATCH", "/api/folders/3", map[string]any{"cover_asset_id": 2}, 204, nil)
	e.visit("GET", "/api/s/"+token+"/zip", nil, nil, ck)
	strip := mustShare(t, e, folderShare(3, map[string]any{"can_download": "jpeg"}))
	if r := e.visit("GET", "/api/s/"+strip+"/assets/1/download", nil, nil); r.status != 500 {
		t.Fatalf("a missing object should be a 500, got %d", r.status)
	}
	e.admin.Do("DELETE", fmt.Sprintf("/api/shares/%d", id), nil, 204, nil)

	out := logs.String()
	if !strings.Contains(out, "erro interno") || !strings.Contains(out, "/api/s/:token/assets/1/download") {
		t.Fatalf("the log should show the failure with a redacted path:\n%s", out)
	}
	secrets := []string{token, strip, vPassword, "errada-errada", ck.Value, "X-Amz-Signature", "some-other-token", dl.h.Get("Location")}
	for _, s := range secrets {
		if s != "" && strings.Contains(out, s) {
			t.Errorf("the log contains %q", s)
		}
	}
}

// SQLite reuses ids. A link must die with its album or photo, or it would open the next one that gets the id.
func TestALinkDoesNotOpenAnAlbumOrPhotoThatReusesTheId(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	db := e.app.Server().DB
	mustExec(t, db, `INSERT INTO albums (id, name) VALUES (1, 'Antigo')`)
	e.admin.Do("POST", "/api/albums/1/assets", map[string]int{"asset_id": 2}, 204, nil)
	albumLink := mustShare(t, e, map[string]any{"target_type": "album", "target_id": 1})
	e.admin.Do("DELETE", "/api/albums/1", nil, 204, nil)
	var fresh albumOut2
	e.admin.Do("POST", "/api/albums", map[string]string{"name": "Novo"}, 201, &fresh)
	e.admin.Do("POST", fmt.Sprintf("/api/albums/%d/assets", fresh.ID), map[string]int{"asset_id": 4}, 204, nil)
	if fresh.ID != 1 {
		t.Fatalf("the new album got id %d: the test needs the id to be reused", fresh.ID)
	}
	if r := e.visit("GET", "/api/s/"+albumLink, nil, nil); r.status != 404 {
		t.Errorf("the old album link opens the new album: %d %s", r.status, r.body)
	}

	// asset 8 is the last id: purging it frees the id for the next upload
	assetLink := mustShare(t, e, map[string]any{"target_type": "asset", "target_id": 8})
	e.admin.Do("DELETE", "/api/assets/8", nil, 204, nil)
	e.admin.Do("DELETE", "/api/trash/8", nil, 204, nil)
	mustExec(t, db, `INSERT INTO assets (folder_id, key, kind, sha256, size, etag, width, height) VALUES (3, '2026/2026-09_Serra/2026-09-06_Rio/novo.jpg', 'photo', 'hnew', 1, 'e', 600, 400)`)
	var id int64
	if err := db.QueryRow(`SELECT id FROM assets WHERE sha256 = 'hnew'`).Scan(&id); err != nil || id != 8 {
		t.Fatalf("the new photo got id %d, %v: the test needs the id to be reused", id, err)
	}
	if r := e.visit("GET", "/api/s/"+assetLink, nil, nil); r.status != 404 {
		t.Errorf("the old photo link opens the new photo: %d %s", r.status, r.body)
	}
	var list []shareOut
	e.admin.Do("GET", "/api/shares", nil, 200, &list)
	for _, s := range list {
		if s.RevokedAt == nil {
			t.Errorf("share %d (%s %d) is still live", s.ID, s.TargetType, s.TargetID)
		}
	}
}

type albumOut2 struct {
	ID int64 `json:"id"`
}

func TestPublicStreamsAreCappedAndAnswerWhenFull(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"can_download": "original", "strip_gps": true}))
	srv := e.app.Server()

	release := srv.HoldStreams(8)
	for _, p := range []string{"/assets/1/download", "/zip"} {
		r := e.visit("GET", "/api/s/"+token+p, nil, nil)
		if r.status != 503 || r.h.Get("Retry-After") == "" || !strings.Contains(string(r.body), "Muitos downloads") {
			t.Errorf("%s with every place taken: %d %s", p, r.status, r.body)
		}
	}
	if r := e.visit("GET", "/api/s/"+token+"/assets/1/thumb/small", nil, nil); r.status != 200 {
		t.Errorf("thumbnails are not streams and must still work: %d", r.status)
	}
	release()
	if r := e.visit("GET", "/api/s/"+token+"/assets/1/download", nil, nil); r.status != 200 {
		t.Errorf("after the places are free: %d", r.status)
	}

	// two ZIPs per address; the places come back when they end
	free := srv.HoldZips("127.0.0.1", 2)
	if r := e.visit("GET", "/api/s/"+token+"/zip", nil, nil); r.status != 429 || r.h.Get("Retry-After") == "" {
		t.Errorf("a third ZIP from one address: %d", r.status)
	}
	if r := e.visit("GET", "/api/s/"+token+"/zip", nil, map[string]string{"X-Forwarded-For": "10.9.9.9"}); r.status != 200 {
		t.Errorf("another address is not limited: %d", r.status)
	}
	free()
	for range 3 { // sequential ZIPs never pile up
		if r := e.visit("GET", "/api/s/"+token+"/zip", nil, nil); r.status != 200 {
			t.Fatalf("a ZIP after the others ended: %d", r.status)
		}
	}
}

// In jpeg mode a RAW with no preview has nothing to send; it must not break the ZIP or show a button.
func TestJPEGModeLeavesOutAssetsWithoutAPreview(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	mustExec(t, e.app.Server().DB, `UPDATE assets SET thumb_failed = 1 WHERE id = 7`)
	token := mustShare(t, e, folderShare(3, map[string]any{"can_download": "jpeg", "strip_gps": false}))
	for _, a := range e.meta(t, token).Assets {
		if a.ID == 7 && a.Download {
			t.Error("the RAW without a preview is offered")
		}
		if a.ID == 1 && !a.Download {
			t.Error("a JPEG is not offered")
		}
	}
	if r := e.visit("GET", "/api/s/"+token+"/assets/7/download", nil, nil); r.status != 403 {
		t.Errorf("download of the RAW without a preview: %d", r.status)
	}
	got := names(zipOf(t, e.visit("GET", "/api/s/"+token+"/zip", nil, nil)))
	if strings.Join(got, ",") != "a.jpg,b.jpg" {
		t.Errorf("zip = %v, want the two JPEGs only", got)
	}
	mustExec(t, e.app.Server().DB, `UPDATE assets SET thumb_failed = 0, width = NULL WHERE id = 7`)
	if r := e.visit("GET", "/api/s/"+token+"/assets/7/download", nil, nil); r.status != 403 {
		t.Errorf("a RAW whose thumbnails were never made: %d", r.status)
	}
}

// One IPv6 subscriber holds a whole /64: its addresses share the lock.
func TestTheLockKeepsAnIPv6PrefixTogether(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	token := mustShare(t, e, folderShare(3, map[string]any{"password": vPassword}))
	unlock := func(ip string) vResp {
		return e.visit("POST", "/api/s/"+token+"/unlock", map[string]string{"password": "errada-errada"}, map[string]string{"X-Forwarded-For": ip}) //nolint:gosec // a deliberately wrong test password
	}
	for i := range 5 {
		if r := unlock(fmt.Sprintf("2001:db8:1:2::%x", i+1)); r.status != 401 {
			t.Fatalf("attempt %d: %d", i+1, r.status)
		}
	}
	if r := unlock("2001:db8:1:2:aaaa::1"); r.status != 429 {
		t.Errorf("another address of the same /64: %d, want 429", r.status)
	}
	other := e.visit("POST", "/api/s/"+mustShare(t, e, folderShare(3, map[string]any{"password": vPassword}))+"/unlock", map[string]string{"password": "x"}, map[string]string{"X-Forwarded-For": "2001:db8:1:3::1"})
	if other.status != 401 {
		t.Errorf("a different /64: %d, want 401", other.status)
	}
}

func TestAFolderLinkListsAPairAsItsEditAndOriginalsAsTheRAW(t *testing.T) {
	e := newVEnv(t, nil, io.Discard)
	seedPair(t, e.app)
	ev := ids(e.meta(t, mustShare(t, e, folderShare(2, nil))).Assets)
	if !slices.Contains(ev, 11) || slices.Contains(ev, 10) {
		t.Errorf("event link = %v, want the edit 11 and not the RAW 10", ev)
	}
	if orig := ids(e.meta(t, mustShare(t, e, folderShare(6, nil))).Assets); !eq(orig, []int64{10}) {
		t.Errorf("1-Originals link = %v, want the RAW 10", orig)
	}
}
