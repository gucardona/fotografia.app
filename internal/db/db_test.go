package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fotografia/internal/testutil"
)

func openTemp(t *testing.T) *sql.DB {
	t.Helper()
	d, err := Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

// count runs a query that returns one integer.
func count(t *testing.T, d *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := d.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func mustExec(t *testing.T, d *sql.DB, q string) {
	t.Helper()
	if _, err := d.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestPragmasOnEveryConnection(t *testing.T) {
	d := openTemp(t)
	ctx := context.Background()
	var conns []*sql.Conn
	for i := 0; i < 3; i++ {
		c, err := d.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for i, c := range conns {
		var fk, timeout int
		if err := c.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := c.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&timeout); err != nil {
			t.Fatal(err)
		}
		if fk != 1 || timeout != 5000 {
			t.Errorf("conn %d: foreign_keys=%d busy_timeout=%d", i, fk, timeout)
		}
		_ = c.Close()
	}
}

func TestDeleteUserCascadesToSessions(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	mustExec(t, d, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (x'01', 1, '2999-01-01T00:00:00Z')`)
	mustExec(t, d, `DELETE FROM users WHERE id = 1`)
	if n := count(t, d, `SELECT COUNT(*) FROM sessions`); n != 0 {
		t.Errorf("%d sessions left after deleting the user", n)
	}
}

func TestEmailIsUniqueIgnoringCase(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO users (name, email, password_hash) VALUES ('A', 'a@x', 'h')`)
	if _, err := d.Exec(`INSERT INTO users (name, email, password_hash) VALUES ('B', 'A@X', 'h')`); err == nil {
		t.Fatal("the same e-mail in another case should violate the unique constraint")
	}
}

func TestOpenFailsWhenParentIsAFile(t *testing.T) {
	file := filepath.Join(testutil.TempDir(t), "arquivo")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(filepath.Join(file, "sub", "g.db")); err == nil {
		t.Fatal("should fail when the parent directory is a file")
	}
}

func TestOpenFailsOnACorruptFile(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	if err := os.WriteFile(path, []byte("this is not a sqlite database, it is just text garbage with more than a hundred bytes to get past the header..........."), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("a corrupt file should fail on open")
	}
}

func TestOpenCreatesTheBaseline(t *testing.T) {
	d := openTemp(t)
	rows, err := d.Query(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close() //nolint:errcheck // test cleanup
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	if got := strings.Join(tables, ","); got != "album_assets,albums,assets,folders,move_jobs,purged,sessions,settings,shares,skipped,uploads,users" {
		t.Errorf("tables = %s, want album_assets,albums,assets,folders,move_jobs,purged,sessions,settings,shares,skipped,uploads,users", got)
	}
	if v := count(t, d, `PRAGMA user_version`); v != 10 || v != latestVersion() {
		t.Errorf("user_version = %d, want 10 (the baseline plus the library, albums, uploads, move_jobs, shares, settings, asset day, ratings and pairs migrations)", v)
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = d.Close()
	d, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	if n := count(t, d, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatalf("users = %d after reopen, want 1", n)
	}
}

func TestOpenRefusesUnknownVersions(t *testing.T) {
	for _, v := range []int{11, 12} { // newer than this binary knows
		path := filepath.Join(testutil.TempDir(t), "t.db")
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, raw, fmt.Sprintf(`PRAGMA user_version = %d`, v))
		_ = raw.Close()
		if _, err := Open(path); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("schema version %d", v)) {
			t.Fatalf("v%d: want a schema version error, got %v", v, err)
		}
	}
}

// withMigrations swaps the migration list for the test.
func withMigrations(t *testing.T, m ...string) {
	t.Helper()
	old := _migrations
	_migrations = m
	t.Cleanup(func() { _migrations = old })
}

func TestMigrationUpgradesInPlaceAndKeepsACopy(t *testing.T) {
	withMigrations(t) // start from the version 1 baseline
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = d.Close()

	withMigrations(t, `ALTER TABLE users ADD COLUMN note TEXT`)
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	v := count(t, d, `PRAGMA user_version`)
	n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'note'`)
	if v != 2 || n != 1 {
		t.Errorf("version %d, note column %d; want 2 and 1", v, n)
	}
	if _, err := os.Stat(path + ".pre-v1.bak"); err != nil {
		t.Errorf("no pre-migration copy: %v", err)
	}
}

func TestFailedMigrationKeepsTheVersion(t *testing.T) {
	withMigrations(t) // start from the version 1 baseline
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = d.Close()

	withMigrations(t, `ALTER TABLE users ADD COLUMN ok TEXT; SELECT * FROM nao_existe`)
	if _, err := Open(path); err == nil {
		t.Fatal("a failing migration should stop the start")
	}
	_migrations = nil
	d, err = Open(path)
	if err != nil {
		t.Fatalf("the database should still be at version 1: %v", err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name = 'ok'`); n != 0 {
		t.Error("a failed migration left a half-applied column")
	}
}

func TestLibraryMigrationKeepsDataAndLimitsLiveHashes(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	withMigrations(t) // a database created by the first release: version 1
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO users (id, name, email, password_hash) VALUES (1, 'A', 'a@x', 'h')`)
	_ = d.Close()

	_migrations = []string{_libraryMigration}
	d, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close() //nolint:errcheck // test cleanup
	if n := count(t, d, `SELECT COUNT(*) FROM users`); n != 1 {
		t.Fatalf("users = %d after the migration, want 1", n)
	}
	if _, err := os.Stat(path + ".pre-v1.bak"); err != nil {
		t.Errorf("no pre-migration copy: %v", err)
	}
	mustExec(t, d, `INSERT INTO folders (id, name, path) VALUES (1, 'f', 'f')`)
	ins := func(key string, deleted string) error {
		_, err := d.Exec(`INSERT INTO assets (folder_id, key, kind, sha256, size, etag, deleted_at) VALUES (1, ?, 'photo', 'abc', 1, 'e', NULLIF(?, ''))`, key, deleted)
		return err
	}
	if err := ins("a", ""); err != nil {
		t.Fatal(err)
	}
	if err := ins("b", ""); err == nil {
		t.Error("two live assets with the same sha256 were accepted")
	}
	if err := ins("c", "2026-01-01T00:00:00Z"); err != nil {
		t.Errorf("a trashed twin should be allowed: %v", err)
	}
}

// The rollback the 0003 header documents works on a migrated database and leaves the version 2 tables.
func TestAlbumsMigrationRollback(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO albums (id, name) VALUES (1, 'A')`)
	if n := count(t, d, `SELECT COUNT(*) FROM pragma_table_info('albums') WHERE name = 'cover_asset_id'`); n != 0 {
		t.Error("an album's cover is its first live photo, not a column")
	}
	mustExec(t, d, `DROP TABLE album_assets; DROP TABLE albums; PRAGMA user_version = 2;`)
	if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'album%'`); n != 0 {
		t.Errorf("%d album objects left after the rollback", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM assets`); n != 0 || count(t, d, `PRAGMA user_version`) != 2 {
		t.Error("the rollback should leave the library tables and version 2")
	}
}

// The rollback the 0004 header documents works on a migrated database and leaves the version 3 tables.
func TestUploadsMigrationRollback(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES ('a/b.jpg', 'u', 'b.jpg', 1, 's', 'a', 10, 't')`)
	if _, err := d.Exec(`INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES ('a/b.jpg', 'v', 'b.jpg', 1, 's', 'a', 10, 't')`); err == nil {
		t.Error("two open uploads for one key were accepted")
	}
	if _, err := d.Exec(`INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES ('A/B.JPG', 'v', 'B.JPG', 1, 's', 'A', 10, 't')`); err == nil {
		t.Error("an open upload whose key differs only in case was accepted")
	}
	mustExec(t, d, `UPDATE uploads SET status = 'aborted'`)
	mustExec(t, d, `INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES ('a/b.jpg', 'v', 'b.jpg', 1, 's', 'a', 10, 't')`)
	mustExec(t, d, `DROP TABLE uploads; PRAGMA user_version = 3;`)
	if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'uploads%'`); n != 0 {
		t.Errorf("%d upload objects left after the rollback", n)
	}
	if count(t, d, `PRAGMA user_version`) != 3 || count(t, d, `SELECT COUNT(*) FROM albums`) != 0 {
		t.Error("the rollback should leave version 3 and the albums table")
	}
}

// Only one move job can be unfinished, and the rollback the 0005 header documents leaves the version 4 tables.
func TestMoveJobsMigrationRollback(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO folders (id, name, path) VALUES (1, 'a', 'a')`)
	mustExec(t, d, `INSERT INTO move_jobs (folder_id, new_path, created_at) VALUES (1, 'b', 't')`)
	if _, err := d.Exec(`INSERT INTO move_jobs (folder_id, new_path, status, created_at) VALUES (1, 'c', 'running', 't')`); err == nil {
		t.Error("two unfinished move jobs were accepted")
	}
	mustExec(t, d, `UPDATE move_jobs SET status = 'done'`)
	mustExec(t, d, `INSERT INTO move_jobs (folder_id, new_path, created_at) VALUES (1, 'c', 't')`)
	mustExec(t, d, `DROP TABLE move_jobs; PRAGMA user_version = 4;`)
	if n := count(t, d, `SELECT COUNT(*) FROM sqlite_master WHERE name LIKE 'move_jobs%'`); n != 0 {
		t.Errorf("%d move_jobs objects left after the rollback", n)
	}
	if count(t, d, `PRAGMA user_version`) != 4 || count(t, d, `SELECT COUNT(*) FROM uploads`) != 0 {
		t.Error("the rollback should leave version 4 and the uploads table")
	}
}

// A link keeps only the hash of its token (unique), refuses an unknown target type or download mode, and the rollback
// the 0006 header documents leaves the version 5 tables.
func TestSharesMigrationRollback(t *testing.T) {
	d := openTemp(t)
	const ins = `INSERT INTO shares (token_hash, target_type, target_id, can_download, created_at) VALUES (?, ?, 1, ?, 't')`
	if _, err := d.Exec(ins, []byte("h1"), "folder", "none"); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]any{"duplicate hash": {[]byte("h1"), "album", "none"}, "target type": {[]byte("h2"), "trash", "none"}, "download mode": {[]byte("h3"), "asset", "raw"}} {
		if _, err := d.Exec(ins, args...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	mustExec(t, d, `DROP TABLE shares; PRAGMA user_version = 5;`)
	if count(t, d, `PRAGMA user_version`) != 5 || count(t, d, `SELECT COUNT(*) FROM move_jobs`) != 0 {
		t.Error("the rollback should leave version 5 and the move_jobs table")
	}
}

// A setting is one row per key, and the rollback the 0007 header documents leaves the version 6 tables.
func TestSettingsMigrationRollback(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO settings (key, value) VALUES ('auto_index', 'off')`)
	if _, err := d.Exec(`INSERT INTO settings (key, value) VALUES ('auto_index', 'daily')`); err == nil {
		t.Error("a duplicate key was accepted")
	}
	mustExec(t, d, `DROP TABLE settings; PRAGMA user_version = 6;`)
	if count(t, d, `PRAGMA user_version`) != 6 || count(t, d, `SELECT COUNT(*) FROM shares`) != 0 {
		t.Error("the rollback should leave version 6 and the shares table")
	}
}

// The 0008 migration adds the day column to existing rows as NULL (the server fills it at start), and the rollback its
// header documents leaves the version 7 tables.
func TestAssetDayMigration(t *testing.T) {
	d := openTemp(t)
	mustExec(t, d, `INSERT INTO folders (id, name, path) VALUES (1, 'x', 'x')`)
	mustExec(t, d, `INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES (1, 1, 'k', 'photo', 'h', 1, 'e')`)
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE day IS NULL`) != 1 {
		t.Error("a row without a day should read NULL")
	}
	mustExec(t, d, `DROP INDEX assets_day; ALTER TABLE assets DROP COLUMN day; PRAGMA user_version = 7;`)
	if count(t, d, `PRAGMA user_version`) != 7 || count(t, d, `SELECT COUNT(*) FROM settings`) != 0 {
		t.Error("the rollback should leave version 7 and the settings table")
	}
}

// The 0009 migration re-kinds the sidecars the index used to call presets, leaves the real presets, and the rollback
// its header documents leaves the version 8 tables.
func TestRatingsMigrationReKindsSidecarsAndRollsBack(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `INSERT INTO folders (id, name, path) VALUES (1, 'x', 'x')`)
	mustExec(t, d, `INSERT INTO assets (id, folder_id, key, kind, sha256, size, etag) VALUES
		(1, 1, '2026/2026-09_Serra/DSC1.xmp', 'preset', 'h1', 1, 'e'), (2, 1, '_presets/a_b.xmp', 'preset', 'h2', 1, 'e')`)
	mustExec(t, d, `DROP INDEX assets_edit_id; ALTER TABLE assets DROP COLUMN edit_id; ALTER TABLE assets DROP COLUMN rating; ALTER TABLE assets DROP COLUMN label; PRAGMA user_version = 8;`) // the rollback the header documents
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if d, err = Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE kind = 'other' AND id = 1`) != 1 || count(t, d, `SELECT COUNT(*) FROM assets WHERE kind = 'preset' AND id = 2`) != 1 {
		t.Error("the sidecar should become other and the _presets/ file stay a preset")
	}
	if count(t, d, `SELECT COUNT(*) FROM assets WHERE rating IS NULL AND label IS NULL`) != 2 {
		t.Error("rating and label start NULL")
	}
}

// The rollback the 0010 header documents leaves the version 9 tables, and the migration runs again over it.
func TestPairsMigrationRollsBack(t *testing.T) {
	path := filepath.Join(testutil.TempDir(t), "t.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, d, `DROP INDEX assets_edit_id; ALTER TABLE assets DROP COLUMN edit_id; PRAGMA user_version = 9;`)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if d, err = Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if count(t, d, `SELECT COUNT(*) FROM pragma_table_info('assets') WHERE name = 'edit_id'`) != 1 {
		t.Error("the migration should add edit_id again")
	}
}
