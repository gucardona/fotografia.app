package auth_test

import (
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/api/auth"
	"fotografia/internal/config"
)

func TestAuthFlow(t *testing.T) {
	app := apitest.New(t)
	c := app.AddAdmin()
	if c.User.ID == 0 {
		t.Fatalf("login without a user: %+v", c)
	}
	var me struct {
		User struct{ Name string } `json:"user"`
	}
	c.Do("GET", "/api/me", nil, 200, &me)
	if me.User.Name != "Admin" {
		t.Fatalf("me = %+v", me)
	}

	c.Do("DELETE", "/api/session", nil, 204, nil)
	c.Do("GET", "/api/me", nil, 401, nil)

	c.Do("POST", "/api/session", map[string]string{"password": apitest.Password}, 200, nil)
	c.Do("GET", "/api/me", nil, 200, nil)
}

func TestSessionCookieAttributes(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.CookieSecure = true })
	app.AddAdmin()
	body := `{"password":"` + apitest.Password + `"}`
	req, _ := http.NewRequest("POST", app.URL()+"/api/session", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // test cleanup
	cookies := res.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("%d cookies, want 1", len(cookies))
	}
	if c := cookies[0]; c.Name != "fotografia_session" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie %+v: want httpOnly, Secure, SameSite=Lax", c)
	}
}

// wrongLogin posts a wrong password and returns the status and the error body.
func wrongLogin(app *apitest.App) (int, struct {
	Error struct{ Code, Message string }
}) {
	var out struct {
		Error struct{ Code, Message string }
	}
	status := app.Anon().DoRaw("POST", "/api/session", map[string]string{"password": "errada-errada"}, &out) //nolint:gosec // a deliberately wrong test password
	return status, out
}

func TestLoginWrongPassword(t *testing.T) {
	app := apitest.New(t)
	app.AddAdmin()
	status, out := wrongLogin(app)
	if status != 401 || out.Error.Code != "unauthenticated" || out.Error.Message != "Senha incorreta" {
		t.Fatalf("status %d, error %+v; want 401, unauthenticated, Senha incorreta", status, out.Error)
	}
}

func TestWrongPasswordDoesNotRevealWhetherAnAdminExists(t *testing.T) {
	withAdmin, none := apitest.New(t), apitest.New(t)
	withAdmin.AddAdmin()
	s1, o1 := wrongLogin(withAdmin)
	s2, o2 := wrongLogin(none)
	if s1 != s2 || o1 != o2 {
		t.Fatalf("with an admin: %d %+v; without: %d %+v", s1, o1, s2, o2)
	}
}

// The rule: every attempt from an address, successful ones included, uses one of its 10 slots per 15 minutes.
func TestLoginRateLimit(t *testing.T) {
	app := apitest.New(t)
	app.AddAdmin()
	c := app.Anon()
	for i := 0; i < 9; i++ { // AddAdmin's own login was the first of the 10 this address may try
		c.Do("POST", "/api/session", map[string]string{"password": "errada-errada"}, 401, nil) //nolint:gosec // a deliberately wrong test password
	}
	c.Do("POST", "/api/session", map[string]string{"password": apitest.Password}, 429, nil)
}

// loginFrom tries to sign in as if from ip (the test server is on loopback, so X-Forwarded-For is trusted).
func loginFrom(t *testing.T, app *apitest.App, ip, password string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", app.URL()+"/api/session", strings.NewReader(`{"password":"`+password+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-For", ip)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestFailedLoginsCannotLockOutTheRightPassword(t *testing.T) {
	app := apitest.New(t)
	app.AddAdmin()
	for i := range 12 {
		loginFrom(t, app, "203.0.113."+strconv.Itoa(i), "errada-errada")
	}
	if got := loginFrom(t, app, "198.51.100.7", apitest.Password); got != 200 {
		t.Fatalf("right password after others' failures: status %d, want 200", got)
	}
	// guessing is still limited: once an address is blocked, even the right password is refused from it
	for range 10 {
		loginFrom(t, app, "192.0.2.1", "errada-errada")
	}
	if got := loginFrom(t, app, "192.0.2.1", "outra-errada"); got != 429 {
		t.Fatalf("11th failure from one address: status %d, want 429", got)
	}
}

// Failures from many addresses share one account-wide limit that answers 429 on a failed attempt only.
func TestAccountWideFailureLimitNeverRefusesTheRightPassword(t *testing.T) {
	app := apitest.New(t)
	app.AddAdmin() // its login used one slot of 127.0.0.1 and no failure slot
	for i := range 10 {
		if got := loginFrom(t, app, "203.0.113."+strconv.Itoa(i), "errada-errada"); got != 401 {
			t.Fatalf("failure %d: status %d, want 401", i+1, got)
		}
	}
	if got := loginFrom(t, app, "203.0.113.100", "errada-errada"); got != 429 {
		t.Fatalf("11th failure from a new address: status %d, want 429", got)
	}
	if got := loginFrom(t, app, "203.0.113.101", apitest.Password); got != 200 {
		t.Fatalf("right password while failures are limited: status %d, want 200", got)
	}
}

func TestRoutesNeedTheSessionExceptLogin(t *testing.T) {
	app := apitest.New(t)
	app.AddAdmin()
	anon := app.Anon()
	for _, r := range [][2]string{{"GET", "/api/me"}, {"DELETE", "/api/session"}, {"GET", "/api/events"}, {"POST", "/api/index"}, {"GET", "/api/settings/status"}, {"GET", "/api/settings/auto-index"}, {"PUT", "/api/settings/auto-index"}, {"GET", "/api/assets/1/thumb/small"},
		{"GET", "/api/folders"}, {"GET", "/api/folders/1/assets"}, {"PATCH", "/api/folders/1"}, {"GET", "/api/assets/1"}, {"PATCH", "/api/assets/1"}, {"GET", "/api/assets/1/download"},
		{"GET", "/api/albums"}, {"POST", "/api/albums"}, {"PATCH", "/api/albums/1"}, {"DELETE", "/api/albums/1"},
		{"GET", "/api/albums/1/assets"}, {"POST", "/api/albums/1/assets"}, {"DELETE", "/api/albums/1/assets/1"},
		{"GET", "/api/uploads"}, {"POST", "/api/uploads"}, {"POST", "/api/uploads/1/complete"}, {"DELETE", "/api/uploads/1"},
		{"POST", "/api/shares"}, {"GET", "/api/shares"}, {"DELETE", "/api/shares/1"},
		{"DELETE", "/api/assets/1"}, {"POST", "/api/assets/1/restore"}, {"GET", "/api/trash"}, {"DELETE", "/api/trash/1"}, {"POST", "/api/folders/1/move"}, {"GET", "/api/move-jobs/1"}} {
		if got := anon.Status(r[0], r[1], nil); got != 401 {
			t.Errorf("%s %s without a session: status %d, want 401", r[0], r[1], got)
		}
	}
	if got := anon.Status("POST", "/api/session", map[string]string{"password": "errada-errada"}); got != 401 { //nolint:gosec // a deliberately wrong test password
		t.Errorf("login with a wrong password: status %d, want 401 (reachable without a session)", got)
	}
}

func TestThereIsNoSignUp(t *testing.T) {
	app := apitest.New(t)
	c := app.AddAdmin()
	for _, path := range []string{"/api/signup", "/api/sign-up", "/api/users", "/api/invites", "/api/auth/login", "/api/auth/signup"} {
		if got := c.Status("POST", path, map[string]string{"password": apitest.Password}); got != 404 {
			t.Errorf("POST %s: status %d, want 404", path, got)
		}
	}
}

// A session that belongs to a user row other than the admin never passes.
func TestOnlyTheAdminRowPassesRequireAdmin(t *testing.T) {
	app := apitest.New(t)
	db := app.Server().DB
	if _, err := db.Exec(`INSERT INTO users (id, name, email, password_hash) VALUES (7, 'Outro', 'outro', 'h')`); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("token-of-another-row"))
	if _, err := db.Exec(`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, 7, '2099-01-01T00:00:00Z')`, sum[:]); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("GET", app.URL()+"/api/me", nil)
	req.AddCookie(&http.Cookie{Name: "fotografia_session", Value: "token-of-another-row"}) //nolint:gosec // test request, flags do not matter
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("status %d, want 401", res.StatusCode)
	}
}

func TestClientIP(t *testing.T) {
	req := func(remote, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	tests := []struct{ name, remote, xff, want string }{
		{"direct, no proxy", "203.0.113.9:5555", "", "203.0.113.9"},
		{"a trusted local proxy uses XFF", "127.0.0.1:4000", "198.51.100.7, 10.0.0.1", "198.51.100.7"},
		{"XFF forged by an external client is ignored", "203.0.113.9:5555", "1.2.3.4", "203.0.113.9"},
		{"IPv6 loopback is trusted too", "[::1]:4000", "198.51.100.7", "198.51.100.7"},
		{"loopback without XFF", "127.0.0.1:4000", "", "127.0.0.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := auth.ClientIP(req(tc.remote, tc.xff)); got != tc.want {
				t.Errorf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}
