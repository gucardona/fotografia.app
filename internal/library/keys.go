// Package library mirrors the bucket into the database: it parses object keys into folders and indexes the bucket.
package library

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"time"
)

// Parsed is a key split by the bucket layout <year>/<YYYY-MM>_<Event>/[<YYYY-MM-DD>_<Place>/][<Sub>/]<file>.
// Day is "xx" when unknown and empty (with Place) for an event without day folders.
type Parsed struct {
	Year, Event, Day, Place, Sub string
	Preset                       bool // under the _presets/ prefix
}

// _keyPattern captures year, event month and slug, then optionally day and place, then optionally sub folders (any
// depth, such as 02-Exports/1-JPG).
var _keyPattern = regexp.MustCompile(`^(\d{4})/\d{4}-\d{2}_([^/]+)/(?:\d{4}-\d{2}-(\d{2}|xx)_([^/]+)/)?(?:([^/]+(?:/[^/]+)*)/)?[^/]+$`)

// ParseKey splits key by the bucket layout and reports false for a key that does not follow it.
func ParseKey(key string) (Parsed, bool) {
	if strings.HasPrefix(key, "_presets/") && !strings.HasSuffix(key, "/") {
		return Parsed{Preset: true}, true
	}
	m := _keyPattern.FindStringSubmatch(key)
	if m == nil || !strings.HasPrefix(key[5:], m[1]+"-") {
		return Parsed{}, false
	}
	return Parsed{Year: m[1], Event: m[2], Day: m[3], Place: m[4], Sub: m[5]}, true
}

// DayOf is the day (YYYY-MM-DD) a key's day folder names, or "" when the key has none, has "xx" for it, or names a
// date that does not exist.
func DayOf(key string) string {
	p, ok := ParseKey(key)
	if !ok || p.Day == "" || p.Day == "xx" {
		return ""
	}
	d := strings.SplitN(key, "/", 3)[2][:10] // the day folder is the third segment and starts with its date
	if _, err := time.Parse(time.DateOnly, d); err != nil {
		return ""
	}
	return d
}

// BackfillDays fills assets.day where it is still empty: the date part of taken_at, else the day of the key. It
// leaves a day that is already set and a row with neither, so it can run at every start.
func BackfillDays(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT id, key, taken_at FROM assets WHERE day IS NULL`)
	if err != nil {
		return err
	}
	type fill struct {
		id  int64
		day string
	}
	var fills []fill
	for rows.Next() {
		var id int64
		var key string
		var taken sql.NullString
		if err := rows.Scan(&id, &key, &taken); err != nil {
			_ = rows.Close()
			return err
		}
		day := DayOf(key)
		if len(taken.String) >= 10 {
			day = taken.String[:10]
		}
		if day != "" {
			fills = append(fills, fill{id, day})
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	for _, f := range fills {
		if _, err := tx.ExecContext(ctx, `UPDATE assets SET day = ? WHERE id = ? AND day IS NULL`, f.day, f.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
