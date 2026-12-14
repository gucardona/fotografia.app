package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fotografia/internal/api/apitest"
	"fotografia/internal/config"
)

func TestHousekeepingRemovesExpiredSessionsOnly(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddUser("Ana", "ana@example.com")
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
