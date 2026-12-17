package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"fotografia/internal/api/httpx"
	"fotografia/internal/library"
	"fotografia/internal/storage"
)

const (
	_partSize      = 10 << 20 // every part but the last; S3 allows 5 MiB to 5 GiB
	_maxParts      = 10000    // the S3 limit
	_maxUploadSize = _partSize * _maxParts
	_partTTL       = time.Hour // how long the presigned part URLs work
)

const _nameTaken = "Já existe um arquivo com esse nome nesta pasta"

var _sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// uploadRequest is what the browser sends to start (or resume) sending one file. The key is never the browser's:
// it is built from the folder fields.
type uploadRequest struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Folder struct {
		Year  string `json:"year"`
		Event string `json:"event"`
		Day   string `json:"day"`
		Place string `json:"place"`
		Sub   string `json:"sub"`
	} `json:"folder"`
}

type partURL struct {
	N   int    `json:"n"`
	URL string `json:"url"`
}

type donePart struct {
	N    int    `json:"n"`
	ETag string `json:"etag"`
}

// uploadResponse is the answer of POST /api/uploads. "exists" and "trashed" carry the asset's id and nothing is
// sent; "upload" carries the upload's id, the parts still to send and, when resuming, the ones already there.
type uploadResponse struct {
	Status   string     `json:"status"`
	ID       int64      `json:"id"`
	PartSize int64      `json:"part_size,omitempty"`
	Parts    []partURL  `json:"parts,omitempty"`
	Done     []donePart `json:"done,omitempty"`
}

func partCount(size int64) int { return int((size + _partSize - 1) / _partSize) }

// startUpload decides what to do with a file the browser wants to send: the same content already in the library
// ("exists") or in the trash ("trashed") is not sent again; otherwise it starts a multipart upload, or picks up the
// open one for the same key, content and size, and hands out presigned part URLs. The browser's sha256 is trusted
// only for this decision: the index later hashes the bytes, and the live-sha256 unique index keeps the table sound.
// A key that is already taken (bucket, library or another open upload) is refused, never overwritten.
func (s *Server) startUpload(w http.ResponseWriter, r *http.Request) error {
	var in uploadRequest
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	fe := httpx.FieldErrors{}
	in.SHA256 = strings.ToLower(in.SHA256)
	if !_sha256Hex.MatchString(in.SHA256) {
		fe.Add("sha256", "Hash inválido")
	}
	if in.Size <= 0 {
		fe.Add("size", "Arquivo vazio")
	} else if in.Size > _maxUploadSize {
		fe.Add("size", "Arquivo grande demais (máximo 97 GB)")
	}
	f := in.Folder
	key, err := library.BuildKey(f.Year, f.Event, f.Day, f.Place, f.Sub, in.Name)
	var ke *library.FieldError
	if errors.As(err, &ke) {
		fe.Add(ke.Field, ke.Message)
	}
	if err := fe.Err(); err != nil {
		return err
	}

	ctx := r.Context()
	for _, c := range []struct{ status, where string }{{"exists", "deleted_at IS NULL"}, {"trashed", "deleted_at IS NOT NULL"}} {
		var id int64
		err := s.DB.QueryRowContext(ctx, `SELECT id FROM assets WHERE sha256 = ? AND `+c.where+` ORDER BY id DESC LIMIT 1`, in.SHA256).Scan(&id)
		if err == nil {
			httpx.WriteJSON(w, http.StatusOK, uploadResponse{Status: c.status, ID: id})
			return nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	taken := httpx.ValidationError(map[string]string{"name": _nameTaken})
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM assets WHERE key = ? COLLATE NOCASE`, key).Scan(&n); err != nil {
		return err
	} else if n > 0 {
		return taken
	}

	res := uploadResponse{Status: "upload", PartSize: _partSize}
	var open struct {
		id        int64
		key       string // as it was stored: it may differ from this request's key in case only
		uploadID  string
		size      int64
		sha256    string
		partsDone []storage.Part
	}
	err = s.DB.QueryRowContext(ctx, `SELECT id, key, upload_id, size, sha256 FROM uploads WHERE key = ? COLLATE NOCASE AND status = 'open'`, key).Scan(&open.id, &open.key, &open.uploadID, &open.size, &open.sha256)
	switch {
	case err == nil:
		if open.size != in.Size || open.sha256 != in.SHA256 {
			return httpx.ValidationError(map[string]string{"name": "Já existe um envio em andamento com esse nome. Descarte-o antes de enviar outro arquivo"})
		}
		open.partsDone, err = store.ListParts(ctx, open.key, open.uploadID)
		if err == nil {
			res.ID = open.id
			return s.answerUpload(ctx, w, store, open.key, open.uploadID, in.Size, open.partsDone, res)
		}
		if !errors.Is(err, storage.ErrNotFound) {
			return err
		}
		// the bucket dropped it (an abort elsewhere): start over below
		if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE id = ?`, open.id); err != nil {
			return err
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}

	if _, err := store.Stat(ctx, key); err == nil {
		return taken
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	uploadID, err := store.CreateMultipart(ctx, key)
	if err != nil {
		return err
	}
	r2, err := s.DB.ExecContext(ctx, `INSERT INTO uploads (key, upload_id, name, size, sha256, folder, part_size, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		key, uploadID, path.Base(key), in.Size, in.SHA256, path.Dir(key), _partSize, s.Now().UTC().Format(httpx.TSLayout))
	if err != nil {
		_ = store.AbortMultipart(context.WithoutCancel(ctx), key, uploadID) // nothing recorded, so nothing would ever clean it up
		if httpx.IsUnique(err) {
			return httpx.ErrConflict("Outro envio com esse nome começou agora. Tente de novo")
		}
		return err
	}
	res.ID, _ = r2.LastInsertId()
	return s.answerUpload(ctx, w, store, key, uploadID, in.Size, nil, res)
}

// answerUpload presigns the parts of the file that are not in done and writes the response.
func (s *Server) answerUpload(ctx context.Context, w http.ResponseWriter, store storage.Store, key, uploadID string, size int64, done []storage.Part, res uploadResponse) error {
	have := map[int]bool{}
	for _, p := range done {
		have[p.Number] = true
		res.Done = append(res.Done, donePart{p.Number, p.ETag})
	}
	for n := 1; n <= partCount(size); n++ {
		if have[n] {
			continue
		}
		partLen := int64(_partSize)
		if n == partCount(size) {
			partLen = size - int64(n-1)*_partSize
		}
		u, err := store.PresignPart(ctx, key, uploadID, n, partLen, _partTTL)
		if err != nil {
			return err
		}
		res.Parts = append(res.Parts, partURL{n, u})
	}
	httpx.WriteJSON(w, http.StatusOK, res)
	return nil
}

// completeUpload joins the parts, checks with the bucket that the object exists with the announced size, and only
// then records the asset and queues its thumbnail. An object of the wrong size is deleted (it was just made by this
// upload) and the upload closed, so the file can be sent again.
func (s *Server) completeUpload(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Parts []struct {
			N    int    `json:"n"`
			ETag string `json:"etag"`
		} `json:"parts"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	var key, uploadID, sha string
	var size int64
	if err := s.DB.QueryRowContext(ctx, `SELECT key, upload_id, size, sha256 FROM uploads WHERE id = ? AND status = 'open'`, id).Scan(&key, &uploadID, &size, &sha); err != nil {
		return err
	}
	parts := make([]storage.Part, len(in.Parts))
	for i, p := range in.Parts {
		parts[i] = storage.Part{Number: p.N, ETag: p.ETag}
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i].Number < parts[j].Number })
	if len(parts) != partCount(size) {
		return httpx.ErrBadRequest("Faltam partes do arquivo")
	}
	for i, p := range parts {
		if p.Number != i+1 || p.ETag == "" || len(p.ETag) > 128 {
			return httpx.ErrBadRequest("Partes inválidas")
		}
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	// the key may have appeared since the upload started (a sync from the PC, another tab): joining the parts
	// would overwrite it, so look again right before
	if _, err := store.Stat(ctx, key); err == nil {
		_ = store.AbortMultipart(ctx, key, uploadID)
		if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE id = ?`, id); err != nil {
			return err
		}
		return httpx.ValidationError(map[string]string{"name": _nameTaken})
	} else if !errors.Is(err, storage.ErrNotFound) {
		return err
	}
	if err := store.CompleteMultipart(ctx, key, uploadID, parts); err != nil {
		return err
	}
	obj, err := store.Stat(ctx, key)
	if errors.Is(err, storage.ErrNotFound) || (err == nil && obj.Size != size) {
		if err == nil {
			_ = store.Delete(ctx, key)
		}
		if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE id = ?`, id); err != nil {
			return err
		}
		return &httpx.APIError{Status: 422, Code: "incomplete", Message: "O arquivo não chegou completo ao armazenamento. Envie de novo"}
	} else if err != nil {
		return err
	}
	assetID, err := library.AddUploaded(ctx, s.DB, key, size, sha)
	if httpx.IsUnique(err) {
		// a live twin or the key appeared meanwhile; the object stays and the next index run sorts it out
		if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE id = ?`, id); err != nil {
			return err
		}
		return httpx.ErrConflict("Já existe uma foto com esse conteúdo ou esse nome")
	} else if err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'done' WHERE id = ?`, id); err != nil {
		return err
	}
	s.bg.Add(1)
	go func() { // the thumbnail is made after the response, like after an index run
		defer s.bg.Done()
		s.thumbs.Run(s.ctx, nil)
	}()
	httpx.WriteJSON(w, http.StatusOK, map[string]int64{"id": assetID})
	return nil
}

// openUpload is an unfinished upload as the sheet lists it; the browser reads the folder fields from the key.
type openUpload struct {
	ID       int64  `json:"id"`
	Key      string `json:"key"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	PartSize int64  `json:"part_size"`
	Created  string `json:"created_at"`
}

// listUploads lists the open uploads so the sheet can resume them after a reload. A row whose multipart upload is
// no longer in the bucket is marked aborted and left out.
func (s *Server) listUploads(w http.ResponseWriter, r *http.Request) error {
	store, err := s.store()
	if err != nil {
		return err
	}
	ctx := r.Context()
	live := map[string]bool{}
	un, err := store.ListUnfinished(ctx)
	if err != nil {
		return err
	}
	for _, u := range un {
		live[u.UploadID] = true
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, upload_id, key, name, size, sha256, part_size, created_at FROM uploads WHERE status = 'open' ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []openUpload{}
	var gone []int64
	for rows.Next() {
		var u openUpload
		var uploadID string
		if err := rows.Scan(&u.ID, &uploadID, &u.Key, &u.Name, &u.Size, &u.SHA256, &u.PartSize, &u.Created); err != nil {
			return err
		}
		if live[uploadID] {
			out = append(out, u)
		} else {
			gone = append(gone, u.ID)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_ = rows.Close()
	for _, id := range gone {
		if _, err := s.DB.ExecContext(ctx, `UPDATE uploads SET status = 'aborted' WHERE id = ?`, id); err != nil {
			return err
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// abortUpload discards an open upload and the parts already sent.
func (s *Server) abortUpload(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	var key, uploadID string
	if err := s.DB.QueryRowContext(r.Context(), `SELECT key, upload_id FROM uploads WHERE id = ? AND status = 'open'`, id).Scan(&key, &uploadID); err != nil {
		return err
	}
	store, err := s.store()
	if err != nil {
		return err
	}
	if err := store.AbortMultipart(r.Context(), key, uploadID); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE uploads SET status = 'aborted' WHERE id = ?`, id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
