package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

// libApp returns an app with this library and a signed-in admin: folders 1 (2026) > 2 (event) > 3 (day) and 4 (other
// event), and assets 1 to 3 in the day folder, 4 in the other event, 5 trashed, 6 hidden.
func libApp(t *testing.T, tweak func(*config.Config)) (*apitest.App, *apitest.Client) {
	t.Helper()
	app := apitest.NewWith(t, tweak)
	return app, seedLib(t, app)
}

// seedLib signs the admin in on app and fills it with the library libApp describes.
func seedLib(t *testing.T, app *apitest.App) *apitest.Client {
	t.Helper()
	c := app.AddAdmin()
	db := app.Server().DB
	for _, q := range []string{
		`INSERT INTO folders (id, parent_id, name, path) VALUES (1, NULL, '2026', '2026'), (2, 1, '2026-09_Serra', '2026/2026-09_Serra'),
			(3, 2, '2026-09-06_Rio', '2026/2026-09_Serra/2026-09-06_Rio'), (4, 1, '2026-12_Faixa', '2026/2026-12_Faixa'), (5, 1, '2026-11_Vazio', '2026/2026-11_Vazio')`,
		`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, taken_at, width, height, exif_json, deleted_at, hidden) VALUES
			(1, 3, '2026/2026-09_Serra/2026-09-06_Rio/b.jpg', 'photo', 'h1', 1, 'e', '2026-09-06T11:00:00', 600, 400,
				'{"Make":"SONY","Model":"ILCE-7M4","LensModel":"FE 35mm F1.8","ISO":"400","FNumber":"2.8","ExposureTime":"1/250","FocalLength":"35.0 mm","GPSLatitude":"-23.512345","GPSLongitude":"-46.6"}', NULL, 0),
			(2, 3, '2026/2026-09_Serra/2026-09-06_Rio/a.jpg', 'photo', 'h2', 1, 'e', '2026-09-06T10:00:00', 600, 400, '{}', NULL, 0),
			(3, 3, '2026/2026-09_Serra/2026-09-06_Rio/c.mp4', 'video', 'h3', 1, 'e', NULL, 1920, 1080, NULL, NULL, 0),
			(4, 4, '2026/2026-12_Faixa/d.jpg', 'photo', 'h4', 1, 'e', '2026-12-01T09:00:00', 600, 400, '{}', NULL, 0),
			(5, 3, '2026/2026-09_Serra/2026-09-06_Rio/t.jpg', 'photo', 'h5', 1, 'e', '2026-09-06T09:00:00', 600, 400, '{}', '2026-12-01T00:00:00Z', 0),
			(6, 3, '2026/2026-09_Serra/2026-09-06_Rio/g.jpg', 'photo', 'h6', 1, 'e', '2026-09-06T08:00:00', 600, 400, '{}', NULL, 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

type item struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	TakenAt  *string `json:"taken_at"`
	Favorite bool    `json:"favorite"`
}
type page struct {
	Assets     []item  `json:"assets"`
	NextCursor *string `json:"next_cursor"`
}
type node struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Count    int     `json:"count"`
	Cover    *int64  `json:"cover_asset_id"`
	Children []*node `json:"children"`
}

func TestFoldersTreeRollsCountsAndCoversUpAndSkipsEmptyFolders(t *testing.T) {
	_, c := libApp(t, nil)
	var tree []*node
	c.Do("GET", "/api/folders", nil, 200, &tree)
	if len(tree) != 1 || tree[0].Name != "2026" || tree[0].Count != 4 {
		t.Fatalf("tree = %+v, want the year with 4 visible assets", tree)
	}
	kids := tree[0].Children
	if len(kids) != 2 || kids[0].Name != "2026-09_Serra" || kids[0].Count != 3 || kids[1].Count != 1 {
		t.Fatalf("events = %+v, want Serra (3) and Faixa (1); the empty and trashed-only folders are left out", kids)
	}
	// the day folder's first asset by date is a.jpg (2); an untimed video goes last
	if kids[0].Cover == nil || *kids[0].Cover != 2 || len(kids[0].Children) != 1 || kids[0].Children[0].Children == nil {
		t.Errorf("cover = %v, children = %+v", kids[0].Cover, kids[0].Children)
	}
}

func TestFolderCoverMustBelongToTheFolderOr422(t *testing.T) {
	_, c := libApp(t, nil)
	c.Do("PATCH", "/api/folders/2", map[string]any{"cover_asset_id": 1}, 204, nil) // a photo of a subfolder is in the event
	var tree []*node
	c.Do("GET", "/api/folders", nil, 200, &tree)
	if got := tree[0].Children[0].Cover; got == nil || *got != 1 {
		t.Errorf("cover after the PATCH = %v, want 1", got)
	}
	for _, id := range []int{4, 5, 6, 99} { // another event, trashed, hidden, unknown
		var e struct {
			Error struct{ Code, Message string }
		}
		if got := c.DoRaw("PATCH", "/api/folders/2", map[string]any{"cover_asset_id": id}, &e); got != 422 || !strings.Contains(e.Error.Message, "capa") {
			t.Errorf("cover %d: status %d, message %q; want 422 in pt-BR", id, got, e.Error.Message)
		}
	}
	if got := c.Status("PATCH", "/api/folders/99", map[string]any{"cover_asset_id": 1}); got != 404 {
		t.Errorf("unknown folder: status %d, want 404", got)
	}
	if got := c.Status("PATCH", "/api/folders/2", map[string]any{}); got != 400 {
		t.Errorf("no cover: status %d, want 400", got)
	}
}

func TestFolderAssetsAreTheSubtreeByDateAndHideTrashedAndHidden(t *testing.T) {
	_, c := libApp(t, nil)
	var p page
	c.Do("GET", "/api/folders/2/assets", nil, 200, &p)
	var ids []int64
	for _, a := range p.Assets {
		ids = append(ids, a.ID)
	}
	if fmt.Sprint(ids) != "[2 1 3]" || p.NextCursor != nil {
		t.Errorf("ids = %v, next = %v; want [2 1 3] (by date, the untimed video last) and no next page", ids, p.NextCursor)
	}
	if p.Assets[0].Name != "a.jpg" || p.Assets[2].Kind != "video" {
		t.Errorf("assets = %+v", p.Assets)
	}
	if got := c.Status("GET", "/api/folders/99/assets", nil); got != 404 {
		t.Errorf("unknown folder: status %d, want 404", got)
	}
	if got := c.Status("GET", "/api/folders/2/assets?cursor=nope", nil); got != 400 {
		t.Errorf("bad cursor: status %d, want 400", got)
	}
}

func TestFolderAssetsPageOver500AssetsWithoutGapsOrRepeats(t *testing.T) {
	app, c := libApp(t, nil)
	db := app.Server().DB
	tx, _ := db.Begin()
	for i := range 650 { // many share a second, so the id must break ties
		_, err := tx.Exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag, taken_at, width, height) VALUES (4, ?, 'photo', ?, 1, 'e', ?, 6, 4)`,
			fmt.Sprintf("2026/2026-12_Faixa/p%04d.jpg", i), fmt.Sprintf("p%d", i), fmt.Sprintf("2026-12-%02dT10:00:%02d+02:00", 1+i/100, i%7))
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	var prevKey string
	cursor, pages := "", 0
	for {
		var p page
		c.Do("GET", "/api/folders/4/assets?cursor="+url.QueryEscape(cursor), nil, 200, &p)
		pages++
		for _, a := range p.Assets {
			k := fmt.Sprintf("%s|%08d", *a.TakenAt, a.ID)
			if seen[a.ID] || k < prevKey {
				t.Fatalf("asset %d repeated or out of order (%s after %s)", a.ID, k, prevKey)
			}
			seen[a.ID], prevKey = true, k
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if len(seen) != 651 || pages < 3 { // 650 plus asset 4
		t.Errorf("%d assets over %d pages, want 651 over at least 3", len(seen), pages)
	}
}

func TestAssetDetailHasTheCameraDataAndNeverTheCoordinates(t *testing.T) {
	_, c := libApp(t, nil)
	var d struct {
		Name, Lens, Camera, Aperture, Shutter string
		ISO                                   string `json:"iso"`
		FocalLength                           string `json:"focal_length"`
		HasLocation                           bool   `json:"has_location"`
		Width, Height                         int
		FolderID                              int64  `json:"folder_id"`
		TakenAt                               string `json:"taken_at"`
	}
	c.Do("GET", "/api/assets/1", nil, 200, &d)
	if d.Camera != "SONY ILCE-7M4" || d.Lens != "FE 35mm F1.8" || d.ISO != "400" || d.Aperture != "2.8" || d.Shutter != "1/250" || d.FocalLength != "35.0 mm" ||
		!d.HasLocation || d.Width != 600 || d.FolderID != 3 || d.TakenAt != "2026-09-06T11:00:00" {
		t.Errorf("detail = %+v", d)
	}
	var raw json.RawMessage
	c.Do("GET", "/api/assets/1", nil, 200, &raw)
	if strings.Contains(string(raw), "23.5") || strings.Contains(string(raw), "46.6") {
		t.Errorf("the response carries coordinates: %s", raw)
	}
	var d2 struct {
		HasLocation bool `json:"has_location"`
	}
	c.Do("GET", "/api/assets/2", nil, 200, &d2)
	if d2.HasLocation {
		t.Error("an asset without GPS is flagged as located")
	}
	for _, id := range []int{5, 6, 99} {
		if got := c.Status("GET", fmt.Sprintf("/api/assets/%d", id), nil); got != 404 {
			t.Errorf("asset %d (trashed, hidden, unknown): status %d, want 404", id, got)
		}
	}
}

func TestFavoriteTogglesAndShowsInTheList(t *testing.T) {
	_, c := libApp(t, nil)
	c.Do("PATCH", "/api/assets/2", map[string]any{"favorite": true}, 200, nil)
	var p page
	c.Do("GET", "/api/folders/3/assets", nil, 200, &p)
	if !p.Assets[0].Favorite {
		t.Errorf("assets = %+v, want the first favorite", p.Assets)
	}
	c.Do("PATCH", "/api/assets/2", map[string]any{"favorite": false}, 200, nil)
	if got := c.Status("PATCH", "/api/assets/2", map[string]any{}); got != 400 {
		t.Errorf("no favorite: status %d, want 400", got)
	}
	for _, id := range []int{5, 6, 99} {
		if got := c.Status("PATCH", fmt.Sprintf("/api/assets/%d", id), map[string]any{"favorite": true}); got != 404 {
			t.Errorf("asset %d: status %d, want 404", id, got)
		}
	}
}

func TestDownloadRedirectsToAShortLivedPresignedURLWithASafeName(t *testing.T) {
	fake := fakes3.New(t, "b")
	_, c := libApp(t, func(cfg *config.Config) {
		cfg.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	cl := *c.HTTP()
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(id int) *http.Response {
		req, _ := http.NewRequest("GET", c.App().URL()+fmt.Sprintf("/api/assets/%d/download", id), nil)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	res := get(1)
	loc, _ := url.Parse(res.Header.Get("Location"))
	if res.StatusCode != 302 || loc.Query().Get("X-Amz-Signature") == "" {
		t.Fatalf("status %d, location %q; want 302 to a presigned URL", res.StatusCode, loc)
	}
	if exp, err := strconv.Atoi(loc.Query().Get("X-Amz-Expires")); err != nil || exp <= 0 || exp >= 600 {
		t.Errorf("X-Amz-Expires = %q, want under 10 minutes", loc.Query().Get("X-Amz-Expires"))
	}
	if d := loc.Query().Get("response-content-disposition"); d != "attachment; filename*=UTF-8''b.jpg" {
		t.Errorf("content disposition = %q, want the plain file name, not the key's folders", d)
	}
	for _, id := range []int{5, 6, 99} {
		if got := get(id).StatusCode; got != 404 {
			t.Errorf("asset %d: status %d, want 404", id, got)
		}
	}
}

func TestDownloadWithoutStorageIs503(t *testing.T) {
	_, c := libApp(t, nil)
	if got := c.Status("GET", "/api/assets/1/download", nil); got != 503 {
		t.Errorf("status %d, want 503", got)
	}
}

func TestAPairListsAsItsEditWithTheRAWsMarksAndTheRAWOnlyInOriginals(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	ev := folderItems(t, c, 2)
	if _, ok := ev[10]; ok {
		t.Error("the event lists the paired RAW 10")
	}
	if e, ok := ev[11]; !ok || e.RawID == nil || *e.RawID != 10 || e.Edited || e.Rating == nil || *e.Rating != 5 || e.Label == nil || *e.Label != "Vermelho" {
		t.Errorf("edit = %+v, want raw_id 10 with the RAW's 5 stars and Vermelho", e)
	}
	orig := folderItems(t, c, 6)
	if r := orig[10]; len(orig) != 1 || !r.Edited || r.RawID != nil {
		t.Errorf("1-Originals = %+v, want only the RAW, edited", orig)
	}
	var edit, raw pairItem
	c.Do("GET", "/api/assets/11", nil, 200, &edit)
	if edit.RawID == nil || *edit.RawID != 10 || edit.Edited || edit.Rating == nil || *edit.Rating != 5 {
		t.Errorf("edit detail = %+v", edit)
	}
	c.Do("GET", "/api/assets/10", nil, 200, &raw)
	if !raw.Edited || raw.RawID != nil {
		t.Errorf("RAW detail = %+v", raw)
	}
}

func TestFavoriteOnEitherMemberOfAPairSetsBoth(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	favs := func() int {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE id IN (10, 11) AND favorite = 1`)
	}
	if _, err := app.Server().DB.Exec(`UPDATE assets SET favorite = 1 WHERE id IN (10, 11)`); err != nil {
		t.Fatal(err)
	}
	var d pairItem
	c.Do("PATCH", "/api/assets/11", map[string]any{"favorite": false}, 200, &d)
	if d.Favorite || favs() != 0 {
		t.Errorf("unfavorite the edit: answer %+v, %d favorites left, want none", d, favs())
	}
	c.Do("PATCH", "/api/assets/10", map[string]any{"favorite": true}, 200, &d)
	if !d.Favorite || favs() != 2 {
		t.Errorf("favorite the RAW: answer %+v, %d favorites, want 2", d, favs())
	}
}

func TestFolderCountsCountAPairOnceWhereBothAreUnderTheFolder(t *testing.T) {
	app := apitest.New(t)
	c := app.AddAdmin()
	if _, err := app.Server().DB.Exec(`INSERT INTO folders (id, parent_id, name, path) VALUES (1, NULL, '2026', '2026'),
			(2, 1, '2026-09_Serra', '2026/2026-09_Serra'), (3, 2, '2026-09-06_Rio', '2026/2026-09_Serra/2026-09-06_Rio'),
			(4, 3, '1-Originals', '2026/2026-09_Serra/2026-09-06_Rio/1-Originals'), (5, 3, '2-Exports', '2026/2026-09_Serra/2026-09-06_Rio/2-Exports'),
			(6, 1, '2026-10_Lago', '2026/2026-10_Lago'), (7, 6, '1-Originals', '2026/2026-10_Lago/1-Originals'), (8, 6, '2-Exports', '2026/2026-10_Lago/2-Exports');
		INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES
			(1, 4, 'a.ARW', 'photo', 'h1', 1, 'e'), (2, 4, 'b.ARW', 'photo', 'h2', 1, 'e'), (3, 5, 'a.jpg', 'photo', 'h3', 1, 'e'),
			(4, 7, 'c.ARW', 'photo', 'h4', 1, 'e'), (5, 8, 'c.jpg', 'photo', 'h5', 1, 'e');
		UPDATE assets SET edit_id = 3 WHERE id = 1; UPDATE assets SET edit_id = 5 WHERE id = 4`); err != nil {
		t.Fatal(err)
	}
	var tree []*node
	c.Do("GET", "/api/folders", nil, 200, &tree)
	got := map[int64]int{}
	var walk func(ns []*node)
	walk = func(ns []*node) {
		for _, n := range ns {
			got[n.ID] = n.Count
			walk(n.Children)
		}
	}
	walk(tree)
	want := map[int64]int{1: 3, 2: 2, 3: 2, 4: 2, 5: 1, 6: 1, 7: 1, 8: 1}
	if len(got) != len(want) {
		t.Fatalf("counts = %v, want %v", got, want)
	}
	for id, n := range want {
		if got[id] != n {
			t.Errorf("counts = %v, want %v", got, want)
			break
		}
	}
}

func TestARAWWhoseEditLeftListsAgainBeforeTheLinksAreRebuilt(t *testing.T) {
	for name, gone := range map[string]string{
		"hidden":  `UPDATE assets SET hidden = 1 WHERE id = 11`,
		"deleted": `UPDATE assets SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = 11`,
	} {
		t.Run(name, func(t *testing.T) {
			app, c := libApp(t, nil)
			seedPair(t, app)
			if _, err := app.Server().DB.Exec(gone); err != nil {
				t.Fatal(err)
			}
			if r, ok := folderItems(t, c, 2)[10]; !ok || r.Edited {
				t.Errorf("event RAW 10 = %+v, listed %v; want it listed and not edited, as its edit left", r, ok)
			}
			var pg struct{ Assets []pairItem }
			c.Do("GET", "/api/assets", nil, 200, &pg)
			found := false
			for _, a := range pg.Assets {
				found = found || a.ID == 10
			}
			if !found {
				t.Error("/api/assets leaves out the RAW 10 though its edit left")
			}
		})
	}
}

func TestATrashedRAWIsNotOfferedByItsEdit(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	if _, err := app.Server().DB.Exec(`UPDATE assets SET deleted_at = '2026-01-01T00:00:00Z', favorite = 1 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	if e := folderItems(t, c, 2)[11]; e.RawID != nil || e.Favorite || e.Rating != nil || e.Label != nil {
		t.Errorf("edit = %+v, want no raw_id and none of the trashed RAW's marks", e)
	}
}

func TestFavoriteOnATrashedAssetChangesNothing(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	if _, err := app.Server().DB.Exec(`UPDATE assets SET deleted_at = '2026-01-01T00:00:00Z' WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	c.Do("PATCH", "/api/assets/10", map[string]any{"favorite": true}, 404, nil)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE favorite = 1`); n != 0 {
		t.Errorf("%d favorites after a PATCH on a trashed RAW, want 0", n)
	}
}

func TestTabsSplitAListingIntoEditedAndUneditedWithCounts(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	if _, err := app.Server().DB.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, day) VALUES
		(12, 6, '2026/2026-09_Serra/1-Originals/q.ARW', 'photo', 'h12', 1, 'e', '2026-09-06')`); err != nil {
		t.Fatal(err)
	}
	type page struct {
		Assets []pairItem
		Counts *struct{ Edited, Unedited int }
	}
	list := func(path string) (ids []int64, counts string) {
		var p page
		c.Do("GET", path, nil, 200, &p)
		for _, a := range p.Assets {
			ids = append(ids, a.ID)
		}
		if p.Counts != nil {
			counts = fmt.Sprint(*p.Counts)
		}
		return ids, counts
	}
	all, counts := list("/api/folders/2/assets")
	if counts != fmt.Sprintf("{%d 1}", len(all)-1) {
		t.Errorf("event counts = %s with %d listed, want all but q.ARW edited", counts, len(all))
	}
	if ids, _ := list("/api/folders/2/assets?edited=0"); fmt.Sprint(ids) != "[12]" {
		t.Errorf("event Não editadas = %v, want [12]", ids)
	}
	if ids, _ := list("/api/folders/2/assets?edited=1"); len(ids) != len(all)-1 || slices.Contains(ids, 12) {
		t.Errorf("event Editadas = %v, want all but 12", ids)
	}
	if ids, counts := list("/api/folders/6/assets?edited=1"); fmt.Sprint(ids) != "[10]" || counts != "{1 1}" {
		t.Errorf("1-Originals Editadas = %v %s, want the edited RAW 10 and {1 1}", ids, counts)
	}
	if got := c.Status("GET", "/api/folders/2/assets?edited=2", nil); got != 400 {
		t.Errorf("edited=2: status %d, want 400", got)
	}
}
