package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fotografia/internal/db"
)

// runCmd runs `fotografia admin <args>` with stdin against a fresh database and returns the error and the database path.
func runCmd(t *testing.T, path, stdin string, args ...string) error {
	t.Helper()
	env := map[string]string{"FOTOGRAFIA_DB_PATH": path}
	return runAdmin(context.Background(), args, strings.NewReader(stdin), func(k string) string { return env[k] })
}

func userCount(t *testing.T, path string) (n int) {
	t.Helper()
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	if err := d.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSetPasswordReadsStdinAndCreatesTheAdmin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	if err := runCmd(t, path, "uma-senha-longa\n", "set-password"); err != nil {
		t.Fatal(err)
	}
	if n := userCount(t, path); n != 1 {
		t.Fatalf("%d users, want 1", n)
	}
	if err := runCmd(t, path, "outra-senha-longa\r\n", "set-password"); err != nil {
		t.Fatal(err)
	}
	if n := userCount(t, path); n != 1 {
		t.Fatalf("%d users after the second run, want 1", n)
	}
}

func TestSetPasswordRefusesWeakOnesAndCreatesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	for _, in := range []string{"", "\n", "curta\n"} {
		err := runCmd(t, path, in, "set-password")
		if err == nil || !strings.Contains(err.Error(), "at least 12") {
			t.Errorf("stdin %q: err = %v, want a message about 12 characters", in, err)
		}
	}
	if n := userCount(t, path); n != 0 {
		t.Fatalf("%d users, want 0", n)
	}
}

func TestAdminRefusesUnknownSubcommandsAndExtraArguments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	for _, args := range [][]string{nil, {"nope"}, {"set-password", "hunter2hunter2"}} {
		if err := runCmd(t, path, "uma-senha-longa\n", args...); err == nil {
			t.Errorf("args %v accepted", args)
		}
	}
	if n := userCount(t, path); n != 0 {
		t.Fatalf("%d users, want 0", n)
	}
}

func TestSetPasswordRefusesATerminalAndTooLongInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.db")
	env := func(k string) string { return map[string]string{"FOTOGRAFIA_DB_PATH": path}[k] }
	tty, err := os.Open(os.DevNull) // a character device, like a terminal
	if err != nil {
		t.Skip("no character device to stand in for a terminal")
	}
	defer tty.Close() //nolint:errcheck // test cleanup
	if err := runAdmin(context.Background(), []string{"set-password"}, tty, env); err == nil || !strings.Contains(err.Error(), "pipe") {
		t.Errorf("terminal: err = %v, want a message telling to pipe the password", err)
	}
	if err := runCmd(t, path, strings.Repeat("a", maxPasswordInput+1), "set-password"); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("too long: err = %v, want a too long message", err)
	}
	if n := userCount(t, path); n != 0 {
		t.Fatalf("%d users, want 0", n)
	}
}
