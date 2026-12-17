package api_test

import (
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

type autoIndex struct {
	Mode    string  `json:"mode"`
	Hour    int     `json:"hour"`
	LastRun *string `json:"last_run"`
}

func TestAutoIndexDefaultsToDailyAt3(t *testing.T) {
	c := apitest.New(t).AddAdmin()
	var got autoIndex
	c.Do("GET", "/api/settings/auto-index", nil, 200, &got)
	if got.Mode != "daily" || got.Hour != 3 || got.LastRun != nil {
		t.Fatalf("got %+v, want daily at 3 and no last run", got)
	}
}

func TestAutoIndexPutValidatesAndPersists(t *testing.T) {
	c := apitest.New(t).AddAdmin()
	var out struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	c.Do("PUT", "/api/settings/auto-index", map[string]any{"mode": "weekly", "hour": 3}, 400, &out)
	if out.Error.Fields["mode"] == "" {
		t.Errorf("no field error for the mode: %+v", out)
	}
	out.Error.Fields = nil
	c.Do("PUT", "/api/settings/auto-index", map[string]any{"mode": "daily", "hour": 24}, 400, &out)
	if out.Error.Fields["hour"] == "" {
		t.Errorf("no field error for the hour: %+v", out)
	}
	var got autoIndex
	c.Do("GET", "/api/settings/auto-index", nil, 200, &got)
	if got.Mode != "daily" || got.Hour != 3 {
		t.Fatalf("a refused change was stored: %+v", got)
	}
	c.Do("PUT", "/api/settings/auto-index", map[string]any{"mode": "every6h", "hour": 22}, 200, &got)
	c.Do("GET", "/api/settings/auto-index", nil, 200, &got)
	if got.Mode != "every6h" || got.Hour != 22 {
		t.Fatalf("got %+v, want every6h at 22", got)
	}
}

func bucketApp(t *testing.T) *apitest.App {
	t.Helper()
	fake := fakes3.New(t, "b")
	return apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
}

func setNow(app *apitest.App, s string) {
	v, _ := time.Parse(time.RFC3339, s)
	app.SetNow(func() time.Time { return v })
}

const _lastQuery = `SELECT COUNT(*) FROM settings WHERE key = 'auto_index_last'`

func TestHousekeepingIndexesWhenDueAndRecordsIt(t *testing.T) {
	app := bucketApp(t)
	c := app.AddAdmin()
	setNow(app, "2026-12-17T06:00:00Z") // 03:00 in São Paulo: the default daily hour
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return apitest.CountRows(t, app, _lastQuery) == 1 })
	var got autoIndex
	c.Do("GET", "/api/settings/auto-index", nil, 200, &got)
	if got.LastRun == nil || *got.LastRun != "2026-12-17T06:00:00Z" {
		t.Fatalf("last_run = %v, want the clock's time", got.LastRun)
	}
	var p struct {
		Phase string `json:"phase"`
	}
	c.Do("GET", "/api/index", nil, 200, &p)
	if p.Phase == "idle" {
		t.Error("no run started")
	}
}

func TestHousekeepingDoesNotIndexWhenOffOrBeforeTheHour(t *testing.T) {
	app := bucketApp(t)
	c := app.AddAdmin()
	setNow(app, "2026-12-17T05:00:00Z") // 02:00 local: before the default hour
	settle := time.Now().Add(300 * time.Millisecond)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	c.Do("PUT", "/api/settings/auto-index", map[string]any{"mode": "off", "hour": 3}, 200, nil)
	setNow(app, "2026-12-17T12:00:00Z")
	settle = time.Now().Add(300 * time.Millisecond)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	var p struct {
		Phase string `json:"phase"`
	}
	c.Do("GET", "/api/index", nil, 200, &p)
	if p.Phase != "idle" || apitest.CountRows(t, app, _lastQuery) != 0 {
		t.Errorf("phase %q, last rows %d: nothing should have started", p.Phase, apitest.CountRows(t, app, _lastQuery))
	}
}

func TestHousekeepingDoesNotRecordWhenNoRunStarted(t *testing.T) {
	app := bucketApp(t)
	app.AddAdmin()
	setNow(app, "2026-12-17T06:00:00Z")
	if _, err := app.Server().DB.Exec(`INSERT INTO folders (id, path, name) VALUES (1, 'a', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Server().DB.Exec(`INSERT INTO move_jobs (folder_id, new_path, status, created_at) VALUES (1, 'b', 'running', 't')`); err != nil {
		t.Fatal(err)
	}
	settle := time.Now().Add(300 * time.Millisecond)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	if n := apitest.CountRows(t, app, _lastQuery); n != 0 {
		t.Fatal("a run blocked by a folder move was recorded as started")
	}
}

func TestHousekeepingLeavesARunInProgressAlone(t *testing.T) {
	app := bucketApp(t)
	app.AddAdmin()
	setNow(app, "2026-12-17T06:00:00Z")
	defer app.Server().HoldRun()()
	settle := time.Now().Add(300 * time.Millisecond)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	if n := apitest.CountRows(t, app, _lastQuery); n != 0 {
		t.Fatal("a second run was recorded while one was going")
	}
}
