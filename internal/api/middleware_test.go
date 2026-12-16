package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"fotografia/internal/config"
	"fotografia/internal/storage"

	"fotografia/internal/api/apitest"
)

// fetchSite sends a request with the given Sec-Fetch-Site ("" = header absent) using c's cookies.
func fetchSite(c *apitest.Client, method, path, site string) *http.Response {
	c.App().T().Helper()
	req, _ := http.NewRequest(method, c.App().URL()+path, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	if site != "" {
		req.Header.Set("Sec-Fetch-Site", site)
	}
	res, err := c.HTTP().Do(req)
	if err != nil {
		c.App().T().Fatal(err)
	}
	_ = res.Body.Close()
	return res
}

func TestCrossSiteWritesAreRefused(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddAdmin()
	for _, site := range []string{"cross-site", "same-site", "none"} {
		res := fetchSite(ana, "DELETE", "/api/session", site)
		if res.StatusCode != 403 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
			t.Errorf("%s: status %d, content-type %q", site, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
	if res := fetchSite(ana, "GET", "/api/me", "cross-site"); res.StatusCode != 200 {
		t.Errorf("cross-site GET: status %d, want 200", res.StatusCode)
	}
	ana.Do("GET", "/api/me", nil, 200, nil)            // still signed in: the refused logouts did nothing
	for _, site := range []string{"same-origin", ""} { // absent: old browsers, curl, tests
		ana.Do("POST", "/api/session", map[string]string{"password": apitest.Password}, 200, nil)
		if res := fetchSite(ana, "DELETE", "/api/session", site); res.StatusCode != 204 {
			t.Errorf("%q: status %d, want 204", site, res.StatusCode)
		}
	}
}

func TestDevModeAllowsSameSiteWrites(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.Dev = true })
	ana := app.AddAdmin()
	if res := fetchSite(ana, "DELETE", "/api/session", "cross-site"); res.StatusCode != 403 {
		t.Errorf("cross-site in dev: status %d, want 403", res.StatusCode)
	}
	if res := fetchSite(ana, "DELETE", "/api/session", "same-site"); res.StatusCode != 204 {
		t.Errorf("same-site in dev: status %d, want 204", res.StatusCode)
	}
}

func checkCommonHeaders(t *testing.T, where string, h http.Header) {
	t.Helper()
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "same-origin",
		"X-Frame-Options":        "DENY",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s: %s = %q, want %q", where, k, got, want)
		}
	}
	csp := h.Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "connect-src 'self'"} {
		if !strings.Contains(csp, part) {
			t.Errorf("%s: CSP %q lacks %q", where, csp, part)
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddAdmin()

	res := fetchSite(ana, "GET", "/api/me", "")
	checkCommonHeaders(t, "api", res.Header)
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("api: Cache-Control %q, want no-store", got)
	}
	if got := res.Header.Get("Strict-Transport-Security"); got != "" {
		t.Errorf("HSTS without secure cookies: %q", got)
	}

	res = fetchSite(ana, "GET", "/", "")
	checkCommonHeaders(t, "spa", res.Header)
	if got := res.Header.Get("Cache-Control"); got == "no-store" {
		t.Errorf("spa: Cache-Control %q", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", app.URL()+"/api/events", nil)
	sse, err := ana.HTTP().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer sse.Body.Close() //nolint:errcheck // test cleanup
	checkCommonHeaders(t, "sse", sse.Header)
	if got := sse.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("sse: Cache-Control %q, want no-cache", got)
	}
}

func TestHSTSOnlyWithSecureCookies(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.CookieSecure = true })
	res := fetchSite(app.Anon(), "GET", "/api/me", "")
	if got := res.Header.Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Errorf("HSTS = %q", got)
	}
}

// The browser sends upload parts to the bucket, so the policy lets it connect there and nowhere else.
func TestCSPAllowsOnlyTheBucketForUploads(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) {
		c.B2 = storage.S3Config{Endpoint: "https://s3.us-east-005.backblazeb2.com", Bucket: "b", KeyID: "i", AppKey: "k"}
	})
	res := fetchSite(app.AddAdmin(), "GET", "/api/me", "")
	if got := res.Header.Get("Content-Security-Policy"); !strings.Contains(got, "connect-src 'self' https://s3.us-east-005.backblazeb2.com;") {
		t.Errorf("CSP %q does not allow the bucket", got)
	}
	plain := fetchSite(apitest.New(t).AddAdmin(), "GET", "/api/me", "")
	if got := plain.Header.Get("Content-Security-Policy"); !strings.Contains(got, "connect-src 'self';") {
		t.Errorf("CSP %q without a bucket should keep connect-src 'self'", got)
	}
}

// The URLs the browser is sent to are on the origin the CSP allows.
func TestPresignedURLsAreOnTheCSPOrigin(t *testing.T) {
	cfg := storage.S3Config{Endpoint: "https://s3.us-east-005.backblazeb2.com", Bucket: "b", KeyID: "i", AppKey: "k"}
	app := apitest.NewWith(t, func(c *config.Config) { c.B2 = cfg })
	csp := fetchSite(app.AddAdmin(), "GET", "/api/me", "").Header.Get("Content-Security-Policy")
	st, _ := storage.NewS3(cfg)
	put, _ := st.PresignPart(context.Background(), "a/b.mp4", "u", 1, 1, time.Minute)
	get, _ := st.PresignGet(context.Background(), "a/b.jpg", time.Minute, "b.jpg")
	for _, raw := range []string{put, get} {
		u, _ := url.Parse(raw)
		if want := "connect-src 'self' " + u.Scheme + "://" + u.Host + ";"; !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
}
