package api_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
)

type trashPage struct {
	Assets []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		DaysLeft int    `json:"days_left"`
	} `json:"assets"`
	NextCursor *string `json:"next_cursor"`
}

func TestDeleteAndRestoreAnAsset(t *testing.T) {
	app, c := libApp(t, nil)
	app.SetNow(func() time.Time { return time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC) })

	c.Do("DELETE", "/api/assets/1", nil, 204, nil)
	c.Do("DELETE", "/api/assets/1", nil, 204, nil) // again: the same answer
	c.Do("DELETE", "/api/assets/99", nil, 404, nil)
	c.Do("DELETE", "/api/assets/6", nil, 404, nil) // hidden: not the gallery's to delete
	c.Do("GET", "/api/assets/1", nil, 404, nil)
	var pg page
	c.Do("GET", "/api/folders/3/assets", nil, 200, &pg)
	if len(pg.Assets) != 2 {
		t.Errorf("the folder lists %d assets after the delete, want 2", len(pg.Assets))
	}
	var tree []*node
	c.Do("GET", "/api/folders", nil, 200, &tree)
	if tree[0].Count != 3 {
		t.Errorf("the year counts %d, want 3", tree[0].Count)
	}

	var tr trashPage
	c.Do("GET", "/api/trash", nil, 200, &tr)
	if len(tr.Assets) != 2 || tr.Assets[0].ID != 1 || tr.Assets[0].DaysLeft != 30 || tr.Assets[0].Name != "b.jpg" || tr.Assets[1].ID != 5 || tr.Assets[1].DaysLeft != 21 {
		t.Fatalf("trash = %+v, want asset 1 (30 days left) and then asset 5 (21 days left, trashed on 12-01)", tr.Assets)
	}

	c.Do("POST", "/api/assets/1/restore", nil, 204, nil)
	c.Do("POST", "/api/assets/1/restore", nil, 404, nil) // no longer in the trash
	c.Do("POST", "/api/assets/2/restore", nil, 404, nil) // never was
	c.Do("GET", "/api/assets/1", nil, 200, nil)

	// another live asset with the same content blocks the restore
	if _, err := app.Server().DB.Exec(`UPDATE assets SET sha256 = 'h2' WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	var e struct {
		Error struct{ Code, Message string }
	}
	c.Do("POST", "/api/assets/5/restore", nil, 409, &e)
	if e.Error.Code != "conflict" || !strings.Contains(e.Error.Message, "igual") {
		t.Errorf("error = %+v", e.Error)
	}
}

func TestTrashPagesNewestFirstAndServesOnlyTrashedThumbs(t *testing.T) {
	app, c := libApp(t, nil)
	db := app.Server().DB
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 100 UNION ALL SELECT i + 1 FROM n WHERE i < 304)
		INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, width, height, deleted_at)
		SELECT i, 3, 'x/' || i || '.jpg', 'photo', 's' || i, 1, 'e', 6, 4, '2026-12-05T00:00:00Z' FROM n`); err != nil {
		t.Fatal(err)
	}
	var first, second trashPage
	c.Do("GET", "/api/trash", nil, 200, &first)
	if len(first.Assets) != 200 || first.NextCursor == nil || first.Assets[0].ID != 304 {
		t.Fatalf("first page: %d assets, cursor %v, first id %d", len(first.Assets), first.NextCursor, first.Assets[0].ID)
	}
	c.Do("GET", "/api/trash?cursor="+*first.NextCursor, nil, 200, &second)
	if len(second.Assets) != 6 || second.NextCursor != nil || second.Assets[5].ID != 5 { // 205 at the same time, then asset 5, the oldest
		t.Errorf("second page: %d assets, cursor %v", len(second.Assets), second.NextCursor)
	}
	c.Do("GET", "/api/trash?cursor=bad", nil, 400, nil)

	dir := filepath.Join(app.Server().Cfg.ThumbDir, "5")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.jpg"), []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.Do("GET", "/api/assets/5/thumb/small", nil, 404, nil)
	c.Do("GET", "/api/assets/5/thumb/small?trash=1", nil, 200, nil)
	c.Do("GET", "/api/assets/2/thumb/small?trash=1", nil, 404, nil) // a live asset is not served through the trash
}

func TestPurgeOneNowAndDaily(t *testing.T) {
	_, c, fake := newUploadApp(t)
	fake.Put(_day+"/a.jpg", []byte("aaa"))
	fake.Put(_day+"/b.jpg", []byte("bbb"))
	c.Index()
	var pg page
	var folders []*node
	c.Do("GET", "/api/folders", nil, 200, &folders)
	ids := []int64{}
	c.Do("GET", fmt.Sprintf("/api/folders/%d/assets", folders[0].ID), nil, 200, &pg)
	for _, a := range pg.Assets {
		ids = append(ids, a.ID)
	}
	if len(ids) != 2 {
		t.Fatalf("ids = %v", ids)
	}
	c.Do("DELETE", fmt.Sprintf("/api/trash/%d", ids[0]), nil, 404, nil) // not in the trash: not purged
	c.Do("DELETE", fmt.Sprintf("/api/assets/%d", ids[0]), nil, 204, nil)
	c.Do("DELETE", fmt.Sprintf("/api/trash/%d", ids[0]), nil, 204, nil)
	if _, ok := fake.Data(_day + "/a.jpg"); ok {
		t.Error("the object is still in the bucket after purging now")
	}
	if _, ok := fake.Data(_day + "/b.jpg"); !ok {
		t.Error("the other object was deleted")
	}

	// the daily job: the housekeeping removes what has been in the trash for more than 30 days
	app := c.App()
	if _, err := app.Server().DB.Exec(`UPDATE assets SET deleted_at = '2000-01-01T00:00:00Z' WHERE id = ?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	apitest.RunHousekeeping(t, app, func() bool { return apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets`) == 0 })
	if apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets`) != 0 {
		t.Error("the housekeeping did not purge the old trashed asset")
	}
	if apitest.CountRows(t, app, `SELECT COUNT(*) FROM purged`) != 2 {
		t.Error("both purged hashes should be remembered")
	}
}

func TestMoveFolderEndpoint(t *testing.T) {
	app, c, fake := newUploadApp(t)
	fake.Put(_day+"/a.jpg", []byte("aaa"))
	c.Index()
	var folders []*node
	c.Do("GET", "/api/folders", nil, 200, &folders)
	event := folders[0].Children[0]
	url := fmt.Sprintf("/api/folders/%d/move", event.ID)

	c.Do("POST", url, map[string]string{"newPath": "../x"}, 400, nil)
	c.Do("POST", url, map[string]string{"newPath": "2026/2026-09_Serra/2026-09-09_Dentro"}, 400, nil)
	c.Do("POST", "/api/folders/999/move", map[string]string{"newPath": "2026/2026-10_Y"}, 404, nil)

	// a move that has not finished blocks the next one and shows on the folder
	db := app.Server().DB
	if _, err := db.Exec(`INSERT INTO move_jobs (folder_id, new_path, status, created_at) VALUES (?, 'x', 'running', 't')`, event.ID); err != nil {
		t.Fatal(err)
	}
	c.Do("POST", url, map[string]string{"newPath": "2026/2026-10_Y"}, 409, nil)
	var raw []struct {
		Children []struct{ Moving bool } `json:"children"`
	}
	c.Do("GET", "/api/folders", nil, 200, &raw)
	if !raw[0].Children[0].Moving {
		t.Error("the folder under way should say moving: true")
	}
	if _, err := db.Exec(`UPDATE move_jobs SET status = 'failed', error = 'interrompido'`); err != nil {
		t.Fatal(err)
	}

	var out struct {
		JobID int64 `json:"job_id"`
	}
	c.Do("POST", url, map[string]string{"newPath": "2026/2026-09_Azul"}, 202, &out)
	var job struct{ Status, Error string }
	for i := 0; i < 100 && job.Status != "done"; i++ {
		time.Sleep(20 * time.Millisecond)
		c.Do("GET", fmt.Sprintf("/api/move-jobs/%d", out.JobID), nil, 200, &job)
	}
	if job.Status != "done" {
		t.Fatalf("job = %+v", job)
	}
	if _, ok := fake.Data("2026/2026-09_Azul/2026-09-06_Rio/01-Originals/a.jpg"); !ok {
		t.Error("the object is not at the new key")
	}
	if _, ok := fake.Data(_day + "/a.jpg"); ok {
		t.Error("the object is still at the old key")
	}
	c.Do("GET", "/api/move-jobs/9999", nil, 404, nil)
}

func TestIndexAndFolderMoveExcludeEachOther(t *testing.T) {
	app, c, fake := newUploadApp(t)
	fake.Put(_day+"/a.jpg", []byte("aaa"))
	c.Index()
	var folders []*node
	c.Do("GET", "/api/folders", nil, 200, &folders)
	url := fmt.Sprintf("/api/folders/%d/move", folders[0].Children[0].ID)

	release := app.Server().HoldIndex() // an index run in progress
	c.Do("POST", url, map[string]string{"newPath": "2026/2026-09_Azul"}, 409, nil)
	if apitest.CountRows(t, app, `SELECT COUNT(*) FROM move_jobs`) != 0 {
		t.Error("a refused move must not leave a job behind")
	}
	release()

	if _, err := app.Server().DB.Exec(`INSERT INTO move_jobs (folder_id, new_path, status, created_at) VALUES (?, 'x', 'queued', 't')`, folders[0].Children[0].ID); err != nil {
		t.Fatal(err)
	}
	var e struct{ Error struct{ Message string } }
	c.Do("POST", "/api/index", nil, 409, &e)
	if !strings.Contains(e.Error.Message, "movida") {
		t.Errorf("message = %q", e.Error.Message)
	}
	if _, err := app.Server().DB.Exec(`UPDATE move_jobs SET status = 'done'`); err != nil {
		t.Fatal(err)
	}
	c.Index()
}

func TestTrashingAnEditBringsItsRAWBackUntilItIsRestored(t *testing.T) {
	app, c := libApp(t, nil)
	seedPair(t, app)
	c.Do("DELETE", "/api/assets/11", nil, 204, nil)
	if _, ok := folderItems(t, c, 2)[10]; !ok {
		t.Error("the event does not list the RAW 10 after its edit went to the trash")
	}
	c.Do("POST", "/api/assets/11/restore", nil, 204, nil)
	ev := folderItems(t, c, 2)
	if _, edit := ev[11]; !edit {
		t.Errorf("after the restore the event lists %v, want the edit", ev)
	}
	if _, raw := ev[10]; raw {
		t.Errorf("after the restore the event lists %v, want the RAW hidden again", ev)
	}
}
