package thumbs

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// StripGPS opens the source with open, copies it into a private temporary directory, removes the position tags
// with exiftool (EXIF GPS, XMP GPS and the XMP location structures that carry coordinates) and hands the clean
// file to use before the directory is deleted. Nothing reaches use unless exiftool succeeded, so a failure can
// never serve the original. It holds one of the _workers slots only while it reads the source and runs exiftool:
// the slot is free again before use runs, so a visitor who reads slowly (or not at all) cannot hold the
// thumbnail workers.
func (s *Service) StripGPS(ctx context.Context, open func() (io.ReadCloser, error), use func(f *os.File, size int64) error) error {
	dir, err := os.MkdirTemp("", "fotografia-strip-") // 0700: nobody else can read the copy
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // a temporary directory
	p := filepath.Join(dir, "photo.jpg")
	if err := s.strip(ctx, open, p); err != nil {
		return err
	}
	out, err := os.Open(p) //nolint:gosec // the private file made above
	if err != nil {
		return err
	}
	defer out.Close() //nolint:errcheck // read-only
	st, err := out.Stat()
	if err != nil {
		return err
	}
	return use(out, st.Size())
}

// strip is the part of StripGPS that holds a worker slot: open, copy, exiftool.
func (s *Service) strip(ctx context.Context, open func() (io.ReadCloser, error), p string) error {
	select {
	case s.slots() <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	src, err := open() // only now: an object is not read from the bucket while it waits for a slot
	if err != nil {
		return err
	}
	defer src.Close()                                                  //nolint:errcheck // read-only
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600) //nolint:gosec // a fixed name inside the private directory
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if _, err := run(ctx, "exiftool", "-q", "-overwrite_original", "-gps:all=", "-location:all=", "-xmp:geotag=", "--", p); err != nil {
		return fmt.Errorf("strip GPS: %w", err)
	}
	return nil
}
