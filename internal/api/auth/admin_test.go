package auth_test

import (
	"context"
	"strings"
	"testing"

	"fotografia/internal/api/apitest"
	"fotografia/internal/api/auth"
)

func TestSetAdminPasswordRefusesWeakPasswords(t *testing.T) {
	app := apitest.New(t)
	for _, pw := range []string{"", "short-11-ch", "           "} {
		if err := auth.SetAdminPassword(context.Background(), app.Server().DB, pw); err == nil {
			t.Errorf("password %q accepted", pw)
		}
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM users`); n != 0 {
		t.Fatalf("%d users after refused passwords, want 0", n)
	}
}

func TestSetAdminPasswordCreatesThenUpdatesTheSameRow(t *testing.T) {
	app := apitest.New(t)
	db := app.Server().DB
	old := app.AddAdmin() // creates the row and one session
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 1 {
		t.Fatalf("%d sessions, want 1", n)
	}

	if err := auth.SetAdminPassword(context.Background(), db, "a-brand-new-password"); err != nil {
		t.Fatal(err)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatalf("%d users after the update, want 1", n)
	}
	if n := apitest.CountRows(t, app, `SELECT COUNT(*) FROM sessions`); n != 0 {
		t.Fatalf("%d sessions after the update, want 0", n)
	}
	old.Do("GET", "/api/me", nil, 401, nil)

	c := app.Anon()
	c.Do("POST", "/api/session", map[string]string{"password": apitest.Password}, 401, nil)
	c.Do("POST", "/api/session", map[string]string{"password": "a-brand-new-password"}, 200, nil)
}

func TestSetAdminPasswordKeepsMultibytePasswordsWhole(t *testing.T) {
	app := apitest.New(t)
	pw := strings.Repeat("é", 12) // 12 characters, 24 bytes
	if err := auth.SetAdminPassword(context.Background(), app.Server().DB, pw); err != nil {
		t.Fatal(err)
	}
	app.Anon().Do("POST", "/api/session", map[string]string{"password": pw}, 200, nil)
}
