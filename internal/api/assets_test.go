package api_test

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

// thumbApp returns an app whose bucket holds one photo, indexed, and a signed-in admin.
func thumbApp(t *testing.T) (*apitest.App, *apitest.Client) {
	t.Helper()
	jpg, err := os.ReadFile("../thumbs/testdata/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", jpg)
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	c := app.AddAdmin()
	c.Do("POST", "/api/index", nil, 200, nil)
	app.Server().WaitThumbs()
	return app, c
}

func TestIndexStartsTheThumbnails(t *testing.T) {
	app, _ := thumbApp(t)
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE width = 640`); n != 1 {
		t.Fatalf("%d assets with a thumbnail, want 1", n)
	}
}

func TestGetThumbServesAPrivatelyCachedJPEGAndRegeneratesIt(t *testing.T) {
	app, c := thumbApp(t)
	for range 2 { // the second time the file is gone and comes back
		req, _ := http.NewRequest("GET", app.URL()+"/api/assets/1/thumb/small", nil)
		res, err := c.HTTP().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || len(body) < 100 {
			t.Fatalf("status %d, type %q, %d bytes", res.StatusCode, res.Header.Get("Content-Type"), len(body))
		}
		if cc := res.Header.Get("Cache-Control"); !strings.HasPrefix(cc, "private") {
			t.Errorf("Cache-Control = %q, want private", cc)
		}
		if err := os.RemoveAll(app.Server().Cfg.ThumbDir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGetThumbAnswers404ForWhatIsNotThere(t *testing.T) {
	app, c := thumbApp(t)
	app.Server().DB.Exec(`INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag, deleted_at) VALUES (9, 1, 'x.jpg', 'photo', 'h', 1, 'e', '2026-12-01T00:00:00Z')`) //nolint:errcheck,gosec // test setup
	for _, p := range []string{"/api/assets/1000/thumb/small", "/api/assets/9/thumb/small", "/api/assets/1/thumb/huge", "/api/assets/abc/thumb/small", "/api/assets/1/thumb/small.jpg"} {
		if got := c.Status("GET", p, nil); got != 404 {
			t.Errorf("GET %s: status %d, want 404", p, got)
		}
	}
	app.Server().DB.Exec(`UPDATE assets SET thumb_failed = 1 WHERE id = 1`) //nolint:errcheck,gosec // test setup
	os.RemoveAll(app.Server().Cfg.ThumbDir)                                 //nolint:errcheck,gosec // test setup
	if got := c.Status("GET", "/api/assets/1/thumb/small", nil); got != 404 {
		t.Errorf("failed thumbnail: status %d, want 404", got)
	}
}
