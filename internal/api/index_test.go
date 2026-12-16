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

	var res library.Result
	c.Do("POST", "/api/index", nil, 200, &res)
	if res.Added != 2 || res.Duplicates != 1 {
		t.Fatalf("result = %+v, want 2 added and 1 duplicate", res)
	}
	var n int
	if err := app.Server().DB.QueryRow(`SELECT COUNT(*) FROM assets`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d assets, %v", n, err)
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
	c.Do("POST", "/api/index", nil, 200, nil)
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
