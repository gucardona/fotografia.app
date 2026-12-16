package api

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

// zipEntry is one file of a ZIP: its name and what writes its bytes.
type zipEntry struct {
	name  string
	write func(ctx context.Context, w io.Writer) error
}

// writeZip streams the entries to w one after another in store mode (no compression: photos do not shrink), so
// nothing is built in memory or on disk. It stops at the first error and when ctx ends (the visitor left); the
// archive is then left without its end, which no ZIP reader accepts.
func writeZip(ctx context.Context, w io.Writer, modified time.Time, entries []zipEntry) error {
	zw := zip.NewWriter(w)
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Store, Modified: modified})
		if err != nil {
			return err
		}
		if err := e.write(ctx, fw); err != nil {
			return err
		}
	}
	return zw.Close()
}

// safeName makes a file name that is harmless in a header, a ZIP entry and a download: no separators, quotes, control
// or bidirectional and format characters, and no leading dots.
func safeName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f || strings.ContainsRune(`/\":*?<>|`, r):
			return '_'
		case r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0xfeff:
			return -1 // invisible direction and format marks: they can make "photo\u202Egpj.exe" read as another name
		}
		return r
	}, name)
	if name = strings.TrimLeft(strings.TrimSpace(name), "."); name == "" {
		return "arquivo"
	}
	return name
}

// uniqueName returns name, or "name (2).ext", "name (3).ext"... when an earlier entry has it (case-insensitive: the
// archive may be unpacked on a system that does not tell a.jpg from A.jpg).
func uniqueName(seen map[string]bool, name string) string {
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 2; seen[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s (%d)%s", base, n, ext)
	}
	seen[strings.ToLower(name)] = true
	return name
}
