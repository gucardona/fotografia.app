package api

import (
	"net/http"

	"fotografia/internal/api/httpx"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
)

// index reconciles the library with the bucket and answers what changed. It waits for the index, not for the thumbnails, which are made in the background.
func (s *Server) index(w http.ResponseWriter, r *http.Request) error {
	store, err := s.store()
	if err != nil {
		return err
	}
	s.indexing.Add(1) // before looking at the move jobs: a move that starts now sees this run and refuses
	defer s.indexing.Add(-1)
	if active, err := jobs.MoveActive(r.Context(), s.DB); err != nil {
		return err
	} else if active {
		return httpx.ErrConflict("Há uma pasta sendo movida. Espere ela terminar para sincronizar")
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
