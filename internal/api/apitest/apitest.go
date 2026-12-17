// Package apitest is the HTTP test harness shared by the tests of every area: a real server on httptest,
// a client with a cookie jar and the helpers that more than one area uses.
package apitest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	_ "time/tzdata" // the time zone database, so tests do not depend on the machine

	"golang.org/x/crypto/bcrypt"

	"fotografia/internal/api"
	"fotografia/internal/api/auth"
	"fotografia/internal/config"
	"fotografia/internal/db"
	"fotografia/internal/events"
	"fotografia/internal/testutil"
)

// Password is the admin's password in tests (the shortest the set-password command accepts).
const Password = "senha-segura"

// init lowers the bcrypt cost so logins in tests are fast.
func init() { auth.BcryptCost = bcrypt.MinCost }

// App is a running server on httptest with its own database.
type App struct {
	t   *testing.T
	srv *httptest.Server
	s   *api.Server
}

// New starts an App with the default configuration.
func New(t *testing.T) *App { return NewWith(t, nil) }

// NewWith lets a test tweak the configuration (dev mode, backup directory...) before the server starts.
func NewWith(t *testing.T, tweak func(*config.Config)) *App { return NewLogged(t, tweak, io.Discard) }

// NewLogged is NewWith with the server's log written to logs, for the tests that check what is never logged.
func NewLogged(t *testing.T, tweak func(*config.Config), logs io.Writer) *App {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("America/Sao_Paulo")
	cfg := config.Config{Location: loc, CookieSecure: false, BackupDir: filepath.Join(testutil.TempDir(t), "backups"), BackupKeep: 3, ThumbDir: filepath.Join(testutil.TempDir(t), "thumbs")}
	if tweak != nil {
		tweak(&cfg)
	}
	log := slog.New(slog.NewTextHandler(logs, nil))
	s := api.New(d, cfg, events.New(), log)
	spa := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>spa</title>")}}
	srv := httptest.NewServer(s.Routes(spa))
	t.Cleanup(func() { s.WaitThumbs(); srv.Close(); _ = d.Close() })
	return &App{t: t, srv: srv, s: s}
}

// Client is an HTTP client with its own cookie jar, signed in as the admin.
type Client struct {
	app  *App
	http *http.Client
	User struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
}

// Anon returns a client with no session.
func (a *App) Anon() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{app: a, http: &http.Client{Jar: serverClockJar{jar}}}
}

// serverClockJar keeps cookies without their expiry date. Tests freeze the server clock (Env.Now) in the past,
// so the session cookie's Expires is computed from that frozen date, while the standard jar compares it with
// the real clock and silently drops it once it is more than 30 days old. The server still checks the session
// against its own clock. Deletions (logout: an empty value or an expiry in the past) still go through.
type serverClockJar struct{ http.CookieJar }

// SetCookies stores the cookies, except a session cookie that has already expired by the real clock.
func (j serverClockJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	for _, c := range cookies {
		if c.Value != "" && c.MaxAge >= 0 {
			c.Expires = time.Time{}
		}
	}
	j.CookieJar.SetCookies(u, cookies)
}

// AddAdmin creates the admin the way the set-password command does, signs in as them and keeps the cookie.
func (a *App) AddAdmin() *Client {
	a.t.Helper()
	if err := auth.SetAdminPassword(context.Background(), a.s.DB, Password); err != nil {
		a.t.Fatal(err)
	}
	c := a.Anon()
	c.Do("POST", "/api/session", map[string]string{"password": Password}, 200, &c.User)
	return c
}

// DoRaw makes the request and returns the status without asserting it; out (if not nil) receives the JSON body.
func (c *Client) DoRaw(method, path string, body any, out any) int {
	c.app.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.app.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.app.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck,gosec // test helper, nothing to do if closing fails
	raw, _ := io.ReadAll(res.Body)
	if out != nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, out)
	}
	return res.StatusCode
}

// Do makes the request, checks the status and decodes the response into out (if not nil).
func (c *Client) Do(method, path string, body any, wantStatus int, out any) {
	c.app.t.Helper()
	var raw json.RawMessage
	status := c.DoRaw(method, path, body, &raw)
	if status != wantStatus {
		c.app.t.Fatalf("%s %s: status %d, want %d; body: %s", method, path, status, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.app.t.Fatalf("%s %s: decode: %v; body: %s", method, path, err, raw)
		}
	}
}

// Status makes a JSON request and returns only the status code.
func (c *Client) Status(method, path string, body any) int {
	c.app.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.app.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.app.t.Fatal(err)
	}
	res.Body.Close() //nolint:errcheck,gosec // test helper, nothing to do if closing fails
	return res.StatusCode
}

// Server returns the server under test; its Env field is the environment the handlers share.
func (a *App) Server() *api.Server { return a.s }

// SetNow replaces the server's clock.
func (a *App) SetNow(now func() time.Time) { a.s.Now = now }

// T returns the test the app belongs to.
func (a *App) T() *testing.T { return a.t }

// App returns the app the client talks to.
func (c *Client) App() *App { return c.app }

// OpenStream opens the user's SSE stream and delivers every line read on the channel.
// The server subscribes before sending the headers, so the stream is live once it returns.
func OpenStream(t *testing.T, c *Client) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", c.app.srv.URL+"/api/events", nil)
	res, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, content-type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	lines := make(chan string, 16)
	go func() {
		defer res.Body.Close() //nolint:errcheck,gosec // test helper, nothing to do if closing fails
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	return lines
}

// URL returns the base URL of the test server.
func (a *App) URL() string { return a.srv.URL }

// HTTP returns the client's HTTP client, with its cookie jar, for requests the helpers do not cover (streams).
func (c *Client) HTTP() *http.Client { return c.http }

// RunHousekeeping runs the housekeeping job until the condition is true and then cancels it.
func RunHousekeeping(t *testing.T, app *App, until func() bool) {
	t.Helper()
	RunHousekeepingEvery(t, app, time.Hour, until)
}

// RunHousekeepingEvery is RunHousekeeping with the interval between checks, for the tests that need several runs.
func RunHousekeepingEvery(t *testing.T, app *App, every time.Duration, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { app.s.Housekeeping(ctx, every); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for !until() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Housekeeping did not stop when the context was cancelled")
	}
}

// Backups lists the backup files the app has written.
func Backups(app *App) []string {
	files, _ := filepath.Glob(filepath.Join(app.s.Cfg.BackupDir, "fotografia-*.db"))
	return files
}

// CountRows runs a query that returns one integer, such as a COUNT, and returns it.
func CountRows(t *testing.T, app *App, query string) int {
	t.Helper()
	var n int
	if err := app.s.DB.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Index starts an index run and waits for it, thumbnails included.
func (c *Client) Index() {
	c.Do("POST", "/api/index", nil, 202, nil)
	c.app.s.WaitThumbs()
}
