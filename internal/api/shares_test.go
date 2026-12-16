package api_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"fotografia/internal/share"
)

// shareOut is a share as the admin lists it.
type shareOut struct {
	ID          int64   `json:"id"`
	TargetType  string  `json:"target_type"`
	TargetID    int64   `json:"target_id"`
	TargetName  string  `json:"target_name"`
	CreatedAt   string  `json:"created_at"`
	ExpiresAt   *string `json:"expires_at"`
	RevokedAt   *string `json:"revoked_at"`
	HasPassword bool    `json:"has_password"`
	CanDownload string  `json:"can_download"`
	StripGPS    bool    `json:"strip_gps"`
}

func TestCreateListAndRevokeAShare(t *testing.T) {
	app, c := libApp(t, nil)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	app.SetNow(func() time.Time { return now })

	var made struct {
		Share shareOut `json:"share"`
		Path  string   `json:"path"`
	}
	c.Do("POST", "/api/shares", map[string]any{"target_type": "folder", "target_id": 3, "password": "segredo-123", "can_download": "jpeg", "expires_at": "2026-12-20T12:00:00Z"}, 201, &made)
	token := strings.TrimPrefix(made.Path, "/s/")
	if len(token) != 43 || made.Share.TargetName != "2026-09-06_Rio" || !made.Share.HasPassword || made.Share.CanDownload != "jpeg" || !made.Share.StripGPS || made.Share.CreatedAt != "2026-12-16T12:00:00Z" {
		t.Fatalf("created = %+v, path %q (strip_gps must default to true)", made, made.Path)
	}
	c.Do("POST", "/api/shares", map[string]any{"target_type": "asset", "target_id": 2, "can_download": "none", "strip_gps": false}, 201, nil)

	var raw json.RawMessage
	c.Do("GET", "/api/shares", nil, 200, &raw)
	if strings.Contains(string(raw), token) || strings.Contains(string(raw), "token") || strings.Contains(string(raw), "segredo") || strings.Contains(string(raw), "$2a$") {
		t.Errorf("the list carries a token or a password: %s", raw)
	}
	var list []shareOut
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 2 {
		t.Fatalf("list = %s", raw)
	}
	if list[0].TargetType != "asset" || list[0].TargetName != "a.jpg" || list[0].HasPassword || list[0].StripGPS || list[1].ID != made.Share.ID || *list[1].ExpiresAt != "2026-12-20T12:00:00Z" {
		t.Errorf("list (newest first) = %+v", list)
	}

	// only the hash of the token is stored
	db := app.Server().DB
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM shares WHERE token_hash = ?`, share.Hash(token)).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows with the token's hash: %d, %v", n, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM shares WHERE CAST(token_hash AS TEXT) = ? OR password_hash = 'segredo-123'`, token).Scan(&n); err != nil || n != 0 {
		t.Errorf("the token or the password is stored as it is: %d, %v", n, err)
	}

	c.Do("DELETE", "/api/shares/1", nil, 204, nil)
	now = now.Add(time.Hour)
	c.Do("DELETE", "/api/shares/1", nil, 204, nil) // again: the same answer, and the first revoke time stays
	c.Do("DELETE", "/api/shares/99", nil, 404, nil)
	c.Do("GET", "/api/shares", nil, 200, &list)
	if list[1].RevokedAt == nil || *list[1].RevokedAt != "2026-12-16T12:00:00Z" || list[0].RevokedAt != nil {
		t.Errorf("revoked = %v / %v", list[1].RevokedAt, list[0].RevokedAt)
	}
}

func TestCreateAShareValidatesTheTargetAndTheFields(t *testing.T) {
	app, c := libApp(t, nil)
	app.SetNow(func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) })
	mustExec(t, app.Server().DB, `INSERT INTO albums (id, name) VALUES (1, 'Serra')`)
	ok := func() map[string]any {
		return map[string]any{"target_type": "folder", "target_id": 3, "can_download": "none"}
	}
	with := func(k string, v any) map[string]any { m := ok(); m[k] = v; return m }
	for name, body := range map[string]map[string]any{
		"unknown folder":      with("target_id", 99),
		"unknown album":       {"target_type": "album", "target_id": 99, "can_download": "none"},
		"trashed asset":       {"target_type": "asset", "target_id": 5, "can_download": "none"},
		"hidden asset":        {"target_type": "asset", "target_id": 6, "can_download": "none"},
		"unknown asset":       {"target_type": "asset", "target_id": 99, "can_download": "none"},
		"target type":         with("target_type", "trash"),
		"download mode":       with("can_download", "raw"),
		"no download mode":    {"target_type": "folder", "target_id": 3},
		"short password":      with("password", "12345"),
		"password over 72 B":  with("password", strings.Repeat("a", 73)),
		"expiry in the past":  with("expires_at", "2026-12-16T11:59:59Z"),
		"expiry is now":       with("expires_at", "2026-12-16T12:00:00Z"),
		"expiry not a date":   with("expires_at", "amanhã"),
		"unknown field":       with("token", "mine"),
		"folder id as string": with("target_id", "3"),
	} {
		if got := c.Status("POST", "/api/shares", body); got != 400 && got != 404 {
			t.Errorf("%s: status %d, want 400 or 404", name, got)
		}
	}
	if got := c.Status("POST", "/api/shares", ok()); got != 201 {
		t.Errorf("a plain folder share: status %d", got)
	}
	if got := c.Status("POST", "/api/shares", map[string]any{"target_type": "album", "target_id": 1, "can_download": "original", "password": "123456"}); got != 201 {
		t.Errorf("an album share: status %d", got)
	}
	if n := countShares(t, app); n != 2 {
		t.Errorf("%d shares stored, want only the two good ones", n)
	}
}
