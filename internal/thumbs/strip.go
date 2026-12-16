package thumbs

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// StripGPS copies src into a private temporary directory, removes every GPS tag with exiftool (EXIF and XMP) and
// hands the clean file to use before the directory is deleted. Nothing reaches use unless exiftool succeeded, so a
// failure can never serve the original. It takes one of the _workers slots, like a thumbnail does.
func (s *Service) StripGPS(ctx context.Context, src io.Reader, use func(f *os.File, size int64) error) error {
	select {
	case s.slots() <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	dir, err := os.MkdirTemp("", "fotografia-strip-") // 0700: nobody else can read the copy
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // a temporary directory
	p := filepath.Join(dir, "photo.jpg")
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
	if _, err := run(ctx, "exiftool", "-q", "-overwrite_original", "-gps:all=", "-xmp:geotag=", "--", p); err != nil {
		return fmt.Errorf("strip GPS: %w", err)
	}
	out, err := os.Open(p) //nolint:gosec // the same private file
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
