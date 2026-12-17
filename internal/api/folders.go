package api

import (
	"database/sql"
	"net/http"

	"fotografia/internal/api/httpx"
)

// _visible selects the assets the gallery shows: photos and videos that are neither in the trash nor gone from the bucket.
const _visible = `a.kind IN ('photo','video') AND a.deleted_at IS NULL AND a.hidden = 0`

// _untimed follows the day of an asset the camera gave no time ("T~" sorts after every "Thh:mm:ss"), so it ends its day.
const _untimed = "T~"

// _orderKey sorts by the camera's time, then by id; an asset without one sorts at the end of its day, and one with no
// day at all goes last ('~' follows every digit).
const _orderKey = `COALESCE(a.taken_at, a.day || 'T~', '~')`

// _subtree lists a folder and everything under it, with the folder id as its first parameter.
const _subtree = `WITH RECURSIVE sub(id) AS (SELECT ? UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id)`

// folderNode is a folder of the tree GET /api/folders returns. Count and Cover cover the folder and everything under it.
type folderNode struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Path  string `json:"path"`
	Count int    `json:"count"`
	Cover *int64 `json:"cover_asset_id"`
	// Moving is true while a move of this folder is queued or running ("movendo…").
	Moving bool          `json:"moving"`
	Kids   []*folderNode `json:"children"`
	own    int           // the assets directly in this folder
	first  *int64        // its first asset by date
}

// folders answers the tree of folders that hold at least one visible asset, with counts and a cover each.
// shortcut: one window-function pass over every visible asset per call, fine for thousands; cache or store per-folder counts when the library holds tens of thousands.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id, parent_id, name, path, cover_asset_id FROM folders ORDER BY path = '', path`)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	nodes := map[int64]*folderNode{}
	parent := map[int64]int64{}
	var order []*folderNode
	for rows.Next() {
		n := &folderNode{Kids: []*folderNode{}}
		var par sql.NullInt64
		if err := rows.Scan(&n.ID, &par, &n.Name, &n.Path, &n.Cover); err != nil {
			return err
		}
		nodes[n.ID], parent[n.ID] = n, par.Int64
		order = append(order, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	moving, err := s.DB.QueryContext(r.Context(), `SELECT folder_id FROM move_jobs WHERE status IN ('queued','running')`)
	if err != nil {
		return err
	}
	defer moving.Close() //nolint:errcheck // read-only
	for moving.Next() {
		var fid int64
		if err := moving.Scan(&fid); err != nil {
			return err
		}
		if f := nodes[fid]; f != nil {
			f.Moving = true
		}
	}
	if err := moving.Err(); err != nil {
		return err
	}

	// an explicit cover that has since left the gallery (trashed, hidden) is ignored
	live := map[int64]bool{}
	ids, err := s.DB.QueryContext(r.Context(), `SELECT a.id FROM assets a WHERE `+_visible+` AND a.id IN (SELECT cover_asset_id FROM folders)`)
	if err != nil {
		return err
	}
	defer ids.Close() //nolint:errcheck // read-only
	for ids.Next() {
		var id int64
		if err := ids.Scan(&id); err != nil {
			return err
		}
		live[id] = true
	}
	counts, err := s.DB.QueryContext(r.Context(), `SELECT folder_id, n, id FROM (
		SELECT a.folder_id, a.id, COUNT(*) OVER (PARTITION BY a.folder_id) n,
		       ROW_NUMBER() OVER (PARTITION BY a.folder_id ORDER BY `+_orderKey+`, a.id) rn
		FROM assets a WHERE `+_visible+`) WHERE rn = 1`)
	if err != nil {
		return err
	}
	defer counts.Close() //nolint:errcheck // read-only
	for counts.Next() {
		var fid, first int64
		var n int
		if err := counts.Scan(&fid, &n, &first); err != nil {
			return err
		}
		if f := nodes[fid]; f != nil {
			f.own, f.first = n, &first
		}
	}
	if err := ids.Err(); err != nil {
		return err
	}
	if err := counts.Err(); err != nil {
		return err
	}

	roots := []*folderNode{}
	for _, n := range order {
		if p := nodes[parent[n.ID]]; p != nil {
			p.Kids = append(p.Kids, n)
		} else {
			roots = append(roots, n)
		}
	}
	var settle func(n *folderNode) *folderNode
	settle = func(n *folderNode) *folderNode {
		kept := []*folderNode{}
		fallback := n.first
		n.Count = n.own
		for _, k := range n.Kids {
			if settle(k) != nil {
				kept = append(kept, k)
				n.Count += k.Count
				if fallback == nil {
					fallback = k.Cover
				}
			}
		}
		n.Kids = kept
		if n.Count == 0 {
			return nil
		}
		if n.Cover == nil || !live[*n.Cover] {
			n.Cover = fallback
		}
		return n
	}
	tree := []*folderNode{}
	for _, n := range roots {
		if settle(n) != nil {
			tree = append(tree, n)
		}
	}
	// a folder page shows a pair once, so a folder holding both members counts them once; the drop decisions above stay on the raw counts
	pairs, err := s.DB.QueryContext(r.Context(), `SELECT a.folder_id, e.folder_id FROM assets a JOIN assets e ON e.id = a.edit_id
		WHERE `+_visible+` AND e.id IN (SELECT a.id FROM assets a WHERE `+_visible+`)`)
	if err != nil {
		return err
	}
	defer pairs.Close() //nolint:errcheck // read-only
	for pairs.Next() {
		var rawF, editF int64
		if err := pairs.Scan(&rawF, &editF); err != nil {
			return err
		}
		above := map[int64]bool{}
		for f := editF; nodes[f] != nil; f = parent[f] {
			above[f] = true
		}
		f := rawF
		for nodes[f] != nil && !above[f] {
			f = parent[f]
		}
		for ; nodes[f] != nil; f = parent[f] {
			nodes[f].Count--
		}
	}
	if err := pairs.Err(); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, tree)
	return nil
}

// setCover makes a photo of the folder (or of a folder under it) its cover.
func (s *Server) setCover(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		CoverAssetID int64 `json:"cover_asset_id"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if in.CoverAssetID <= 0 {
		return httpx.ErrBadRequest("Escolha a foto de capa")
	}
	var ok int
	err = s.DB.QueryRowContext(r.Context(), _subtree+` SELECT 1 FROM assets a WHERE a.id = ? AND a.folder_id IN sub AND `+_visible, id, in.CoverAssetID).Scan(&ok)
	if err == sql.ErrNoRows {
		if err := s.DB.QueryRowContext(r.Context(), `SELECT 1 FROM folders WHERE id = ?`, id).Scan(&ok); err != nil {
			return err // an unknown folder is a 404
		}
		return &httpx.APIError{Status: 422, Code: "validation", Message: "A foto de capa precisa estar nesta pasta",
			Fields: map[string]string{"cover_asset_id": "A foto de capa precisa estar nesta pasta"}}
	} else if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE folders SET cover_asset_id = ? WHERE id = ?`, in.CoverAssetID, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
