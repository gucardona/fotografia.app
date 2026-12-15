// Package library mirrors the bucket into the database: it parses object keys into folders and indexes the bucket.
package library

import (
	"regexp"
	"strings"
)

// Parsed is a key split by the bucket layout <year>/<YYYY-MM>_<Event>/[<YYYY-MM-DD>_<Place>/][<Sub>/]<file>.
// Day is "xx" when unknown and empty (with Place) for an event without day folders.
type Parsed struct {
	Year, Event, Day, Place, Sub string
	Preset                       bool // under the _presets/ prefix
}

// _keyPattern captures year, event month and slug, then optionally day and place, then optionally one sub folder.
var _keyPattern = regexp.MustCompile(`^(\d{4})/\d{4}-\d{2}_([^/]+)/(?:\d{4}-\d{2}-(\d{2}|xx)_([^/]+)/)?(?:([^/]+)/)?[^/]+$`)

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
