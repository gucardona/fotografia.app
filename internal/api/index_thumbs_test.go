package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

// slowBucket is a bucket with two photos where reading the second ("z.jpg") waits for release; it counts the
// downloads of each key.
type slowBucket struct {
	url     string
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	gets    map[string]int
}

func newSlowBucket(t *testing.T) *slowBucket {
	t.Helper()
	a, err := os.ReadFile("../thumbs/testdata/photo.jpg")
	if err != nil {
		t.Fatal(err)
	}
	z, err := os.ReadFile("../thumbs/testdata/portrait.jpg")
	if err != nil {
		t.Fatal(err)
	}
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", a)
	fake.Put("2026/2026-12_Evento/z.jpg", z)
	target, _ := url.Parse(fake.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	sb := &slowBucket{release: make(chan struct{}), gets: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && strings.HasSuffix(r.URL.Path, ".jpg") {
			sb.mu.Lock()
			sb.gets[r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]]++
			sb.mu.Unlock()
			if strings.HasSuffix(r.URL.Path, "/z.jpg") && sb.getsOf("z.jpg") == 1 { // the index's read, not the thumbnail's
				select {
				case <-sb.release:
				case <-r.Context().Done():
					return
				}
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	sb.url = srv.URL
	return sb
}

// free lets the read of z.jpg go, once.
func (sb *slowBucket) free() { sb.once.Do(func() { close(sb.release) }) }

func (sb *slowBucket) getsOf(name string) int {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	return sb.gets[name]
}

func (sb *slowBucket) app(t *testing.T) (*apitest.App, *apitest.Client) {
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: sb.url, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
	app.Server().SetThumbWait(5 * time.Millisecond)
	t.Cleanup(sb.free) // runs before the app's own cleanup, which waits for the run
	return app, app.AddAdmin()
}

type thumbState struct {
	Phase      string
	ThumbsDone int `json:"thumbs_done"`
}

// until polls cond for up to 20 s.
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestThumbnailsAreMadeWhileTheIndexStillReads(t *testing.T) {
	sb := newSlowBucket(t)
	app, c := sb.app(t)
	c.Do("POST", "/api/index", nil, 202, nil)

	until(t, "the first thumbnail while reading", func() bool {
		var st thumbState
		c.Do("GET", "/api/index", nil, 200, &st)
		return st.Phase == "reading" && st.ThumbsDone > 0
	})
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE width IS NOT NULL`); n != 1 {
		t.Fatalf("%d thumbnails made while z.jpg is still being read, want 1", n)
	}

	sb.free()
	app.Server().WaitThumbs()
	if st := indexStatus(c); st.Phase != "done" {
		t.Fatalf("status = %+v", st)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE width IS NOT NULL AND thumb_failed = 0`); n != 2 {
		t.Fatalf("%d thumbnails, want 2", n)
	}
	// one read for the hash and one for the thumbnail, never two thumbnails of the same photo
	if a, z := sb.getsOf("a.jpg"), sb.getsOf("z.jpg"); a != 2 || z != 2 {
		t.Fatalf("downloads a=%d z=%d, want 2 each", a, z)
	}
}

func TestClosingTheServerStopsTheReadingAndTheThumbnailLoop(t *testing.T) {
	sb := newSlowBucket(t) // z.jpg is never released
	app, c := sb.app(t)
	c.Do("POST", "/api/index", nil, 202, nil)
	until(t, "the first thumbnail", func() bool {
		return apitest.CountRows(t, app, `SELECT COUNT(*) FROM assets WHERE width IS NOT NULL`) == 1
	})
	done := make(chan struct{})
	go func() { app.Server().WaitThumbs(); close(done) }()
	app.Server().Close(10 * time.Second)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not stop after Close")
	}
}
