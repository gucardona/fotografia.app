package api

import (
	"database/sql"
	"net/http"
	"strings"
	"unicode/utf8"

	"fotografia/internal/api/httpx"
)

// _albumList is the albums with their visible photo count and cover: the first live photo added.
const _albumList = `SELECT al.id, al.name, COALESCE(c.n, 0), c.first FROM albums al
	LEFT JOIN (SELECT aa.album_id, COUNT(*) n,
		(SELECT x.asset_id FROM album_assets x JOIN assets b ON b.id = x.asset_id
		 WHERE x.album_id = aa.album_id AND b.kind IN ('photo','video') AND b.deleted_at IS NULL AND b.hidden = 0 ORDER BY x.position LIMIT 1) first
		FROM album_assets aa JOIN assets a ON a.id = aa.asset_id WHERE ` + _visible + ` GROUP BY aa.album_id) c ON c.album_id = al.id`

// albumOut is an album as the API shows it.
type albumOut struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Cover *int64 `json:"cover_asset_id"`
}

// albumRoutes registers the album routes; each goes through admin.
func (s *Server) albumRoutes(mux *http.ServeMux, admin func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("GET /api/albums", admin(s.albums))
	mux.Handle("POST /api/albums", admin(s.createAlbum))
	mux.Handle("PATCH /api/albums/{id}", admin(s.renameAlbum))
	mux.Handle("DELETE /api/albums/{id}", admin(s.deleteAlbum))
	mux.Handle("GET /api/albums/{id}/assets", admin(s.albumAssets))
	mux.Handle("POST /api/albums/{id}/assets", admin(s.addToAlbum))
	mux.Handle("DELETE /api/albums/{id}/assets/{asset}", admin(s.removeFromAlbum))
}

// albumByID reads one album the same way the list does.
func (s *Server) albumByID(r *http.Request, id int64) (albumOut, error) {
	var a albumOut
	err := s.DB.QueryRowContext(r.Context(), _albumList+` WHERE al.id = ?`, id).Scan(&a.ID, &a.Name, &a.Count, &a.Cover)
	return a, err
}

// albumName trims and checks a name from the body.
func albumName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", httpx.ValidationError(map[string]string{"name": "Dê ao álbum um nome de até 80 caracteres"})
	}
	return name, nil
}

// albums lists every album, oldest first.
func (s *Server) albums(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.DB.QueryContext(r.Context(), _albumList+` ORDER BY al.id`)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []albumOut{}
	for rows.Next() {
		var a albumOut
		if err := rows.Scan(&a.ID, &a.Name, &a.Count, &a.Cover); err != nil {
			return err
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// createAlbum makes an empty album.
func (s *Server) createAlbum(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	name, err := albumName(in.Name)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(r.Context(), `INSERT INTO albums (name) VALUES (?)`, name)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	a, err := s.albumByID(r, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, a)
	return nil
}

// renameAlbum changes an album's name.
func (s *Server) renameAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	name, err := albumName(in.Name)
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE albums SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	a, err := s.albumByID(r, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, a)
	return nil
}

// deleteAlbum removes an album and its place list; the photos stay where they are.
func (s *Server) deleteAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	// SQLite reuses ids: the links to this album are revoked in the same transaction, or they would open the next album that gets the id
	err = s.InTx(r.Context(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(r.Context(), `DELETE FROM albums WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return httpx.ErrNotFound
		}
		_, err = tx.ExecContext(r.Context(), `UPDATE shares SET revoked_at = COALESCE(revoked_at, ?) WHERE target_type = 'album' AND target_id = ?`, s.Now().UTC().Format(httpx.TSLayout), id)
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// albumAssets lists an album's visible photos in the order they were added.
func (s *Server) albumAssets(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	if _, err := s.albumByID(r, id); err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(r.Context(), `SELECT `+_itemCols+` FROM album_assets aa JOIN assets a ON a.id = aa.asset_id
		WHERE aa.album_id = ? AND `+_visible+` ORDER BY aa.position`, id)
	if err != nil {
		return err
	}
	items, err := itemsOf(rows)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, assetPage{Assets: items})
	return nil
}

// addToAlbum appends a photo to the album; adding it again changes nothing.
func (s *Server) addToAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		AssetID int64 `json:"asset_id"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	err = s.InTx(r.Context(), func(tx *sql.Tx) error {
		var one int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM albums WHERE id = ?`, id).Scan(&one); err != nil {
			return err
		}
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM assets a WHERE a.id = ? AND `+_visible, in.AssetID).Scan(&one); err != nil {
			return err
		}
		_, err := tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO album_assets (album_id, asset_id, position)
			SELECT ?, ?, COALESCE(MAX(position), 0) + 1 FROM album_assets WHERE album_id = ?`, id, in.AssetID, id)
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// removeFromAlbum takes a photo out of the album; the photo itself stays.
func (s *Server) removeFromAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	asset, err := httpx.PathID(r, "asset")
	if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(r.Context(), `DELETE FROM album_assets WHERE album_id = ? AND asset_id = ?`, id, asset); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
