package auth_test

import (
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
	c := app.AddUser("Ana", "ana@example.com")
	if c.User.ID == 0 {
		t.Fatalf("login without a user: %+v", c)
	}
	var me struct {
		User struct{ Name, Email string } `json:"user"`
	}
	c.Do("GET", "/api/me", nil, 200, &me)
	if me.User.Name != "Ana" || me.User.Email != "ana@example.com" {
		t.Fatalf("me = %+v", me)
	}

	c.Do("POST", "/api/auth/logout", nil, 204, nil)
	c.Do("GET", "/api/me", nil, 401, nil)

	c.Do("POST", "/api/auth/login", map[string]string{"email": "ANA@example.com", "password": apitest.Password}, 200, nil)
	c.Do("GET", "/api/me", nil, 200, nil)
}

func TestSessionCookieAttributes(t *testing.T) {
	app := apitest.NewWith(t, func(c *config.Config) { c.CookieSecure = true })
	app.AddUser("Ana", "ana@example.com")
	body := `{"email":"ana@example.com","password":"` + apitest.Password + `"}`
	req, _ := http.NewRequest("POST", app.URL()+"/api/auth/login", strings.NewReader(body))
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

func TestLoginWrongPassword(t *testing.T) {
	app := apitest.New(t)
	app.AddUser("Ana", "ana@example.com")
	app.Anon().Do("POST", "/api/auth/login", map[string]string{"email": "ana@example.com", "password": "errada!!"}, 401, nil)
	app.Anon().Do("POST", "/api/auth/login", map[string]string{"email": "nao@existe.com", "password": "errada!!"}, 401, nil)
}

func TestLoginRateLimit(t *testing.T) {
	app := apitest.New(t)
	app.AddUser("Ana", "ana@example.com")
	c := app.Anon()
	for i := 0; i < 9; i++ { // AddUser's own login was the first of the 10 this address may try
		c.Do("POST", "/api/auth/login", map[string]string{"email": "ana@example.com", "password": "errada!!"}, 401, nil)
	}
	c.Do("POST", "/api/auth/login", map[string]string{"email": "ana@example.com", "password": apitest.Password}, 429, nil)
}

// loginFrom tries to sign in as if from ip (the test server is on loopback, so X-Forwarded-For is trusted).
func loginFrom(t *testing.T, app *apitest.App, ip, email, password string) int {
	t.Helper()
	body := `{"email":"` + email + `","password":"` + password + `"}`
	req, _ := http.NewRequest("POST", app.URL()+"/api/auth/login", strings.NewReader(body))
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
	app.AddUser("Ana", "ana@example.com")
	for i := range 12 {
		loginFrom(t, app, "203.0.113."+strconv.Itoa(i), "ana@example.com", "errada!!")
	}
	if got := loginFrom(t, app, "198.51.100.7", "ana@example.com", apitest.Password); got != 200 {
		t.Fatalf("right password after others' failures: status %d, want 200", got)
	}
	// guessing is still limited: once an address is blocked, even the right password is refused from it
	for range 10 {
		loginFrom(t, app, "192.0.2.1", "ana@example.com", "errada!!")
	}
	if got := loginFrom(t, app, "192.0.2.1", "ana@example.com", "outra-errada"); got != 429 {
		t.Fatalf("11th failure from one address: status %d, want 429", got)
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
