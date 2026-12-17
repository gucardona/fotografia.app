package api_test

import (
	"fmt"
	"testing"

	"fotografia/internal/api/apitest"
)

func countShares(t *testing.T, app *apitest.App) int {
	t.Helper()
	return apitest.CountRows(t, app, `SELECT COUNT(*) FROM shares`)
}

// seedPair adds to libApp's library folder 6, the event's 1-Originals, with the RAW 10 (favorite off, 5 stars,
// Vermelho) linked to its edit 11 (no marks) in the day folder 3, as library.LinkPairs leaves them.
func seedPair(t *testing.T, app *apitest.App) {
	t.Helper()
	if _, err := app.Server().DB.Exec(`INSERT INTO folders (id, parent_id, name, path) VALUES (6, 2, '1-Originals', '2026/2026-09_Serra/1-Originals');
		INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, taken_at, day, width, height, rating, label) VALUES
			(10, 6, '2026/2026-09_Serra/1-Originals/p.ARW', 'photo', 'h10', 1, 'e', '2026-09-06T12:00:00', '2026-09-06', 600, 400, 5, 'Vermelho'),
			(11, 3, '2026/2026-09_Serra/2026-09-06_Rio/p.jpg', 'photo', 'h11', 1, 'e', '2026-09-06T12:00:00', '2026-09-06', 600, 400, NULL, NULL);
		UPDATE assets SET edit_id = 11 WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
}

// pairItem is a grid item or a detail with the fields of a pair.
type pairItem struct {
	ID       int64   `json:"id"`
	RawID    *int64  `json:"raw_id"`
	Edited   bool    `json:"edited"`
	Favorite bool    `json:"favorite"`
	Rating   *int    `json:"rating"`
	Label    *string `json:"label"`
}

// folderItems lists a folder's first page by id.
func folderItems(t *testing.T, c *apitest.Client, folder int) map[int64]pairItem {
	t.Helper()
	var p struct{ Assets []pairItem }
	c.Do("GET", fmt.Sprintf("/api/folders/%d/assets", folder), nil, 200, &p)
	out := map[int64]pairItem{}
	for _, a := range p.Assets {
		out[a.ID] = a
	}
	return out
}
