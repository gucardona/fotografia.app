package api

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"

	"fotografia/internal/api/auth"
	"fotografia/internal/api/httpx"
	"fotografia/internal/share"
	"fotografia/internal/thumbs"
)

// The public surface: /api/s/<token>/... answers whoever holds the link, with no session. A link that is unknown,
// revoked or expired, and an asset that is not in the link, all answer errGone, byte for byte the same, so a
// visitor learns nothing about what exists.
var (
	errGone        = &httpx.APIError{Status: 404, Code: "not_found", Message: "Este link não está disponível"}
	errLocked      = &httpx.APIError{Status: 401, Code: "password_required", Message: "Este link é protegido por senha"}
	errUnlockFails = &httpx.APIError{Status: 401, Code: "unlock_failed", Message: "Não foi possível abrir o link com esta senha"}
	errNoDownloads = &httpx.APIError{Status: 403, Code: "forbidden", Message: "Este link não permite baixar"}
	errNoGPSCopy   = &httpx.APIError{Status: 403, Code: "forbidden", Message: "Este arquivo não pode ser baixado: a localização só é removida de fotos JPEG"}
)

// _unlockCookie holds the proof of a correct password; its Path is the link's own, so the browser sends it nowhere else.
const _unlockCookie = "fotografia_share"

// visitorRoutes registers the public routes. None goes through admin.
func (s *Server) visitorRoutes(mux *http.ServeMux) {
	mux.Handle("GET /api/s/{token}", s.visitor(s.shareMeta))
	mux.Handle("POST /api/s/{token}/unlock", s.Handle(s.shareUnlock))
	mux.Handle("GET /api/s/{token}/assets/{id}/thumb/{size}", s.visitor(s.shareThumb))
	mux.Handle("GET /api/s/{token}/assets/{id}/download", s.visitor(s.shareDownload))
	mux.Handle("GET /api/s/{token}/zip", s.visitor(s.shareZip))
}

// gate counts the request against its address's budget. shortcut: per address only, so a visitor behind a shared
// network shares it with the others there; the limit (1200 a minute) is far above a folder of thumbnails.
func (s *Server) gate(w http.ResponseWriter, r *http.Request) error {
	if !s.visits.Allow(auth.ClientIP(r)) {
		w.Header().Set("Retry-After", "60")
		return httpx.ErrRateLimited
	}
	return nil
}

// visitor runs h for the live link of the request, once its password (if it has one) has been entered.
func (s *Server) visitor(h func(w http.ResponseWriter, r *http.Request, sh share.Share) error) http.Handler {
	return s.Handle(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.gate(w, r); err != nil {
			return err
		}
		sh, err := share.Resolve(r.Context(), s.DB, s.Now(), r.PathValue("token"))
		if errors.Is(err, share.ErrNotFound) {
			return errGone
		} else if err != nil {
			return err
		}
		if sh.PasswordHash != "" {
			if c, err := r.Cookie(_unlockCookie); err != nil || !sh.Unlocked(c.Value, s.Now()) {
				return errLocked
			}
		}
		return h(w, r, sh)
	})
}

// _dummyHash is a bcrypt hash that no password opens, made on first use at the cost in force, so that an unlock for a
// link that does not exist takes as long as one that does.
var _dummyHash = sync.OnceValue(func() string {
	h, _ := bcrypt.GenerateFromPassword([]byte("dummy"), auth.BcryptCost)
	return string(h)
})

// shareUnlock checks the password and, when right, sets the cookie that the other routes ask for. Every failure (wrong
// password, link without a password, unknown, revoked or expired link) is the same answer and counts the same.
// Five failures against a link, or from an address, lock both for 15 minutes.
func (s *Server) shareUnlock(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password string `json:"password"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	if err := s.gate(w, r); err != nil {
		return err
	}
	token := r.PathValue("token")
	ip, link := "ip:"+auth.ClientIP(r), "link:"+hex.EncodeToString(share.Hash(token))
	if wait := s.lock.Locked(ip, link); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((wait+999_999_999)/1e9)))
		return httpx.ErrRateLimited
	}
	sh, err := share.Resolve(r.Context(), s.DB, s.Now(), token)
	if err != nil && !errors.Is(err, share.ErrNotFound) {
		return err
	}
	hash, found := _dummyHash(), err == nil && sh.PasswordHash != ""
	if found {
		hash = sh.PasswordHash
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !found {
		s.lock.Fail(ip, link)
		return errUnlockFails
	}
	until := sh.UnlockUntil(s.Now())
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // Secure is false only for local dev and e2e (FOTOGRAFIA_COOKIE_SECURE)
		Name: _unlockCookie, Value: sh.UnlockValue(until), Path: "/api/s/" + token, Expires: until,
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// sharedQuery builds the query for the visible assets a link covers (cols, then extra conditions such as
// "AND a.id = ?"): a folder's whole subtree, an album's photos in its order, or the one photo. A trashed or hidden
// asset is never in it.
func sharedQuery(sh share.Share, cols, extra string) string {
	switch sh.TargetType {
	case "folder":
		return _subtree + ` SELECT ` + cols + ` FROM assets a WHERE a.folder_id IN sub AND ` + _visible + ` ` + extra + ` ORDER BY ` + _orderKey + `, a.id`
	case "album":
		return `SELECT ` + cols + ` FROM album_assets aa JOIN assets a ON a.id = aa.asset_id WHERE aa.album_id = ? AND ` + _visible + ` ` + extra + ` ORDER BY aa.position`
	}
	return `SELECT ` + cols + ` FROM assets a WHERE a.id = ? AND ` + _visible + ` ` + extra
}

// sharedAsset returns the key and kind of an asset if the link covers it, and errGone otherwise.
func (s *Server) sharedAsset(ctx context.Context, sh share.Share, id int64) (key, kind string, err error) {
	err = s.DB.QueryRowContext(ctx, sharedQuery(sh, `a.key, a.kind`, `AND a.id = ?`), sh.TargetID, id).Scan(&key, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		err = errGone
	}
	return
}

// delivery says how one asset leaves through a link that lets people download.
type delivery struct {
	ok      bool
	preview bool // the 1920 px JPEG, because the file is not a JPEG
	strip   bool // through exiftool first, to drop the GPS tags
}

// deliveryOf decides what a link gives for one asset. With strip_gps no original that may hold a position goes out
// unstripped: a JPEG is rewritten, any other file (a RAW, a video) is refused, never redirected to the bucket.
func deliveryOf(sh share.Share, key, kind string) delivery {
	jpeg := thumbs.MimeOf(key) == "image/jpeg"
	switch sh.CanDownload {
	case "original":
		if !sh.StripGPS || jpeg {
			return delivery{ok: true, strip: sh.StripGPS}
		}
	case "jpeg":
		if kind == "photo" {
			return delivery{ok: true, preview: !jpeg, strip: sh.StripGPS}
		}
	}
	return delivery{}
}

// visitorAsset is an asset as a visitor sees it: no key, no folder, no camera data, no position, only the day.
type visitorAsset struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Width    *int    `json:"width"`
	Height   *int    `json:"height"`
	TakenAt  *string `json:"taken_at"` // the date, YYYY-MM-DD
	Download bool    `json:"download"` // the link gives this file, in the way its mode says
}

// shareTitle is the name of the folder or album, or the file name of the photo, and errGone when it is gone.
func (s *Server) shareTitle(ctx context.Context, sh share.Share) (string, error) {
	q := map[string]string{
		"folder": `SELECT name FROM folders WHERE id = ?`,
		"album":  `SELECT name FROM albums WHERE id = ?`,
		"asset":  `SELECT key FROM assets a WHERE a.id = ? AND ` + _visible,
	}[sh.TargetType]
	var t string
	if err := s.DB.QueryRowContext(ctx, q, sh.TargetID).Scan(&t); errors.Is(err, sql.ErrNoRows) {
		return "", errGone
	} else if err != nil {
		return "", err
	}
	if sh.TargetType == "asset" {
		t = path.Base(t)
	}
	return t, nil
}

// shareAssets lists what the link covers, with how each file can be downloaded.
// shortcut: the whole list in one answer, fine for thousands of photos; page it when a link covers tens of thousands.
func (s *Server) shareAssets(ctx context.Context, sh share.Share) ([]visitorAsset, error) {
	rows, err := s.DB.QueryContext(ctx, sharedQuery(sh, `a.id, a.key, a.kind, a.width, a.height, a.taken_at`, ``), sh.TargetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []visitorAsset{}
	for rows.Next() {
		var a visitorAsset
		var key string
		if err := rows.Scan(&a.ID, &key, &a.Kind, &a.Width, &a.Height, &a.TakenAt); err != nil {
			return nil, err
		}
		a.Name, a.Download = path.Base(key), deliveryOf(sh, key, a.Kind).ok
		if a.TakenAt != nil && len(*a.TakenAt) >= 10 {
			day := (*a.TakenAt)[:10]
			a.TakenAt = &day
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// shareMeta answers the title and the listing of a link.
func (s *Server) shareMeta(w http.ResponseWriter, r *http.Request, sh share.Share) error {
	title, err := s.shareTitle(r.Context(), sh)
	if err != nil {
		return err
	}
	assets, err := s.shareAssets(r.Context(), sh)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"title": title, "kind": sh.TargetType, "can_download": sh.CanDownload,
		"zip": sh.TargetType != "asset" && sh.CanDownload != "none", "assets": assets})
	return nil
}

// shareThumb serves the small or large thumbnail of an asset the link covers.
func (s *Server) shareThumb(w http.ResponseWriter, r *http.Request, sh share.Share) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return errGone
	}
	if _, _, err := s.sharedAsset(r.Context(), sh, id); err != nil {
		return err
	}
	p, err := s.thumbs.Ensure(r.Context(), id, r.PathValue("size"))
	if errors.Is(err, thumbs.ErrNoThumb) {
		return errGone
	} else if err != nil {
		return err
	}
	return serveThumb(w, r, p, "private, max-age=300")
}

// withBytes opens what d says to send for the asset (its object, or its large thumbnail), passes it through the GPS
// stripper when d asks, and hands it to use with its size (-1 when unknown).
func (s *Server) withBytes(ctx context.Context, d delivery, id int64, key string, use func(r io.Reader, size int64) error) error {
	var src io.Reader
	size := int64(-1)
	if d.preview {
		p, err := s.thumbs.Ensure(ctx, id, "large")
		if errors.Is(err, thumbs.ErrNoThumb) {
			return errGone
		} else if err != nil {
			return err
		}
		f, err := os.Open(p) //nolint:gosec // a path the thumbnail service built from a numeric id and a fixed size name
		if err != nil {
			return err
		}
		defer f.Close() //nolint:errcheck // read-only
		src = f
		if st, err := f.Stat(); err == nil {
			size = st.Size()
		}
	} else {
		store, err := s.store()
		if err != nil {
			return err
		}
		rc, err := store.Get(ctx, key)
		if err != nil {
			return err
		}
		defer rc.Close() //nolint:errcheck // read-only
		src = rc
	}
	if d.strip {
		return s.thumbs.StripGPS(ctx, src, func(f *os.File, n int64) error { return use(f, n) })
	}
	return use(src, size)
}

// contentDisposition is an attachment header for name, which safeName has already cleaned.
func contentDisposition(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}

// shareDownload sends one asset the way the link's mode says. Without strip_gps the original is a redirect to a
// presigned URL that lives five minutes; every other case is streamed through this server.
func (s *Server) shareDownload(w http.ResponseWriter, r *http.Request, sh share.Share) error {
	if sh.CanDownload == "none" {
		return errNoDownloads
	}
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return errGone
	}
	key, kind, err := s.sharedAsset(r.Context(), sh, id)
	if err != nil {
		return err
	}
	d := deliveryOf(sh, key, kind)
	if !d.ok {
		if sh.StripGPS {
			return errNoGPSCopy
		}
		return errNoDownloads
	}
	name := safeName(path.Base(key))
	if d.preview {
		name = strings.TrimSuffix(name, path.Ext(name)) + ".jpg"
	}
	if sh.CanDownload == "original" && !d.strip {
		store, err := s.store()
		if err != nil {
			return err
		}
		u, err := store.PresignGet(r.Context(), key, _downloadTTL, name)
		if err != nil {
			return err
		}
		http.Redirect(w, r, u, http.StatusFound) //nolint:gosec // u is the presigned URL our own storage client just made
		return nil
	}
	return s.withBytes(r.Context(), d, id, key, func(rd io.Reader, size int64) error {
		ct := "application/octet-stream"
		if d.preview || thumbs.MimeOf(key) == "image/jpeg" {
			ct = "image/jpeg"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", contentDisposition(name))
		if size >= 0 {
			w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		}
		_, err := io.Copy(w, rd)
		return err
	})
}

// shareZip streams a folder's or album's downloadable assets as one ZIP in store mode. It holds the same files a
// visitor can download one by one, in the same form: with strip_gps and "original" that is only the JPEGs, stripped.
func (s *Server) shareZip(w http.ResponseWriter, r *http.Request, sh share.Share) error {
	if sh.TargetType == "asset" {
		return errGone
	}
	if sh.CanDownload == "none" {
		return errNoDownloads
	}
	title, err := s.shareTitle(r.Context(), sh)
	if err != nil {
		return err
	}
	rows, err := s.DB.QueryContext(r.Context(), sharedQuery(sh, `a.id, a.key, a.kind`, ``), sh.TargetID)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	var entries []zipEntry
	seen := map[string]bool{}
	for rows.Next() {
		var id int64
		var key, kind string
		if err := rows.Scan(&id, &key, &kind); err != nil {
			return err
		}
		d := deliveryOf(sh, key, kind)
		if !d.ok {
			continue
		}
		name := safeName(path.Base(key))
		if d.preview {
			name = strings.TrimSuffix(name, path.Ext(name)) + ".jpg"
		}
		entries = append(entries, zipEntry{uniqueName(seen, name), func(ctx context.Context, w io.Writer) error {
			return s.withBytes(ctx, d, id, key, func(rd io.Reader, _ int64) error { _, err := io.Copy(w, rd); return err })
		}})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDisposition(safeName(title)+".zip"))
	if err := writeZip(r.Context(), w, s.Now(), entries); err != nil {
		if r.Context().Err() == nil { // not a visitor who left: cut the connection so the half file is not taken for a whole one
			s.Log.ErrorContext(r.Context(), "zip stopped", "err", err, "path", httpx.RedactPath(r.URL.Path))
			panic(http.ErrAbortHandler)
		}
	}
	return nil
}
