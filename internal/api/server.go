// Package api serves the JSON API under /api, the web app and /healthz.
package api

import (
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"fotografia/internal/api/auth"
	"fotografia/internal/api/httpx"
	"fotografia/internal/config"
	"fotografia/internal/events"
)

// Server holds what the HTTP handlers share: the database, the settings and the background services.
type Server struct {
	*httpx.Env
	auth *auth.Handler
}

// New returns a Server ready to route requests.
func New(db *sql.DB, cfg config.Config, bus *events.Bus, log *slog.Logger) *Server {
	env := &httpx.Env{DB: db, Cfg: cfg, Bus: bus, Log: log, Now: time.Now}
	return &Server{Env: env, auth: auth.New(env, httpx.NewRateLimiter(10, 15*time.Minute))}
}

// Routes returns the handler for every route: the API, /healthz and the web app served from spa,
// wrapped in logging, panic recovery and the security headers.
func (s *Server) Routes(spa fs.FS) http.Handler {
	mux := http.NewServeMux()
	public := s.Handle
	admin := func(h httpx.HandlerFunc) http.Handler { return s.requireAdmin(s.Handle(h)) }

	// Every new /api route goes through admin, and must be added to the no-session list in
	// auth.TestRoutesNeedTheSessionExceptLogin.
	s.auth.Routes(mux, public, admin)
	mux.Handle("GET /api/events", admin(s.events))
	mux.Handle("POST /api/index", admin(s.index))

	mux.HandleFunc("GET /healthz", s.healthz)
	mux.Handle("/api/", public(func(http.ResponseWriter, *http.Request) error { return httpx.ErrNotFound }))
	mux.Handle("/", spaHandler(spa))

	return s.logRequests(s.recoverPanic(s.securityHeaders(s.devCORS(s.sameOriginWrites(mux)))))
}

// requireAdmin lets a request through only with the admin's session. Wrap every /api route with it, except the login.
func (s *Server) requireAdmin(next http.Handler) http.Handler { return s.auth.RequireAdmin(next) }

// healthz answers "ok" while the database responds, and 503 otherwise.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok"))
}
