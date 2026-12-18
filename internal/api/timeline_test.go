package api_test

import (
	"context"
	"fmt"
	"net/url"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/library"
)

type tlItem struct {
	ID  int64   `json:"id"`
	Day *string `json:"day"`
}
type tlPage struct {
	Assets     []tlItem `json:"assets"`
	NextCursor *string  `json:"next_cursor"`
}

func idsOf(p tlPage) string {
	var s []int64
	for _, a := range p.Assets {
		s = append(s, a.ID)
	}
	return fmt.Sprint(s)
}

// timeline is libApp with the day filled the way the server does at start: 1, 2 and 3 on 2026-09-06 (3 by its folder),
// 4 on 2026-12-01; 5 is trashed and 6 hidden. Asset 2 becomes a favorite, a second camera and lens go on asset 4.
func timeline(t *testing.T) *apitest.Client {
	t.Helper()
	app, c := libApp(t, nil)
	db := app.Server().DB
	for _, q := range []string{
		`UPDATE assets SET day = '2026-09-06' WHERE id = 3`, // what the index writes for a file with no EXIF date under 2026-09-06_Rio
		`UPDATE assets SET favorite = 1 WHERE id = 2`,
		`UPDATE assets SET exif_json = '{"Make":"Canon","Model":"Canon EOS R6","LensModel":"RF 50mm F1.8"}' WHERE id = 4`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := library.BackfillDays(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAllAssetsAreNewestDayFirstAndSkipTrashHiddenAndPresets(t *testing.T) {
	c := timeline(t)
	app := c.App()
	if _, err := app.Server().DB.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, day) VALUES (7, 1, '_presets/x.xmp', 'preset', 'h7', 1, 'e', '2026-12-31')`); err != nil {
		t.Fatal(err)
	}
	var p tlPage
	c.Do("GET", "/api/assets", nil, 200, &p)
	if got := idsOf(p); got != "[4 3 2 1]" || p.NextCursor != nil || *p.Assets[0].Day != "2026-12-01" {
		t.Errorf("ids = %s, next = %v; want [4 3 2 1] (newest day first, then id descending)", got, p.NextCursor)
	}
}

func TestAllAssetsPageWithoutGapsOrRepeats(t *testing.T) {
	c := timeline(t)
	tx, _ := c.App().Server().DB.Begin()
	for i := range 450 {
		if _, err := tx.Exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag, day) VALUES (4, ?, 'photo', ?, 1, 'e', ?)`,
			fmt.Sprintf("2026/2026-12_Faixa/p%04d.jpg", i), fmt.Sprintf("p%d", i), fmt.Sprintf("2026-11-%02d", 1+i%3)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	seen, cursor, pages, prevDay, prevID := map[int64]bool{}, "", 0, "9999", int64(1<<62)
	for {
		var p tlPage
		c.Do("GET", "/api/assets?cursor="+url.QueryEscape(cursor), nil, 200, &p)
		pages++
		for _, a := range p.Assets {
			if seen[a.ID] || *a.Day > prevDay || (*a.Day == prevDay && a.ID > prevID) {
				t.Fatalf("asset %d repeated or out of order (%s after %s)", a.ID, *a.Day, prevDay)
			}
			seen[a.ID], prevDay, prevID = true, *a.Day, a.ID
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if len(seen) != 454 || pages != 3 {
		t.Errorf("%d assets over %d pages, want 454 over 3", len(seen), pages)
	}
}

func TestAllAssetsFilters(t *testing.T) {
	c := timeline(t)
	for q, want := range map[string]string{
		"from=2026-09-07":                 "[4]",
		"to=2026-09-06":                   "[3 2 1]", // inclusive
		"from=2026-09-06&to=2026-09-06":   "[3 2 1]",
		"kind=video":                      "[3]",
		"kind=photo":                      "[4 2 1]",
		"favorite=1":                      "[2]",
		"camera=SONY+ILCE-7M4":            "[1]",
		"camera=Canon+EOS+R6":             "[4]", // the make is not repeated when the model starts with it
		"lens=FE+35mm+F1.8":               "[1]",
		"kind=photo&from=2026-09-07":      "[4]",
		"camera=SONY+ILCE-7M4&favorite=1": "[]",
		"camera=Canon+EOS+R6&lens=RF+50mm+F1.8&kind=photo&to=2026-12-01": "[4]",
	} {
		var p tlPage
		c.Do("GET", "/api/assets?"+q, nil, 200, &p)
		if got := idsOf(p); got != want {
			t.Errorf("?%s = %s, want %s", q, got, want)
		}
	}
}

func TestAllAssetsBadFiltersAre400WithFieldErrors(t *testing.T) {
	c := timeline(t)
	for q, field := range map[string]string{"from=2026-13-01": "from", "to=ontem": "to", "kind=audio": "kind", "favorite=2": "favorite", "from=2026-09-09&to=2026-09-01": "to"} {
		var e struct {
			Error struct {
				Fields map[string]string
			}
		}
		if got := c.DoRaw("GET", "/api/assets?"+q, nil, &e); got != 400 || e.Error.Fields[field] == "" {
			t.Errorf("?%s: status %d, fields %v; want 400 naming %s", q, got, e.Error.Fields, field)
		}
	}
	if got := c.Status("GET", "/api/assets?cursor=nope", nil); got != 400 {
		t.Errorf("bad cursor: status %d, want 400", got)
	}
}

func TestAssetFacetsCountCamerasAndLensesOfLiveAssets(t *testing.T) {
	c := timeline(t)
	var f struct {
		Cameras []struct {
			Value string
			Count int
		}
		Lenses []struct {
			Value string
			Count int
		}
	}
	c.Do("GET", "/api/assets/facets", nil, 200, &f)
	if fmt.Sprint(f.Cameras) != "[{Canon EOS R6 1} {SONY ILCE-7M4 1}]" || fmt.Sprint(f.Lenses) != "[{FE 35mm F1.8 1} {RF 50mm F1.8 1}]" {
		t.Errorf("facets = %+v", f)
	}
}

func TestAllAssetsNeedASession(t *testing.T) {
	app := apitest.New(t)
	for _, p := range []string{"/api/assets", "/api/assets/facets"} {
		if got := app.Anon().Status("GET", p, nil); got != 401 {
			t.Errorf("%s without a session: status %d, want 401", p, got)
		}
	}
}

// A file with no camera date shows under the day its folder names, and keeps its place at the end of that day.
func TestFolderViewGroupsByDayAndKeepsUndatedFilesLastInTheirDay(t *testing.T) {
	c := timeline(t)
	var p tlPage
	c.Do("GET", "/api/folders/3/assets", nil, 200, &p)
	if idsOf(p) != "[2 1 3]" || *p.Assets[2].Day != "2026-09-06" {
		t.Errorf("ids = %s, day of the video = %v; want [2 1 3] and 2026-09-06", idsOf(p), p.Assets[2].Day)
	}
}

// Asset 1 gets 4 stars and Vermelho, asset 2 gets 2 stars and Azul, asset 4 has a label and no stars; the trashed 5 has Vermelho too.
func TestAllAssetsCarryAndFilterByRatingAndLabel(t *testing.T) {
	c := timeline(t)
	if _, err := c.App().Server().DB.Exec(`UPDATE assets SET rating = 4, label = 'Vermelho' WHERE id = 1;
		UPDATE assets SET rating = 2, label = 'Azul' WHERE id = 2; UPDATE assets SET label = 'Vermelho' WHERE id = 4;
		UPDATE assets SET rating = 5, label = 'Vermelho' WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	var p struct {
		Assets []struct {
			ID     int64
			Rating *int
			Label  *string
		}
	}
	c.Do("GET", "/api/assets", nil, 200, &p)
	if a := p.Assets[3]; a.ID != 1 || *a.Rating != 4 || *a.Label != "Vermelho" || p.Assets[0].Rating != nil {
		t.Errorf("items = %+v, want asset 1 with 4 and Vermelho and asset 4 without stars", p.Assets)
	}
	for q, want := range map[string]string{
		"rating_min=3": "[1]", "rating_min=2": "[2 1]", "label=Vermelho": "[4 1]", "rating_min=1&label=Vermelho": "[1]", "label=Nada": "[]",
	} {
		var pg tlPage
		c.Do("GET", "/api/assets?"+q, nil, 200, &pg)
		if got := idsOf(pg); got != want {
			t.Errorf("?%s = %s, want %s", q, got, want)
		}
	}
	for _, v := range []string{"0", "6", "x"} {
		c.Do("GET", "/api/assets?rating_min="+v, nil, 400, nil)
	}
	var f struct {
		Labels []struct {
			Value string
			Count int
		}
	}
	c.Do("GET", "/api/assets/facets", nil, 200, &f)
	if fmt.Sprint(f.Labels) != "[{Azul 1} {Vermelho 2}]" {
		t.Errorf("labels = %+v, want the visible ones only", f.Labels)
	}
	var d struct {
		Rating *int
		Label  *string
	}
	c.Do("GET", "/api/assets/1", nil, 200, &d)
	if *d.Rating != 4 || *d.Label != "Vermelho" {
		t.Errorf("detail = %+v", d)
	}
}

func TestAllAssetsShowAPairOnceWithTheRAWsMarks(t *testing.T) {
	c := timeline(t)
	seedPair(t, c.App())
	if _, err := c.App().Server().DB.Exec(`UPDATE assets SET favorite = 1 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"": "[4 11 3 2 1]", "favorite=1": "[11 2]", "rating_min=5": "[11]", "label=Vermelho": "[11]"} {
		var pg tlPage
		c.Do("GET", "/api/assets?"+q, nil, 200, &pg)
		if got := idsOf(pg); got != want {
			t.Errorf("?%s = %s, want %s", q, got, want)
		}
	}
	var f struct {
		Labels []struct {
			Value string
			Count int
		}
	}
	c.Do("GET", "/api/assets/facets", nil, 200, &f)
	if fmt.Sprint(f.Labels) != "[{Vermelho 1}]" {
		t.Errorf("labels = %+v, want the pair counted once, by the RAW's label", f.Labels)
	}
	if _, err := c.App().Server().DB.Exec(`UPDATE assets SET label = 'Azul' WHERE id = 11`); err != nil {
		t.Fatal(err)
	}
	c.Do("GET", "/api/assets/facets", nil, 200, &f)
	if fmt.Sprint(f.Labels) != "[{Azul 1}]" {
		t.Errorf("labels = %+v, want only the edit's own label", f.Labels)
	}
}

func TestAllAssetsTabs(t *testing.T) {
	c := timeline(t)
	seedPair(t, c.App())
	if _, err := c.App().Server().DB.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, day) VALUES
		(12, 6, '2026/2026-09_Serra/1-Originals/q.ARW', 'photo', 'h12', 1, 'e', '2026-09-06')`); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"edited=0": "[12]", "edited=1": "[4 11 3 2 1]", "edited=1&favorite=1": "[2]"} {
		var pg tlPage
		c.Do("GET", "/api/assets?"+q, nil, 200, &pg)
		if got := idsOf(pg); got != want {
			t.Errorf("?%s = %s, want %s", q, got, want)
		}
	}
	var p struct {
		Counts struct{ Edited, Unedited int }
	}
	c.Do("GET", "/api/assets?favorite=1", nil, 200, &p)
	if fmt.Sprint(p.Counts) != "{1 0}" {
		t.Errorf("counts with favorite=1 = %v, want {1 0}", p.Counts)
	}
	if got := c.Status("GET", "/api/assets?edited=x", nil); got != 400 {
		t.Errorf("edited=x: status %d, want 400", got)
	}
}
