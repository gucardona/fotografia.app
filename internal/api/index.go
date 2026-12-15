package api

import (
	"net/http"

	"fotografia/internal/api/httpx"
	"fotografia/internal/library"
	"fotografia/internal/storage"
)

// index reconciles the library with the bucket and answers what changed. It waits for the index, not for the thumbnails, which are made in the background.
func (s *Server) index(w http.ResponseWriter, r *http.Request) error {
	if s.Cfg.B2.Bucket == "" {
		return &httpx.APIError{Status: 503, Code: "storage_not_configured", Message: "O armazenamento (B2) não está configurado"}
	}
	store, err := storage.NewS3(s.Cfg.B2)
	if err != nil {
		return err
	}
	res, err := library.Index(r.Context(), store, s.DB)
	if err != nil {
		return err
	}
	s.bg.Add(1)
	go func() { // outlives the request on purpose; the thumbnails take long; they are made while the response is already on its way
		defer s.bg.Done()
		s.thumbs.Run(s.ctx)
	}()
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}
