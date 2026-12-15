package api

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"fotografia/internal/api/httpx"
	"fotografia/internal/thumbs"
)

// WaitThumbs waits for the thumbnail runs the index started.
func (s *Server) WaitThumbs() { s.bg.Wait() }

// thumb serves the small or large JPEG of an asset, making it first if the file is gone. An unknown id, a trashed
// asset, a bad size and an asset whose thumbnail failed are all 404.
func (s *Server) thumb(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return httpx.ErrNotFound
	}
	p, err := s.thumbs.Ensure(r.Context(), id, r.PathValue("size"))
	if errors.Is(err, thumbs.ErrNoThumb) {
		return httpx.ErrNotFound
	} else if err != nil {
		return err
	}
	f, err := os.Open(p) //nolint:gosec // a path the service built from a numeric id and a fixed size name
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read-only
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}
