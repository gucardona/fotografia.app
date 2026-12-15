package api

import (
	"net/http"

	"fotografia/internal/api/httpx"
	"fotografia/internal/library"
	"fotografia/internal/storage"
)

// index reconciles the library with the bucket and answers what changed. It waits for the whole run.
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
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}
