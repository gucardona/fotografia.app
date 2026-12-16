package jobs_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"fotografia/internal/jobs"
	"fotografia/internal/storage"
)

const _maxAge = 24 * time.Hour

// failAbort fails the abort of one upload id.
type failAbort struct {
	storage.Store
	id string
}

func (f *failAbort) AbortMultipart(ctx context.Context, key, id string) error {
	if id == f.id {
		return errors.New("boom")
	}
	return f.Store.AbortMultipart(ctx, key, id)
}

// openUpload starts a multipart upload (the fake stamps it with the real clock) and, when rowAt is set, records its uploads row.
func openUpload(t *testing.T, s storage.Store, d *sql.DB, key string, rowAt *time.Time) string {
	t.Helper()
	id, err := s.CreateMultipart(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	if rowAt != nil {
		addRow(t, d, key, id, *rowAt)
	}
	return id
}

func addRow(t *testing.T, d *sql.DB, key, id string, at time.Time) {
	t.Helper()
	exec(t, d, `INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES (?, ?, 'n', 1, 'x', 'f', 1, ?)`,
		key, id, at.UTC().Format(_ts))
}

func status(t *testing.T, d *sql.DB, id string) string {
	t.Helper()
	var s string
	if err := d.QueryRow(`SELECT status FROM uploads WHERE upload_id = ?`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func unfinished(t *testing.T, s storage.Store) int {
	t.Helper()
	u, err := s.ListUnfinished(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return len(u)
}

func TestAbortStaleAbortsOldUploadsAndMarksTheirRow(t *testing.T) {
	_, s, d := setup(t)
	now := time.Now().Add(48 * time.Hour) // the bucket's upload is 48 h old by this clock
	id := openUpload(t, s, d, "2026/x/a.jpg", ptr(now.Add(-30*time.Hour)))
	n, err := jobs.AbortStale(context.Background(), s, d, now, _maxAge)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v, want 1 nil", n, err)
	}
	if unfinished(t, s) != 0 || status(t, d, id) != "aborted" {
		t.Fatal("the upload must be gone from the bucket and its row aborted")
	}
	if n, err := jobs.AbortStale(context.Background(), s, d, now, _maxAge); err != nil || n != 0 { // idempotent
		t.Fatalf("second run n=%d err=%v, want 0 nil", n, err)
	}
}

func TestAbortStaleKeepsYoungUploads(t *testing.T) {
	_, s, d := setup(t)
	id := openUpload(t, s, d, "2026/x/a.jpg", ptr(time.Now()))
	if n, err := jobs.AbortStale(context.Background(), s, d, time.Now().Add(time.Hour), _maxAge); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v, want 0 nil", n, err)
	}
	if unfinished(t, s) != 1 || status(t, d, id) != "open" {
		t.Fatal("a young upload must stay")
	}
}

func TestAbortStaleKeepsAnUploadWhoseRowIsYoungEvenIfTheBucketSaysOld(t *testing.T) {
	_, s, d := setup(t)
	now := time.Now().Add(48 * time.Hour)
	id := openUpload(t, s, d, "2026/x/a.jpg", ptr(now.Add(-time.Hour))) // resumed recently
	if n, _ := jobs.AbortStale(context.Background(), s, d, now, _maxAge); n != 0 {
		t.Fatalf("n=%d, want 0", n)
	}
	if unfinished(t, s) != 1 || status(t, d, id) != "open" {
		t.Fatal("a young row keeps its upload")
	}
}

func TestAbortStaleAbortsAnOldBucketUploadWithNoRow(t *testing.T) {
	_, s, d := setup(t)
	openUpload(t, s, d, "2026/x/a.jpg", nil)
	if n, err := jobs.AbortStale(context.Background(), s, d, time.Now().Add(48*time.Hour), _maxAge); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v, want 1 nil", n, err)
	}
	if unfinished(t, s) != 0 {
		t.Fatal("the orphan upload must be aborted")
	}
}

func TestAbortStaleMarksOldOpenRowsWhoseUploadIsGone(t *testing.T) {
	_, s, d := setup(t)
	now := time.Now()
	addRow(t, d, "2026/x/old.jpg", "gone-old", now.Add(-30*time.Hour))
	addRow(t, d, "2026/x/new.jpg", "gone-new", now.Add(-time.Hour))
	if n, err := jobs.AbortStale(context.Background(), s, d, now, _maxAge); err != nil || n != 0 {
		t.Fatalf("n=%d err=%v, want 0 nil (nothing was aborted in the bucket)", n, err)
	}
	if status(t, d, "gone-old") != "aborted" || status(t, d, "gone-new") != "open" {
		t.Fatal("only the old row is marked")
	}
}

func TestAbortStaleCountsAFailureAndGoesOn(t *testing.T) {
	_, s, d := setup(t)
	a := openUpload(t, s, d, "2026/x/a.jpg", nil)
	b := openUpload(t, s, d, "2026/x/b.jpg", nil)
	f := &failAbort{Store: s, id: a}
	n, err := jobs.AbortStale(context.Background(), f, d, time.Now().Add(48*time.Hour), _maxAge)
	if err == nil || n != 1 {
		t.Fatalf("n=%d err=%v, want 1 and an error", n, err)
	}
	u, _ := s.ListUnfinished(context.Background())
	if len(u) != 1 || u[0].UploadID != a {
		t.Fatalf("only %s should be left, got %v (b=%s)", a, u, b)
	}
}

func ptr(t time.Time) *time.Time { return &t }
