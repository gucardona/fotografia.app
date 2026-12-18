package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"fotografia/internal/api/httpx"
)

// _exifMake and _exifModel read the camera's make and model out of exif_json (” when missing).
const (
	_exifMake  = `COALESCE(json_extract(a.exif_json, '$.Make'), '')`
	_exifModel = `COALESCE(json_extract(a.exif_json, '$.Model'), '')`
	// _camera is the name detailOf shows: the model, with the make in front unless the model already starts with it.
	_camera = `CASE WHEN ` + _exifMake + ` = '' OR substr(` + _exifModel + `, 1, length(` + _exifMake + `)) = ` + _exifMake +
		` THEN ` + _exifModel + ` ELSE trim(` + _exifMake + ` || ' ' || ` + _exifModel + `) END`
	_lens = `COALESCE(json_extract(a.exif_json, '$.LensModel'), '')`
)

// _dayKey is the sort key of the timeline: the day, ” when there is none (the end of a newest-first list).
const _dayKey = `COALESCE(a.day, '')`

// allAssets is GET /api/assets: every visible photo and video in one timeline, newest day first and then newest id,
// one page per call, filtered by from/to (inclusive days), camera, lens, label, kind, favorite and rating_min (stars). The cursor is "day|id" of the
// last asset of the previous page.
// shortcut: the filters scan the rows the day index yields, fine for thousands of photos; index the EXIF fields when the library holds tens of thousands.
func (s *Server) allAssets(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	bad := httpx.FieldErrors{}
	where, args := []string{_visible, "NOT " + _editLive}, []any{} // a paired RAW shows as its edit
	for _, f := range []struct{ name, op string }{{"from", ">="}, {"to", "<="}} {
		if v := q.Get(f.name); v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				bad.Add(f.name, "Use uma data no formato AAAA-MM-DD")
				continue
			}
			where, args = append(where, "a.day "+f.op+" ?"), append(args, v)
		}
	}
	if q.Get("from") != "" && q.Get("to") != "" && q.Get("from") > q.Get("to") && bad["from"] == "" && bad["to"] == "" {
		bad.Add("to", "A data final precisa ser depois da inicial")
	}
	switch v := q.Get("kind"); v {
	case "":
	case "photo", "video":
		where, args = append(where, "a.kind = ?"), append(args, v)
	default:
		bad.Add("kind", "Escolha fotos ou vídeos")
	}
	switch q.Get("favorite") {
	case "", "0":
	case "1":
		where = append(where, _favorite)
	default:
		bad.Add("favorite", "Use 1 para só as favoritas")
	}
	if v := q.Get("camera"); v != "" {
		where, args = append(where, _camera+" = ?"), append(args, v)
	}
	if v := q.Get("lens"); v != "" {
		where, args = append(where, _lens+" = ?"), append(args, v)
	}
	if v := q.Get("rating_min"); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 5 {
			bad.Add("rating_min", "Escolha de 1 a 5 estrelas")
		} else {
			where, args = append(where, _rating+" >= ?"), append(args, n)
		}
	}
	if v := q.Get("label"); v != "" {
		where, args = append(where, _label+" = ?"), append(args, v)
	}
	if err := bad.Err(); err != nil {
		return err
	}
	tab, err := tabFilter(r)
	if err != nil {
		return err
	}
	var counts *tabCounts
	if q.Get("cursor") == "" {
		counts = &tabCounts{}
		if err := s.DB.QueryRowContext(r.Context(), _tabCounts+` FROM assets a WHERE `+strings.Join(where, " AND "), args...). //nolint:gosec // constant fragments, as below
																	Scan(&counts.Edited, &counts.Unedited); err != nil {
			return err
		}
	}
	where = append(where, tab)
	if c := q.Get("cursor"); c != "" {
		i := strings.LastIndex(c, "|")
		afterID, err := strconv.ParseInt(c[i+1:], 10, 64)
		if i < 0 || err != nil {
			return httpx.ErrBadRequest("Cursor inválido")
		}
		where, args = append(where, "("+_dayKey+", a.id) < (?, ?)"), append(args, c[:i], afterID)
	}
	// only constant fragments are joined; every value is a ? argument
	rows, err := s.DB.QueryContext(r.Context(), `SELECT `+_itemCols+` FROM assets a WHERE `+strings.Join(where, " AND ")+ //nolint:gosec // see above
		` ORDER BY `+_dayKey+` DESC, a.id DESC LIMIT ?`, append(args, _pageSize+1)...)
	if err != nil {
		return err
	}
	items, err := itemsOf(rows)
	if err != nil {
		return err
	}
	pg := assetPage{Assets: items, Counts: counts}
	if len(items) > _pageSize {
		pg.Assets = items[:_pageSize]
		last := pg.Assets[_pageSize-1]
		day := ""
		if last.Day != nil {
			day = *last.Day
		}
		next := day + "|" + strconv.FormatInt(last.ID, 10)
		pg.NextCursor = &next
	}
	httpx.WriteJSON(w, http.StatusOK, pg)
	return nil
}

// facet is a value of the filter menus and how many visible assets carry it.
type facet struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

// facets counts the non-empty values of expr over the visible assets, a pair once, by name.
func (s *Server) facets(r *http.Request, expr string) ([]facet, error) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT v, COUNT(*) FROM (SELECT `+expr+` v FROM assets a WHERE `+_visible+` AND NOT `+_editLive+`) WHERE v != '' GROUP BY v ORDER BY v`) //nolint:gosec // expr is one of the package's constants
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []facet{}
	for rows.Next() {
		var f facet
		if err := rows.Scan(&f.Value, &f.Count); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// assetFacets is GET /api/assets/facets: the cameras, lenses and color labels of the library, for the filter menus of Fotos.
func (s *Server) assetFacets(w http.ResponseWriter, r *http.Request) error {
	cams, err := s.facets(r, _camera)
	if err != nil {
		return err
	}
	lenses, err := s.facets(r, _lens)
	if err != nil {
		return err
	}
	labels, err := s.facets(r, `COALESCE(`+_label+`, '')`)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]facet{"cameras": cams, "lenses": lenses, "labels": labels})
	return nil
}
