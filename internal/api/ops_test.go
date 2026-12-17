package api_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

func TestHousekeepingRemovesExpiredSessionsOnly(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddAdmin()
	if _, err := app.Server().DB.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (x'01', ?, '2000-01-01T00:00:00Z')`, ana.User.ID); err != nil {
		t.Fatal(err)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 2 {
		t.Fatalf("%d sessions before, want 2", n)
	}
	apitest.RunHousekeeping(t, app, func() bool { return apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`) == 1 })
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 1 {
		t.Fatalf("%d sessions after, want 1 (the valid one stays)", n)
	}
	ana.Do("GET", "/api/me", nil, 200, nil) // the active session keeps working
}

func TestHousekeepingMakesBackupOnlyWhenTheLastIsOld(t *testing.T) {
	app := apitest.New(t)
	if len(apitest.Backups(app)) != 0 {
		t.Fatal("there should be no backup before")
	}
	apitest.RunHousekeeping(t, app, func() bool { return len(apitest.Backups(app)) == 1 })
	if n := len(apitest.Backups(app)); n != 1 {
		t.Fatalf("%d backups, want 1", n)
	}

	// with a recent backup, running again does not create another
	settle := time.Now().Add(300 * time.Millisecond)
	apitest.RunHousekeeping(t, app, func() bool { return time.Now().After(settle) })
	if n := len(apitest.Backups(app)); n != 1 {
		t.Fatalf("%d backups after the second run, want 1", n)
	}
}

func TestHousekeepingRotatesOldBackups(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.BackupKeep = 2 })
	dir := app.Server().Cfg.BackupDir
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"fotografia-20200101-000000.db", "fotografia-20200102-000000.db"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	apitest.RunHousekeeping(t, app, func() bool {
		return len(apitest.Backups(app)) == 2 && !exists(filepath.Join(dir, "fotografia-20200101-000000.db"))
	})
	if len(apitest.Backups(app)) != 2 || exists(filepath.Join(dir, "fotografia-20200101-000000.db")) {
		t.Fatalf("expected to keep the 2 newest, have %v", apitest.Backups(app))
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// ---- CORS do modo dev ----

func TestDevCORS(t *testing.T) {
	dev := apitest.NewWith(t, func(c *config.Config) { c.Dev = true })
	prod := apitest.New(t)

	do := func(app *apitest.App, method, origin string) *http.Response {
		req, _ := http.NewRequest(method, app.URL()+"/api/me", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}

	res := do(dev, "GET", "http://localhost:5173")
	if res.Header.Get("Access-Control-Allow-Origin") != "http://localhost:5173" || res.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Errorf("dev + Vite origin: headers %v", res.Header)
	}
	if res := do(dev, "OPTIONS", "http://localhost:5173"); res.StatusCode != http.StatusNoContent {
		t.Errorf("preflight: status %d, want 204", res.StatusCode)
	}
	if res := do(dev, "GET", "https://evil.example"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("an unknown origin must not get CORS, not even in dev")
	}
	if res := do(prod, "GET", "http://localhost:5173"); res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Error("nobody gets CORS in production")
	}
}

// ---- offsite copy of the daily backup ----

const _offsite = "fotografia.app/_backups/"

// offsiteApp is an app with a bucket behind a proxy that counts the PUTs of backups and fails them while fail is set.
func offsiteApp(t *testing.T, fake *fakes3.Server, puts *atomic.Int32, fail *atomic.Bool) *apitest.App {
	t.Helper()
	target, _ := url.Parse(fake.URL)
	rp := httputil.NewSingleHostReverseProxy(target)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && strings.Contains(r.URL.Path, "/"+_offsite) {
			puts.Add(1)
			if fail.Load() {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
		}
		rp.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)
	return apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: front.URL, Bucket: "b", KeyID: "id", AppKey: "k"}
	})
}

func offsiteKeys(fake *fakes3.Server) []string {
	var keys []string
	st, _ := storage.NewS3(storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"})
	_ = st.List(context.Background(), _offsite, func(o storage.Object) error { keys = append(keys, o.Key); return nil })
	return keys
}

func TestHousekeepingCopiesTheBackupToTheBucketOnce(t *testing.T) {
	fake := fakes3.New(t, "b")
	var puts atomic.Int32
	var fail atomic.Bool
	app := offsiteApp(t, fake, &puts, &fail)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return len(offsiteKeys(fake)) == 1 })
	local := apitest.Backups(app)
	keys := offsiteKeys(fake)
	if len(local) != 1 || len(keys) != 1 || keys[0] != _offsite+filepath.Base(local[0]) {
		t.Fatalf("local %v, bucket %v: want the local backup under %s", local, keys, _offsite)
	}
	want, _ := os.ReadFile(local[0])
	if got, _ := fake.Data(keys[0]); !bytes.Equal(got, want) {
		t.Error("the copy in the bucket differs from the local backup")
	}
	settle := time.Now().Add(300 * time.Millisecond) // many checks later it is still one upload
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	if n := puts.Load(); n != 2 { // one per run of the loop: a new loop starts with nothing copied
		t.Fatalf("%d PUTs over two loops, want 2", n)
	}
}

func TestHousekeepingDoesNotUploadTwiceInTheSameLoop(t *testing.T) {
	fake := fakes3.New(t, "b")
	var puts atomic.Int32
	var fail atomic.Bool
	app := offsiteApp(t, fake, &puts, &fail)
	settle := time.Now().Add(400 * time.Millisecond)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return time.Now().After(settle) })
	if n := puts.Load(); n != 1 {
		t.Fatalf("%d PUTs, want 1", n)
	}
}

func TestHousekeepingRetriesAFailedOffsiteCopy(t *testing.T) {
	fake := fakes3.New(t, "b")
	var puts atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	app := offsiteApp(t, fake, &puts, &fail)
	go func() {
		for puts.Load() == 0 {
			time.Sleep(10 * time.Millisecond)
		}
		fail.Store(false)
	}()
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return len(offsiteKeys(fake)) == 1 })
	if len(offsiteKeys(fake)) != 1 {
		t.Fatal("the copy was not retried after the failed PUT")
	}
}

func TestHousekeepingKeepsThe30NewestOffsiteBackups(t *testing.T) {
	fake := fakes3.New(t, "b")
	for i := 0; i < 32; i++ {
		fake.Put(fmt.Sprintf("%sfotografia-2020%02d%02d-000000.db", _offsite, 1+i/28, 1+i%28), []byte("x"))
	}
	var puts atomic.Int32
	var fail atomic.Bool
	app := offsiteApp(t, fake, &puts, &fail)
	apitest.RunHousekeepingEvery(t, app, 20*time.Millisecond, func() bool { return len(offsiteKeys(fake)) == 30 })
	keys := offsiteKeys(fake)
	local := filepath.Base(apitest.Backups(app)[0])
	if len(keys) != 30 || keys[len(keys)-1] != _offsite+local {
		t.Fatalf("%d keys, last %q: want 30 with the new backup last", len(keys), keys[len(keys)-1])
	}
}

func TestHousekeepingWithoutABucketOnlyBacksUpLocally(t *testing.T) {
	app := apitest.New(t)
	apitest.RunHousekeeping(t, app, func() bool { return len(apitest.Backups(app)) == 1 })
	if len(apitest.Backups(app)) != 1 {
		t.Fatal("the local backup did not happen")
	}
}
