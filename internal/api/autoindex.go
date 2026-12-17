package api

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"fotografia/internal/api/httpx"
)

// Keys of the settings table the automatic index uses.
const (
	_kMode, _kHour, _kLast = "auto_index", "auto_index_hour", "auto_index_last"
)

// autoIndexSettings is the schedule as stored; Last is the UTC timestamp of the last automatic start, "" if none.
type autoIndexSettings struct {
	Mode string
	Hour int
	Last string
}

// loadAutoIndex reads the schedule; a missing row means the default, daily at 3.
func (s *Server) loadAutoIndex(ctx context.Context) (autoIndexSettings, error) {
	a := autoIndexSettings{Mode: "daily", Hour: 3}
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN (?, ?, ?)`, _kMode, _kHour, _kLast)
	if err != nil {
		return a, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return a, err
		}
		switch k {
		case _kMode:
			a.Mode = v
		case _kHour:
			if h, err := strconv.Atoi(v); err == nil {
				a.Hour = h
			}
		case _kLast:
			a.Last = v
		}
	}
	return a, rows.Err()
}

// dueAt says whether an automatic run is due at now. The hourly modes take 5 minutes of slack so a tick that drifts
// does not skip an hour; daily runs at the first check at or after the hour, once per local date.
func (a autoIndexSettings) dueAt(now time.Time, loc *time.Location) bool {
	last, err := time.Parse(httpx.TSLayout, a.Last)
	if err != nil {
		last = time.Time{} // never ran, or an unreadable value: run
	}
	switch a.Mode {
	case "hourly":
		return now.Sub(last) >= time.Hour-5*time.Minute
	case "every6h":
		return now.Sub(last) >= 6*time.Hour-5*time.Minute
	case "daily":
		n := now.In(loc)
		return n.Hour() >= a.Hour && last.In(loc).Format(httpx.DateLayout) != n.Format(httpx.DateLayout)
	}
	return false
}

// autoIndex starts a run when the schedule says so and records the start. A run already going or a folder move
// leaves the record alone, so the next check tries again.
func (s *Server) autoIndex(ctx context.Context, now time.Time) {
	a, err := s.loadAutoIndex(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.Log.Error("automatic index", "err", err)
		}
		return
	}
	if !a.dueAt(now, s.Cfg.Location) {
		return
	}
	store, err := s.store()
	if err == nil {
		var started bool
		if started, err = s.begin(store); started {
			_, err = s.DB.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, _kLast, now.UTC().Format(httpx.TSLayout))
		}
	}
	if err != nil && ctx.Err() == nil {
		s.Log.Info("automatic index not started", "reason", err)
	}
}

var _modes = map[string]bool{"off": true, "hourly": true, "every6h": true, "daily": true}

// getAutoIndex answers the schedule and the last automatic start (null before the first).
func (s *Server) getAutoIndex(w http.ResponseWriter, r *http.Request) error {
	a, err := s.loadAutoIndex(r.Context())
	if err != nil {
		return err
	}
	out := struct {
		Mode    string  `json:"mode"`
		Hour    int     `json:"hour"`
		LastRun *string `json:"last_run"`
	}{Mode: a.Mode, Hour: a.Hour}
	if a.Last != "" {
		out.LastRun = &a.Last
	}
	httpx.WriteJSON(w, http.StatusOK, out)
	return nil
}

// putAutoIndex stores the schedule and answers it as GET does.
func (s *Server) putAutoIndex(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Mode string `json:"mode"`
		Hour int    `json:"hour"`
	}
	if err := httpx.Decode(w, r, &in); err != nil {
		return err
	}
	f := httpx.FieldErrors{}
	if !_modes[in.Mode] {
		f.Add("mode", "Escolha uma das opções de indexação")
	}
	if in.Hour < 0 || in.Hour > 23 {
		f.Add("hour", "Escolha uma hora entre 00:00 e 23:00")
	}
	if err := f.Err(); err != nil {
		return err
	}
	err := s.InTx(r.Context(), func(tx *sql.Tx) error {
		for k, v := range map[string]string{_kMode: in.Mode, _kHour: strconv.Itoa(in.Hour)} {
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.getAutoIndex(w, r)
}
