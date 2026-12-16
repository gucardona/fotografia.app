package api

import (
	"net/http"

	"fotografia/internal/api/httpx"
)

// settingsStatus answers what Ajustes shows: whether the bucket is configured and what the library holds.
func (s *Server) settingsStatus(w http.ResponseWriter, r *http.Request) error {
	out := struct {
		Bucket  bool `json:"bucket"`
		Folders int  `json:"folders"`
		Assets  int  `json:"assets"`
		Trashed int  `json:"trashed"`
		Uploads int  `json:"open_uploads"`
	}{Bucket: s.Cfg.B2.Bucket != ""}
	err := s.DB.QueryRowContext(r.Context(), `SELECT
	  (SELECT COUNT(*) FROM folders),
	  (SELECT COUNT(*) FROM assets WHERE deleted_at IS NULL),
	  (SELECT COUNT(*) FROM assets WHERE deleted_at IS NOT NULL),
	  (SELECT COUNT(*) FROM uploads WHERE status = 'open')`).Scan(&out.Folders, &out.Assets, &out.Trashed, &out.Uploads)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}
