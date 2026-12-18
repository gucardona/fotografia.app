package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"fotografia/internal/api/httpx"
	"fotografia/internal/storage"
	"fotografia/internal/thumbs"
)

// _pageSize is how many assets a page of a folder holds.
const _pageSize = 200

// _downloadTTL is how long the presigned download URL lives: long enough to start the download, far under 10 minutes.
const _downloadTTL = 5 * time.Minute

// store opens the bucket, or answers 503 when it is not configured.
func (s *Server) store() (storage.Store, error) {
	if s.Cfg.B2.Bucket == "" {
		return nil, &httpx.APIError{Status: 503, Code: "storage_not_configured", Message: "O armazenamento (B2) não está configurado"}
	}
	return storage.NewS3(s.Cfg.B2)
}

// assetItem is an asset as the grids list it.
type assetItem struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"` // the file name, for alt text
	Kind     string  `json:"kind"`
	TakenAt  *string `json:"taken_at"` // the camera's wall clock, no zone
	Day      *string `json:"day"`      // YYYY-MM-DD: the camera's day, else the folder's, else null; what the grids group by
	Width    *int    `json:"width"`
	Height   *int    `json:"height"`
	Favorite bool    `json:"favorite"`
	Rating   *int    `json:"rating"` // Lightroom stars, 0 to 5; null when unknown
	Label    *string `json:"label"`  // Lightroom color label as written, e.g. Vermelho; null when none
	RawID    *int64  `json:"raw_id"` // the RAW whose edit this is; null when none
	Edited   bool    `json:"edited"` // a RAW that has an edit
}

// _liveRaw matches over assets r the live RAW whose edit is a; a trashed or hidden RAW is no longer part of the pair.
const _liveRaw = `r.edit_id = a.id AND r.deleted_at IS NULL AND r.hidden = 0`

// The marks of a pair, over assets a: favorite if either member is, the stars and color label of the asset, else of its RAW.
const (
	_favorite = `(a.favorite = 1 OR EXISTS (SELECT 1 FROM assets r WHERE ` + _liveRaw + ` AND r.favorite = 1))`
	_rating   = `COALESCE(a.rating, (SELECT r.rating FROM assets r WHERE ` + _liveRaw + `))`
	_label    = `COALESCE(a.label, (SELECT r.label FROM assets r WHERE ` + _liveRaw + `))`
)

// _editLive is true over assets a when a is a RAW whose edit is live and visible: only then does the edit stand for it,
// so a stale link (the edit trashed or hidden before the links are rebuilt) never hides a photo.
const _editLive = `EXISTS (SELECT 1 FROM assets e WHERE e.id = a.edit_id AND e.deleted_at IS NULL AND e.hidden = 0)`

// _unedited is true over assets a when a is a RAW with no live edit: the "Não editadas" tab.
const _unedited = "(lower(a.key) LIKE '%.arw' AND NOT " + _editLive + ")"

// tabFilter reads ?edited= (1 Editadas, 0 Não editadas, absent Todas) into a WHERE condition.
func tabFilter(r *http.Request) (string, error) {
	switch r.URL.Query().Get("edited") {
	case "":
		return "1", nil
	case "1":
		return "NOT " + _unedited, nil
	case "0":
		return _unedited, nil
	}
	return "", httpx.ErrBadRequest("Use edited=1 ou edited=0")
}

// _tabCounts counts the rows of a listing for its tabs.
const _tabCounts = `SELECT COUNT(*) - COALESCE(SUM(` + _unedited + `), 0), COALESCE(SUM(` + _unedited + `), 0)`

// _pairHidden leaves out a RAW whose live edit is in the subtree sub, so a folder shows one tile per pair.
const _pairHidden = "a.edit_id IS NULL OR a.edit_id NOT IN (SELECT id FROM assets WHERE folder_id IN sub AND deleted_at IS NULL AND hidden = 0)"

// _itemCols are the columns scanItem reads.
const _itemCols = `a.id, a.key, a.kind, a.taken_at, a.day, a.width, a.height, ` + _favorite + `, ` + _rating + `, ` + _label +
	`, (SELECT r.id FROM assets r WHERE ` + _liveRaw + `), ` + _editLive

// scanItem reads one row of _itemCols.
func scanItem(row interface{ Scan(...any) error }) (assetItem, error) {
	var it assetItem
	var key string
	err := row.Scan(&it.ID, &key, &it.Kind, &it.TakenAt, &it.Day, &it.Width, &it.Height, &it.Favorite, &it.Rating, &it.Label, &it.RawID, &it.Edited)
	it.Name = path.Base(key)
	return it, err
}

// itemsOf reads every row of a query over _itemCols into a list that is never nil.
func itemsOf(rows *sql.Rows) ([]assetItem, error) {
	defer rows.Close() //nolint:errcheck // read-only
	items := []assetItem{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// assetPage is what the asset lists answer.
type assetPage struct {
	Assets     []assetItem `json:"assets"`
	NextCursor *string     `json:"next_cursor"`
	Counts     *tabCounts  `json:"counts,omitempty"` // first page only
}

type tabCounts struct {
	Edited   int `json:"edited"`
	Unedited int `json:"unedited"`
}

// folderAssets lists the assets of a folder and of the folders under it, by day, the camera's time within it and then
// by id, one page per call. The cursor is opaque to the client: the sort key and id of the last asset it has.
// shortcut: sorts the whole subtree on every page, fine for thousands of photos; add a (folder, taken_at, id) index or a closure table when a tree holds tens of thousands.
func (s *Server) folderAssets(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var one int
	if err := s.DB.QueryRowContext(r.Context(), `SELECT 1 FROM folders WHERE id = ?`, id).Scan(&one); err != nil {
		return err
	}
	tab, err := tabFilter(r)
	if err != nil {
		return err
	}
	afterKey, afterID := "", int64(0)
	if c := r.URL.Query().Get("cursor"); c != "" {
		i := strings.LastIndex(c, "|")
		if i < 0 {
			return httpx.ErrBadRequest("Cursor inválido")
		}
		if afterID, err = strconv.ParseInt(c[i+1:], 10, 64); err != nil {
			return httpx.ErrBadRequest("Cursor inválido")
		}
		afterKey = c[:i]
	}
	rows, err := s.DB.QueryContext(r.Context(), _subtree+` SELECT `+_itemCols+` FROM assets a WHERE a.folder_id IN sub AND `+_visible+` AND (`+_pairHidden+`) AND `+tab+
		` AND (`+_orderKey+`, a.id) > (?, ?) ORDER BY `+_orderKey+`, a.id LIMIT ?`, id, afterKey, afterID, _pageSize+1)
	if err != nil {
		return err
	}
	items, err := itemsOf(rows)
	if err != nil {
		return err
	}
	pg := assetPage{Assets: items}
	if r.URL.Query().Get("cursor") == "" {
		pg.Counts = &tabCounts{}
		if err := s.DB.QueryRowContext(r.Context(), _subtree+` `+_tabCounts+` FROM assets a WHERE a.folder_id IN sub AND `+_visible+` AND (`+_pairHidden+`)`, id).
			Scan(&pg.Counts.Edited, &pg.Counts.Unedited); err != nil {
			return err
		}
	}
	if len(items) > _pageSize {
		pg.Assets = items[:_pageSize]
		last := pg.Assets[_pageSize-1]
		key := "~"
		switch {
		case last.TakenAt != nil:
			key = *last.TakenAt
		case last.Day != nil:
			key = *last.Day + _untimed
		}
		next := key + "|" + strconv.FormatInt(last.ID, 10)
		pg.NextCursor = &next
	}
	httpx.WriteJSON(w, http.StatusOK, pg)
	return nil
}

// assetDetail is GET /api/assets/{id}: the file's data and what the camera recorded. The position is never sent, only
// whether there is one.
type assetDetail struct {
	assetItem
	FolderID    int64  `json:"folder_id"`
	FolderPath  string `json:"folder_path"`
	Mime        string `json:"mime"`
	Size        int64  `json:"size"`
	Camera      string `json:"camera"`
	Lens        string `json:"lens"`
	ISO         string `json:"iso"`
	Aperture    string `json:"aperture"`
	Shutter     string `json:"shutter"`
	FocalLength string `json:"focal_length"`
	HasLocation bool   `json:"has_location"`
}

// detailOf reads one asset that is neither trashed nor gone from the bucket; anything else is sql.ErrNoRows (a 404).
func (s *Server) detailOf(r *http.Request, id int64) (assetDetail, error) {
	var d assetDetail
	var key string
	var exif sql.NullString
	err := s.DB.QueryRowContext(r.Context(), `SELECT `+_itemCols+`, a.folder_id, f.path, a.mime, a.size, a.exif_json
		FROM assets a JOIN folders f ON f.id = a.folder_id WHERE a.id = ? AND `+_visible, id).
		Scan(&d.ID, &key, &d.Kind, &d.TakenAt, &d.Day, &d.Width, &d.Height, &d.Favorite, &d.Rating, &d.Label, &d.RawID, &d.Edited, &d.FolderID, &d.FolderPath, &d.Mime, &d.Size, &exif)
	if err != nil {
		return d, err
	}
	d.Name = path.Base(key)
	var e map[string]string
	if exif.Valid {
		_ = json.Unmarshal([]byte(exif.String), &e) // a damaged value only means no camera data
	}
	d.Camera = e["Model"]
	if e["Make"] != "" && !strings.HasPrefix(e["Model"], e["Make"]) {
		d.Camera = strings.TrimSpace(e["Make"] + " " + e["Model"])
	}
	d.Lens, d.ISO, d.Aperture, d.Shutter, d.FocalLength = e["LensModel"], e["ISO"], e["FNumber"], e["ExposureTime"], e["FocalLength"]
	d.HasLocation = e["GPSLatitude"] != "" && e["GPSLongitude"] != ""
	return d, nil
}

// asset answers the metadata of one asset.
func (s *Server) asset(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	d, err := s.detailOf(r, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, d)
	return nil
}

// setFavorite sets or clears the favorite mark, on both members of a pair, and answers the asset.
func (s *Server) setFavorite(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Favorite *bool `json:"favorite"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.Favorite == nil {
		return httpx.ErrBadRequest("Informe se a foto é favorita")
	}
	// the target must be live itself, or a trashed RAW would still mark its edit
	res, err := s.DB.ExecContext(r.Context(), `UPDATE assets SET favorite = ? WHERE (id = ? OR edit_id = ? OR id = (SELECT edit_id FROM assets WHERE id = ?))
		AND kind IN ('photo','video') AND deleted_at IS NULL AND hidden = 0
		AND EXISTS (SELECT 1 FROM assets a WHERE a.id = ? AND `+_visible+`)`, *in.Favorite, id, id, id, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	d, err := s.detailOf(r, id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, d)
	return nil
}

// download sends the browser to a short-lived presigned URL of the original, saved under the file's own name.
func (s *Server) download(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var key string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT key FROM assets WHERE id = ? AND kind IN ('photo','video') AND deleted_at IS NULL AND hidden = 0`, id).Scan(&key); err != nil {
		return err
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	u, err := store.PresignGet(r.Context(), key, _downloadTTL, path.Base(key))
	if err != nil {
		return err
	}
	http.Redirect(w, r, u, http.StatusFound)
	return nil
}

// WaitThumbs waits for the thumbnail runs the index started.
func (s *Server) WaitThumbs() { s.bg.Wait() }

// thumb serves the small or large JPEG of an asset, making it first if the file is gone. An unknown id, a trashed
// asset (unless ?trash=1, which serves only trashed ones), a bad size and an asset whose thumbnail failed are all 404.
func (s *Server) thumb(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return httpx.ErrNotFound
	}
	ensure := s.thumbs.Ensure
	if r.URL.Query().Get("trash") == "1" { // the trash screen: the same file, but only for a trashed asset
		ensure = s.thumbs.EnsureTrashed
	}
	p, err := ensure(r.Context(), id, r.PathValue("size"))
	if errors.Is(err, thumbs.ErrNoThumb) {
		return httpx.ErrNotFound
	} else if err != nil {
		return err
	}
	return serveThumb(w, r, p, "private, max-age=86400")
}

// serveThumb sends the thumbnail file at p, a path the service built from a numeric id and a fixed size name.
func serveThumb(w http.ResponseWriter, r *http.Request, p, cache string) error {
	f, err := os.Open(p) //nolint:gosec // see above
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read-only
	st, err := f.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", cache)
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}
