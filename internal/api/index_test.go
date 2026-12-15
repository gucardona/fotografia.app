package api_test

import (
	"testing"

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
