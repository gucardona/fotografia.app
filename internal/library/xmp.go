package library

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/xml"
	"io"
	"path"
	"strconv"
	"strings"
)

// _xmpMax is the largest sidecar the index parses; a bigger one is not read for stars and colors.
const _xmpMax = 1 << 20

// isSidecar reports whether the key is an XMP file that sits next to a photo (not a preset).
func isSidecar(key string) bool {
	return strings.EqualFold(path.Ext(key), ".xmp") && !strings.HasPrefix(key, "_presets/")
}

// parseXMP reads xmp:Rating and xmp:Label, written as attributes or as elements. A missing or invalid rating (Lightroom
// writes -1 for a rejected photo in some versions) comes back nil; a missing label "". Input over _xmpMax is not parsed.
func parseXMP(b []byte) (rating *int, label string) {
	if len(b) > _xmpMax {
		return nil, ""
	}
	set := func(name, v string) {
		switch name {
		case "Rating":
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n <= 5 {
				rating = &n
			}
		case "Label":
			label = strings.TrimSpace(v)
		}
	}
	const ns = "http://ns.adobe.com/xap/1.0/"
	dec := xml.NewDecoder(bytes.NewReader(b))
	for {
		tok, err := dec.Token()
		if err != nil { // io.EOF or garbage: what was read so far stands
			return rating, label
		}
		if el, ok := tok.(xml.StartElement); ok {
			for _, a := range el.Attr {
				if a.Name.Space == ns {
					set(a.Name.Local, a.Value)
				}
			}
			if el.Name.Space == ns && (el.Name.Local == "Rating" || el.Name.Local == "Label") {
				var v string
				if dec.DecodeElement(&v, &el) == nil {
					set(el.Name.Local, v)
				}
			}
		}
	}
}

// capWriter keeps the first _xmpMax+1 bytes written to it and accepts the rest, so a tee never fails on a big file.
type capWriter struct{ buf bytes.Buffer }

func (c *capWriter) Write(p []byte) (int, error) {
	if room := _xmpMax + 1 - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

var _ io.Writer = (*capWriter)(nil)

// LinkSidecars copies the stars and color of each live sidecar (DSC00815.xmp) to the live photo or video of the same
// folder with the same base name in any case and any extension (DSC00815.ARW). A sidecar with neither value, and a
// photo whose sidecar is gone, are left alone. Safe to run again at any time.
func LinkSidecars(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `UPDATE assets AS p SET rating = s.rating, label = s.label
		FROM assets s
		WHERE s.kind = 'other' AND lower(s.key) LIKE '%.xmp' AND s.hidden = 0 AND s.deleted_at IS NULL
		AND (s.rating IS NOT NULL OR s.label IS NOT NULL)
		AND p.folder_id = s.folder_id AND p.kind IN ('photo', 'video') AND p.hidden = 0 AND p.deleted_at IS NULL
		AND substr(lower(p.key), 1, length(s.key) - 3) = substr(lower(s.key), 1, length(s.key) - 3)
		AND instr(substr(p.key, length(s.key) - 2), '.') = 0 AND instr(substr(p.key, length(s.key) - 2), '/') = 0
		AND (p.rating IS NOT s.rating OR p.label IS NOT s.label)`)
	return err
}
