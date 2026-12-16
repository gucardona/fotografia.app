package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fotografia/internal/db"
	"fotografia/internal/storage/fakes3"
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

func TestIndexListsTheBucketIntoTheDatabase(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("a"))
	fake.Put("2026/2026-12_Evento/b.jpg", []byte("a"))
	path := filepath.Join(t.TempDir(), "f.db")
	env := map[string]string{
		"FOTOGRAFIA_DB_PATH": path, "FOTOGRAFIA_B2_ENDPOINT": fake.URL, "FOTOGRAFIA_B2_BUCKET": "b",
		"FOTOGRAFIA_B2_KEY_ID": "id", "FOTOGRAFIA_B2_APP_KEY": "k",
	}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	err := runAdmin(context.Background(), []string{"index"}, strings.NewReader(""), func(k string) string { return env[k] })
	os.Stdout = stdout
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "added 1,") || !strings.Contains(string(out), "duplicates 1") {
		t.Fatalf("output %q", out)
	}
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM assets`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d assets, %v", n, err)
	}
}

func TestIndexWithoutABucketFailsClearly(t *testing.T) {
	err := runCmd(t, filepath.Join(t.TempDir(), "f.db"), "", "index")
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v", err)
	}
}

func TestIndexRetryFailedIsAcceptedAndReports(t *testing.T) {
	fake := fakes3.New(t, "b")
	fake.Put("2026/2026-12_Evento/a.jpg", []byte("not an image"))
	path := filepath.Join(t.TempDir(), "f.db")
	env := map[string]string{
		"FOTOGRAFIA_DB_PATH": path, "FOTOGRAFIA_B2_ENDPOINT": fake.URL, "FOTOGRAFIA_B2_BUCKET": "b",
		"FOTOGRAFIA_B2_KEY_ID": "id", "FOTOGRAFIA_B2_APP_KEY": "k",
	}
	for i, want := range []string{"retrying 0 failed", "retrying 1 failed"} { // the corrupt file fails on each run
		r, w, _ := os.Pipe()
		stdout := os.Stdout
		os.Stdout = w
		err := runAdmin(context.Background(), []string{"index", "--retry-failed"}, strings.NewReader(""), func(k string) string { return env[k] })
		os.Stdout = stdout
		_ = w.Close()
		out, _ := io.ReadAll(r)
		if err != nil || !strings.Contains(string(out), want) {
			t.Fatalf("run %d: err %v, output %q, want %q", i, err, out, want)
		}
	}
}

func TestIndexRefusesWhileAFolderMoves(t *testing.T) {
	fake := fakes3.New(t, "b")
	path := filepath.Join(t.TempDir(), "f.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO folders (id, name, path) VALUES (1, 'a', 'a'); INSERT INTO move_jobs (folder_id, new_path, status, created_at) VALUES (1, 'b', 'running', 't')`); err != nil {
		t.Fatal(err)
	}
	_ = d.Close()
	env := map[string]string{
		"FOTOGRAFIA_DB_PATH": path, "FOTOGRAFIA_B2_ENDPOINT": fake.URL, "FOTOGRAFIA_B2_BUCKET": "b",
		"FOTOGRAFIA_B2_KEY_ID": "id", "FOTOGRAFIA_B2_APP_KEY": "k",
	}
	err = runAdmin(context.Background(), []string{"index"}, strings.NewReader(""), func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), "folder move") {
		t.Fatalf("err = %v, want a refusal naming the move", err)
	}
}
