package api_test

import (
	"context"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/library"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

func TestPostIndexListsTheBucketIntoTheLibrary(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("a"))
	fake.Put("stray.jpg", []byte("b"))
	fake.Put("copy.jpg", []byte("b"))
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	c := app.AddAdmin()

	c.Index()
	st := indexStatus(c)
	res := st.Result
	if st.Phase != "done" || res == nil || res.Added != 2 || res.Duplicates != 1 {
		t.Fatalf("status = %+v, want done with 2 added and 1 duplicate", st)
	}
	if st.ObjectsDone != 3 || st.ObjectsTotal != 3 || st.BytesDone != 3 || st.BytesTotal != 3 {
		t.Fatalf("reading counts = %+v", st)
	}
	var n int
	if err := app.Server().DB.QueryRow(`SELECT COUNT(*) FROM assets`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d assets, %v", n, err)
	}
}

type indexState struct {
	Phase        string
	StartedAt    string `json:"started_at"`
	ObjectsDone  int    `json:"objects_done"`
	ObjectsTotal int    `json:"objects_total"`
	BytesDone    int64  `json:"bytes_done"`
	BytesTotal   int64  `json:"bytes_total"`
	Result       *library.Result
	Error        string
}

func indexStatus(c *apitest.Client) (st indexState) {
	c.Do("GET", "/api/index", nil, 200, &st)
	return st
}

func TestGetIndexIsIdleBeforeAnyRun(t *testing.T) {
	if st := indexStatus(apitest.New(t).AddAdmin()); st.Phase != "idle" {
		t.Fatalf("phase = %q", st.Phase)
	}
}

func TestIndexRunsAfterTheRequestAndCountsOnlyWhatItReads(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("aa"))
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	c := app.AddAdmin()
	c.Index()
	fake.Put("2026/2026-12_Evento/b.jpg", []byte("bbbb"))

	var st indexState
	c.Do("POST", "/api/index", nil, 202, &st) // answers at once, before the run is over
	if st.Phase == "" || st.Phase == "idle" || st.StartedAt == "" {
		t.Fatalf("answer = %+v", st)
	}
	app.Server().WaitThumbs()
	st = indexStatus(c)
	if st.Phase != "done" || st.ObjectsTotal != 1 || st.BytesTotal != 4 || st.ObjectsDone != 1 || st.Result.Added != 1 {
		t.Fatalf("status = %+v, want only the new object read", st)
	}
}

func TestPostIndexWhileARunIsActiveStartsNothing(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("a"))
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	c := app.AddAdmin()
	release := app.Server().HoldRun()
	var st indexState
	c.Do("POST", "/api/index", nil, 202, &st)
	app.Server().WaitThumbs()
	if st.Phase != "reading" || apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets`) != 0 {
		t.Fatalf("a second run started: %+v", st)
	}
	release()
	c.Index()
	if st := indexStatus(c); st.Phase != "done" || st.Result.Added != 1 {
		t.Fatalf("after the first run ended: %+v", st)
	}
}

func TestAFailedRunReportsFailedAndTheNextPostStartsAgain(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("a"))
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: "http://127.0.0.1:1", Bucket: "b", KeyID: "id", AppKey: "k"} // nothing listens
	})
	c := app.AddAdmin()
	c.Index()
	if st := indexStatus(c); st.Phase != "failed" || st.Error == "" {
		t.Fatalf("status = %+v", st)
	}
	app.Server().Cfg.B2.Endpoint = fake.URL
	c.Index()
	if st := indexStatus(c); st.Phase != "done" {
		t.Fatalf("status = %+v, want a new run", st)
	}
}

func TestPostIndexWithoutABucketIsA503WithTheErrorShape(t *testing.T) {
	c := apitest.New(t).AddAdmin()
	var body struct {
		Error struct{ Code, Message string }
	}
	if c.DoRaw("POST", "/api/index", nil, &body) != 503 || body.Error.Code != "storage_not_configured" {
		t.Fatalf("body %+v", body)
	}
}

func TestSettingsStatusCountsTheLibraryAndSaysIfTheBucketIsSet(t *testing.T) {
	type status struct {
		Bucket                   bool
		Folders, Assets, Trashed int
		OpenUploads              int `json:"open_uploads"`
	}
	var st status
	apitest.New(t).AddAdmin().Do("GET", "/api/settings/status", nil, 200, &st)
	if st != (status{}) {
		t.Fatalf("empty app: %+v", st)
	}

	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("a"))
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	c := app.AddAdmin()
	c.Index()
	c.Do("GET", "/api/settings/status", nil, 200, &st)
	if !st.Bucket || st.Folders < 1 || st.Assets != 1 || st.Trashed != 0 || st.OpenUploads != 0 {
		t.Fatalf("indexed app: %+v", st)
	}
}

func TestHousekeepingAbortsStaleUploads(t *testing.T) {
	fake := fakes3.New(t, "b")
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	st, err := storage.NewS3(app.Server().Cfg.B2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMultipart(context.Background(), "2026/x/a.jpg"); err != nil {
		t.Fatal(err)
	}
	app.SetNow(func() time.Time { return time.Now().Add(48 * time.Hour) })
	apitest.RunHousekeeping(t, app, func() bool { u, _ := st.ListUnfinished(context.Background()); return len(u) == 0 })
	if u, _ := st.ListUnfinished(context.Background()); len(u) != 0 {
		t.Fatalf("%d uploads left, want 0", len(u))
	}
}
