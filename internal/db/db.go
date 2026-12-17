// Package db opens the SQLite database and keeps its schema current through numbered migrations.
package db

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver used by sql.Open
)

//go:embed schema.sql
var _schemaSQL string

//go:embed migrations/0002_library.sql
var _libraryMigration string

//go:embed migrations/0003_albums.sql
var _albumsMigration string

//go:embed migrations/0004_uploads.sql
var _uploadsMigration string

//go:embed migrations/0005_move_jobs.sql
var _moveJobsMigration string

//go:embed migrations/0006_shares.sql
var _sharesMigration string

//go:embed migrations/0007_settings.sql
var _settingsMigration string

//go:embed migrations/0008_asset_day.sql
var _assetDayMigration string

//go:embed migrations/0009_ratings.sql
var _ratingsMigration string

//go:embed migrations/0010_pairs.sql
var _pairsMigration string

const pragmas = "?_pragma=foreign_keys(1)" +
	"&_pragma=journal_mode(WAL)" +
	"&_pragma=busy_timeout(5000)" +
	"&_pragma=synchronous(NORMAL)" +
	"&_txlock=immediate"

// Open opens SQLite with pragmas applied on every pooled connection, and creates the schema on an empty database.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	d, err := sql.Open("sqlite", path+pragmas)
	if err != nil {
		return nil, err
	}
	if err := d.Ping(); err != nil {
		_ = d.Close()
		return nil, err
	}
	if err := applySchema(d, path); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

// baseVersion is the user_version of schema.sql, the frozen baseline. Schema changes after it are migrations.
const baseVersion = 1

// _migrations[i] takes the database from version baseVersion+i to baseVersion+i+1. Only append to it.
var _migrations = []string{_libraryMigration, _albumsMigration, _uploadsMigration, _moveJobsMigration, _sharesMigration, _settingsMigration, _assetDayMigration, _ratingsMigration, _pairsMigration}

// latestVersion is the schema version after every migration has run.
func latestVersion() int { return baseVersion + len(_migrations) }

// applySchema builds an empty database (user_version 0) from schema.sql and brings a baseline-or-later one
// up to date, one step per transaction so a failed step leaves the previous version intact. Any other
// version is refused so the server fails to start instead of running on an unknown schema.
func applySchema(d *sql.DB, path string) error {
	if err := preMigrationCopy(d, path); err != nil {
		return err
	}
	for {
		done, err := applyStep(d)
		if err != nil || done {
			return err
		}
	}
}

// applyStep runs the next pending migration in its own transaction and reports whether none was left.
func applyStep(d *sql.DB) (done bool, err error) {
	tx, err := d.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return false, err
	}
	var step string
	switch {
	case version == latestVersion():
		return true, nil
	case version == 0:
		step = _schemaSQL
	case version >= baseVersion && version < latestVersion():
		step = _migrations[version-baseVersion]
	default:
		return false, fmt.Errorf("database is at schema version %d, this binary knows versions %d to %d (or an empty database): refusing to open it",
			version, baseVersion, latestVersion())
	}
	next := version + 1
	if version == 0 {
		next = baseVersion
	}
	if _, err := tx.Exec(step); err != nil {
		return false, fmt.Errorf("migrate schema from version %d: %w", version, err)
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, next)); err != nil {
		return false, err
	}
	return false, tx.Commit()
}

// preMigrationCopy saves <path>.pre-v<from>.bak before the first pending migration of a non-empty database, so a
// deploy that rolls back to the previous binary (which refuses a newer schema) can restore it. The copy is written to
// a .tmp file and renamed, so a killed copy is never mistaken for a good one; an older copy is kept under a
// timestamped name. Failing to copy aborts the start, since migrating without a way back is worse than not starting.
func preMigrationCopy(d *sql.DB, path string) error {
	var version int
	if err := d.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version < baseVersion || version >= latestVersion() {
		return nil
	}
	dst := fmt.Sprintf("%s.pre-v%d.bak", path, version)
	if _, err := os.Stat(dst); err == nil {
		if err := os.Rename(dst, dst+"."+time.Now().UTC().Format("20060102T150405Z")); err != nil {
			return fmt.Errorf("keep the previous copy %s: %w", dst, err)
		}
	}
	tmp := dst + ".tmp"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	// VACUUM INTO takes no bound parameter for a file name in this form; the quote is doubled.
	if _, err := d.Exec(`VACUUM INTO '` + strings.ReplaceAll(tmp, "'", "''") + `'`); err != nil { //nolint:gosec // path is built by the app, quotes escaped
		return fmt.Errorf("copy database before migrating from version %d to %s: %w", version, dst, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("copy database before migrating from version %d to %s: %w", version, dst, err)
	}
	return nil
}
