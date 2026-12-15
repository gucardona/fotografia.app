package api_test

import (
	"fmt"
	"testing"
)

type album struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Cover *int64 `json:"cover_asset_id"`
}

func TestAlbumsCRUDAndItsPhotos(t *testing.T) {
	app, c := libApp(t, nil)
	var a album
	c.Do("POST", "/api/albums", map[string]any{"name": "  Favoritas da serra "}, 201, &a)
	if a.ID == 0 || a.Name != "Favoritas da serra" || a.Count != 0 {
		t.Fatalf("created = %+v, want the trimmed name and no photos", a)
	}
	for _, name := range []string{"", "   ", string(make([]byte, 81))} {
		if got := c.Status("POST", "/api/albums", map[string]any{"name": name}); got != 400 {
			t.Errorf("name %q: status %d, want 400", name, got)
		}
	}

	path := fmt.Sprintf("/api/albums/%d/assets", a.ID)
	c.Do("POST", path, map[string]any{"asset_id": 4}, 204, nil)
	c.Do("POST", path, map[string]any{"asset_id": 2}, 204, nil)
	c.Do("POST", path, map[string]any{"asset_id": 4}, 204, nil) // again: nothing changes
	for _, id := range []int{5, 6, 99} {
		if got := c.Status("POST", path, map[string]any{"asset_id": id}); got != 404 {
			t.Errorf("add asset %d (trashed, hidden, unknown): status %d, want 404", id, got)
		}
	}
	var p page
	c.Do("GET", path, nil, 200, &p)
	if len(p.Assets) != 2 || p.Assets[0].ID != 4 || p.Assets[1].ID != 2 || p.NextCursor != nil {
		t.Errorf("album assets = %+v, want 4 then 2 in the order they were added", p.Assets)
	}

	c.Do("PATCH", fmt.Sprintf("/api/albums/%d", a.ID), map[string]any{"name": "Serra"}, 200, &a)
	var list []album
	c.Do("GET", "/api/albums", nil, 200, &list)
	if len(list) != 1 || list[0].Name != "Serra" || list[0].Count != 2 || list[0].Cover == nil || *list[0].Cover != 4 {
		t.Errorf("albums = %+v, want Serra with 2 photos and the first as cover", list)
	}

	// a trashed photo leaves the album's count and list
	app.Server().DB.Exec(`UPDATE assets SET deleted_at = '2026-12-01T00:00:00Z' WHERE id = 4`) //nolint:errcheck,gosec // test setup
	c.Do("GET", path, nil, 200, &p)
	if len(p.Assets) != 1 {
		t.Errorf("album assets after a trash = %+v, want only asset 2", p.Assets)
	}

	c.Do("DELETE", path+"/2", nil, 204, nil)
	c.Do("GET", path, nil, 200, &p)
	if len(p.Assets) != 0 {
		t.Errorf("album assets after the removal = %+v", p.Assets)
	}

	c.Do("DELETE", fmt.Sprintf("/api/albums/%d", a.ID), nil, 204, nil)
	one := fmt.Sprintf("/api/albums/%d", a.ID)
	if got := c.Status("PATCH", one, map[string]any{"name": "x"}); got != 404 {
		t.Errorf("PATCH a deleted album: status %d, want 404", got)
	}
	if got := c.Status("DELETE", one, nil); got != 404 {
		t.Errorf("DELETE a deleted album: status %d, want 404", got)
	}
	if got := c.Status("GET", path, nil); got != 404 {
		t.Errorf("photos of a deleted album: status %d, want 404", got)
	}
	var n int
	if err := app.Server().DB.QueryRow(`SELECT COUNT(*) FROM assets WHERE id IN (2, 4)`).Scan(&n); err != nil || n != 2 {
		t.Errorf("deleting the album removed photos: %d left", n)
	}
}

// A preset or other non-photo file is not part of the gallery: it answers 404 like a trashed one.
func TestOnlyPhotosAndVideosAreInTheGallery(t *testing.T) {
	app, c := libApp(t, nil)
	app.Server().DB.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES (7, 3, '2026/p.xmp', 'preset', 'h7', 1, 'e')`) //nolint:errcheck,gosec // test setup
	var a album
	c.Do("POST", "/api/albums", map[string]any{"name": "A"}, 201, &a)
	if got := c.Status("POST", fmt.Sprintf("/api/albums/%d/assets", a.ID), map[string]any{"asset_id": 7}); got != 404 {
		t.Errorf("add a preset: status %d, want 404", got)
	}
	if got := c.Status("GET", "/api/assets/7", nil); got != 404 {
		t.Errorf("preset detail: status %d, want 404", got)
	}
	if got := c.Status("PATCH", "/api/assets/7", map[string]any{"favorite": true}); got != 404 {
		t.Errorf("preset favorite: status %d, want 404", got)
	}
	if got := c.Status("GET", "/api/assets/7/download", nil); got != 404 {
		t.Errorf("preset download: status %d, want 404", got)
	}
}
