package api

import (
	"context"
	"database/sql"
	"net/http"
	"path"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"fotografia/internal/api/auth"
	"fotografia/internal/api/httpx"
	"fotografia/internal/share"
)

// shareRoutes registers the routes the admin uses to make, list and revoke links; each goes through admin.
func (s *Server) shareRoutes(mux *http.ServeMux, admin func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/shares", admin(s.createShare))
	mux.Handle("GET /api/shares", admin(s.shares))
	mux.Handle("DELETE /api/shares/{id}", admin(s.revokeShare))
}

// shareOut is a link as the admin sees it. It never carries the token (only its hash is stored) or the password.
type shareOut struct {
	ID          int64   `json:"id"`
	TargetType  string  `json:"target_type"`
	TargetID    int64   `json:"target_id"`
	TargetName  string  `json:"target_name"` // empty when the folder, album or photo is gone
	CreatedAt   string  `json:"created_at"`
	ExpiresAt   *string `json:"expires_at"`
	RevokedAt   *string `json:"revoked_at"`
	HasPassword bool    `json:"has_password"`
	CanDownload string  `json:"can_download"`
	StripGPS    bool    `json:"strip_gps"`
}

// _shareList reads shareOut rows; the name of an asset is its key, cut down to the file name by scanShare.
const _shareList = `SELECT s.id, s.target_type, s.target_id,
	CASE s.target_type WHEN 'folder' THEN f.name WHEN 'album' THEN al.name ELSE a.key END,
	s.created_at, s.expires_at, s.revoked_at, s.password_hash IS NOT NULL, s.can_download, s.strip_gps
	FROM shares s
	LEFT JOIN folders f ON s.target_type = 'folder' AND f.id = s.target_id
	LEFT JOIN albums al ON s.target_type = 'album' AND al.id = s.target_id
	LEFT JOIN assets a ON s.target_type = 'asset' AND a.id = s.target_id`

func scanShare(row interface{ Scan(...any) error }) (shareOut, error) {
	var o shareOut
	var name sql.NullString
	err := row.Scan(&o.ID, &o.TargetType, &o.TargetID, &name, &o.CreatedAt, &o.ExpiresAt, &o.RevokedAt, &o.HasPassword, &o.CanDownload, &o.StripGPS)
	o.TargetName = name.String
	if o.TargetType == "asset" && name.Valid {
		o.TargetName = path.Base(name.String)
	}
	return o, err
}

// shares lists every link, newest first.
func (s *Server) shares(w http.ResponseWriter, r *http.Request) error {
	rows, err := s.DB.QueryContext(r.Context(), _shareList+` ORDER BY s.id DESC`)
	if err != nil {
		return err
	}
	defer rows.Close() //nolint:errcheck // read-only
	out := []shareOut{}
	for rows.Next() {
		o, err := scanShare(rows)
		if err != nil {
			return err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// targetExists answers sql.ErrNoRows (a 404) unless the folder, album or live photo exists.
func (s *Server) targetExists(ctx context.Context, typ string, id int64) error {
	q := map[string]string{
		"folder": `SELECT 1 FROM folders WHERE id = ?`,
		"album":  `SELECT 1 FROM albums WHERE id = ?`,
		"asset":  `SELECT 1 FROM assets a WHERE a.id = ? AND ` + _visible,
	}[typ]
	var one int
	return s.DB.QueryRowContext(ctx, q, id).Scan(&one)
}

// createShare makes a link and answers it once with its path, /s/<token>: the token is not stored, so this is the
// only time anyone can copy it.
func (s *Server) createShare(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		TargetType  string `json:"target_type"`
		TargetID    int64  `json:"target_id"`
		Password    string `json:"password"`
		CanDownload string `json:"can_download"`
		StripGPS    *bool  `json:"strip_gps"` // omitted means true: the safe choice
		ExpiresAt   string `json:"expires_at"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	fe := httpx.FieldErrors{}
	if in.TargetType != "folder" && in.TargetType != "album" && in.TargetType != "asset" {
		fe.Add("target_type", "Escolha o que compartilhar")
	}
	if in.CanDownload != "none" && in.CanDownload != "jpeg" && in.CanDownload != "original" {
		fe.Add("can_download", "Escolha se quem abrir o link pode baixar")
	}
	if n := utf8.RuneCountInString(in.Password); in.Password != "" && (n < 6 || len(in.Password) > 72) { // 72 bytes: what bcrypt reads
		fe.Add("password", "A senha deve ter de 6 caracteres a 72 bytes")
	}
	var expires any
	if in.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, in.ExpiresAt)
		if err != nil || !t.After(s.Now()) {
			fe.Add("expires_at", "Informe uma data de validade no futuro")
		}
		expires = t.UTC().Format(share.TSLayout)
	}
	if err := fe.Err(); err != nil {
		return err
	}
	if err := s.targetExists(r.Context(), in.TargetType, in.TargetID); err != nil {
		return err
	}
	var pw any
	if in.Password != "" {
		h, err := bcrypt.GenerateFromPassword([]byte(in.Password), auth.BcryptCost)
		if err != nil {
			return err
		}
		pw = string(h)
	}
	token := share.NewToken()
	res, err := s.DB.ExecContext(r.Context(), `INSERT INTO shares (token_hash, target_type, target_id, password_hash, can_download, strip_gps, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, share.Hash(token), in.TargetType, in.TargetID, pw, in.CanDownload, in.StripGPS == nil || *in.StripGPS, expires,
		s.Now().UTC().Format(share.TSLayout))
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	out, err := scanShare(s.DB.QueryRowContext(r.Context(), _shareList+` WHERE s.id = ?`, id))
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"share": out, "path": "/s/" + token})
	return nil
}

// revokeShare ends a link at once. Revoking one that is already revoked is a 204 and keeps the first revoke time.
func (s *Server) revokeShare(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.PathID(r, "id")
	if err != nil {
		return err
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE shares SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, s.Now().UTC().Format(share.TSLayout), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return httpx.ErrNotFound
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
