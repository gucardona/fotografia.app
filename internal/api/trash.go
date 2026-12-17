package api

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"fotografia/internal/api/httpx"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
)

// trashRoutes registers the trash and folder-move routes; each goes through admin.
func (s *Server) trashRoutes(mux *http.ServeMux, admin func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("DELETE /api/assets/{id}", admin(s.trashAsset))
	mux.Handle("POST /api/assets/{id}/restore", admin(s.restoreAsset))
	mux.Handle("GET /api/trash", admin(s.trash))
	mux.Handle("DELETE /api/trash/{id}", admin(s.purgeNow))
	mux.Handle("POST /api/folders/{id}/move", admin(s.moveFolder))
	mux.Handle("GET /api/move-jobs/{id}", admin(s.moveJob))
}

// trashAsset moves a photo or video to the trash: the object stays where it is. Trashing what is already trashed is a 204 too.
func (s *Server) trashAsset(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE assets SET deleted_at = ? WHERE id = ? AND kind IN ('photo','video') AND hidden = 0 AND deleted_at IS NULL`,
		s.Now().UTC().Format(httpx.TSLayout), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var one int
		if err := s.DB.QueryRowContext(r.Context(), `SELECT 1 FROM assets WHERE id = ? AND kind IN ('photo','video') AND hidden = 0 AND deleted_at IS NOT NULL`, id).Scan(&one); err != nil {
			return err // not there at all: a 404
		}
	}
	s.linkPairs(r)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// restoreAsset takes an asset out of the trash. Another live asset with the same content blocks it (409).
func (s *Server) restoreAsset(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE assets SET deleted_at = NULL WHERE id = ? AND kind IN ('photo','video') AND deleted_at IS NOT NULL`, id)
	if httpx.IsUnique(err) {
		return httpx.ErrConflict("Já existe uma foto igual na biblioteca. Exclua uma das duas para restaurar esta")
	} else if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	s.linkPairs(r)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// linkPairs relinks the RAW pairs after a delete or restore, so a trashed edit brings its RAW back at once. A failure
// only logs: the delete stands and the next index run relinks.
func (s *Server) linkPairs(r *http.Request) {
	if err := library.LinkPairs(r.Context(), s.DB); err != nil {
		slog.ErrorContext(r.Context(), "link the RAW pairs", "err", err)
	}
}

// trashItem is a trashed asset with the days left before the daily job removes it.
type trashItem struct {
	assetItem
	DaysLeft int `json:"days_left"`
}

// trash lists the trashed photos and videos, newest deletion first, a page at a time with an opaque cursor
// (the deletion time and id of the last one).
func (s *Server) trash(w http.ResponseWriter, r *http.Request) error {
	afterAt, afterID := "9", int64(math.MaxInt64) // a timestamp starts with the year, which sorts under "9"
	if c := r.URL.Query().Get("cursor"); c != "" {
		i := strings.LastIndex(c, "|")
		var err error
		if i < 0 {
			return httpx.ErrBadRequest("Cursor inválido")
		}
		if afterID, err = strconv.ParseInt(c[i+1:], 10, 64); err != nil {
			return httpx.ErrBadRequest("Cursor inválido")
		}
		afterAt = c[:i]
	}
	rows, err := s.DB.QueryContext(r.Context(), `SELECT `+_itemCols+`, a.deleted_at FROM assets a
		WHERE a.kind IN ('photo','video') AND a.hidden = 0 AND a.deleted_at IS NOT NULL AND (a.deleted_at, a.id) < (?, ?)
		ORDER BY a.deleted_at DESC, a.id DESC LIMIT ?`, afterAt, afterID, _pageSize+1)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	items, at := []trashItem{}, []string{}
	for rows.Next() {
		var it trashItem
		var key, deleted string
		if err := rows.Scan(&it.ID, &key, &it.Kind, &it.TakenAt, &it.Day, &it.Width, &it.Height, &it.Favorite, &it.Rating, &it.Label, &it.RawID, &it.Edited, &deleted); err != nil {
			return err
		}
		it.Name = key[strings.LastIndex(key, "/")+1:]
		if t, err := time.Parse(httpx.TSLayout, deleted); err == nil {
			left := t.AddDate(0, 0, jobs.TrashDays).Sub(s.Now())
			it.DaysLeft = max(0, int(math.Ceil(left.Hours()/24)))
		}
		items, at = append(items, it), append(at, deleted)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	pg := struct {
		Assets     []trashItem `json:"assets"`
		NextCursor *string     `json:"next_cursor"`
	}{Assets: items}
	if len(items) > _pageSize {
		pg.Assets = items[:_pageSize]
		next := at[_pageSize-1] + "|" + strconv.FormatInt(items[_pageSize-1].ID, 10)
		pg.NextCursor = &next
	}
	httpx.WriteJSON(w, http.StatusOK, pg)
	return nil
}

// purgeNow removes one trashed asset for good, as the daily job does after 30 days. Not in the trash: 404.
func (s *Server) purgeNow(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	if err := jobs.PurgeOne(r.Context(), store, s.DB, s.Cfg.ThumbDir, id, s.Now()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// moveFolder queues the move of a folder to another place of the layout and answers 202 with the job's id; the
// copying goes on in the background. A folder that is moving, a destination that is taken or outside the layout, and
// a second move at the same time are refused at once.
func (s *Server) moveFolder(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		NewPath string `json:"newPath"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	job, err := jobs.StartMove(r.Context(), s.DB, id, in.NewPath)
	if err == nil && s.indexing.Load() > 0 { // the job row is already the lock the index looks at; undo it
		_, _ = s.DB.ExecContext(r.Context(), `DELETE FROM move_jobs WHERE id = ?`, job)
		return httpx.ErrConflict("A biblioteca está sendo sincronizada. Tente mover a pasta quando terminar")
	}
	var ref *jobs.Refused
	switch {
	case errors.As(err, &ref) && ref.Conflict:
		return httpx.ErrConflict(ref.Msg)
	case errors.As(err, &ref):
		return httpx.ValidationError(map[string]string{"newPath": ref.Msg})
	case errors.Is(err, jobs.ErrBusy):
		return httpx.ErrConflict("Já há uma pasta sendo movida. Espere ela terminar")
	case err != nil:
		return err // an unknown folder is a 404
	}
	s.bg.Add(1)
	go func() { // outlives the request on purpose; Close cancels it and the job records itself as failed
		defer s.bg.Done()
		jobs.RunMove(s.ctx, store, s.DB, job)
	}()
	httpx.WriteJSON(w, http.StatusAccepted, map[string]int64{"job_id": job})
	return nil
}

// moveJob answers how a move is going: queued, running, done or failed with the reason.
func (s *Server) moveJob(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var j struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := s.DB.QueryRowContext(r.Context(), `SELECT id, status, error FROM move_jobs WHERE id = ?`, id).Scan(&j.ID, &j.Status, &j.Error); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, j)
	return nil
}
