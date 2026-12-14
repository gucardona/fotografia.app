package api_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
)

// get returns the status and body of a GET to the test server.
func get(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url) //nolint:gosec // the test server's own URL
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a read-only response
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// /healthz: the deploy decides on rollback based on it.
func TestHealthz(t *testing.T) {
	app := apitest.New(t)
	status, body := get(t, app.URL()+"/healthz")
	if status != 200 || body != "ok" {
		t.Fatalf("status %d, body %q; want 200 and \"ok\"", status, body)
	}
}

func TestHealthzFailsWhenDatabaseIsGone(t *testing.T) {
	app := apitest.New(t)
	_ = app.Server().DB.Close()
	if status, _ := get(t, app.URL()+"/healthz"); status != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", status)
	}
}

func TestRequiresJSONContentType(t *testing.T) {
	app := apitest.New(t)
	res, err := http.Post(app.URL()+"/api/auth/login", "text/plain", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a read-only response
	if res.StatusCode != 415 {
		t.Fatalf("status %d, want 415", res.StatusCode)
	}
}

func TestUnknownAPIRouteIs404JSON(t *testing.T) {
	app := apitest.New(t)
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	app.Anon().Do("GET", "/api/nao-existe", nil, 404, &out)
	if out.Error.Code != "not_found" {
		t.Fatalf("error code %q, want not_found", out.Error.Code)
	}
}

func TestSPAFallback(t *testing.T) {
	app := apitest.New(t)
	for _, p := range []string{"/", "/albuns", "/qualquer/rota"} {
		status, body := get(t, app.URL()+p)
		if status != 200 || !strings.Contains(body, "<title>spa</title>") {
			t.Errorf("%s: status %d, body %q", p, status, body)
		}
	}
}
