// Package api serves the JSON API under /api, the web app and /healthz.
package api

import (
	"context"
	"database/sql"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"fotografia/internal/api/auth"
	"fotografia/internal/api/httpx"
	"fotografia/internal/config"
	"fotografia/internal/events"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
	"fotografia/internal/share"
	"fotografia/internal/storage"
	"fotografia/internal/thumbs"
)

// Server holds what the HTTP handlers share: the database, the settings and the background services.
type Server struct {
	*httpx.Env
	auth *auth.Handler
	// thumbs makes the thumbnails; bg tracks the runs the index starts, so tests and shutdown can wait for them.
	thumbs *thumbs.Service
	bg     sync.WaitGroup
	// visits budgets the public routes per address; lock counts wrong link passwords per link and per address.
	visits *httpx.RateLimiter
	lock   *share.Lock
	// streams holds a place for each public download or ZIP in progress; zips counts the ZIPs of each address.
	streams chan struct{}
	zips    zipCount
	// indexing counts the index runs in progress; a folder move refuses to start while it is above zero.
	indexing atomic.Int32
	prog     progress        // where the index run stands, for GET /api/index
	ctx      context.Context // lives as long as the server; Close cancels it
	cancel   context.CancelFunc
	// thumbWait overrides _thumbWait, for tests.
	thumbWait time.Duration
}

// New returns a Server ready to route requests.
func New(db *sql.DB, cfg config.Config, bus *events.Bus, log *slog.Logger) *Server {
	var err error
	env := &httpx.Env{DB: db, Cfg: cfg, Bus: bus, Log: log, Now: time.Now}
	svc := &thumbs.Service{DB: db, Dir: cfg.ThumbDir, Log: log}
	if cfg.B2.Bucket != "" {
		if svc.Store, err = storage.NewS3(cfg.B2); err != nil {
			log.Error("storage: thumbnails will only serve what is on disk", "err", err)
			svc.Store = nil
		}
	}
	if err := jobs.FailInterrupted(context.Background(), db); err != nil { // a move the last run did not finish
		log.Error("mark interrupted moves", "err", err)
	}
	if err := library.Refolder(context.Background(), db); err != nil { // before the days: a key that now parses has a day
		log.Error("move assets out of Sem pasta", "err", err)
	}
	if err := library.BackfillDays(context.Background(), db); err != nil { // the day of the rows made before the day column
		log.Error("fill the day of the assets", "err", err)
	}
	if err := library.LinkSidecars(context.Background(), db); err != nil { // the stars and colors of the sidecars indexed before this column
		log.Error("link the sidecars", "err", err)
	}
	if err := library.LinkPairs(context.Background(), db); err != nil {
		log.Error("link the RAW pairs", "err", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{Env: env, auth: auth.New(env, httpx.NewRateLimiter(10, 15*time.Minute)), thumbs: svc, ctx: ctx, cancel: cancel,
		streams: make(chan struct{}, _maxStreams), visits: httpx.NewRateLimiter(1200, time.Minute), lock: &share.Lock{Now: func() time.Time { return env.Now() }}}
}

// Close cancels the background thumbnail runs and waits up to wait for them, so tools still running at shutdown
// are not mistaken for failures.
func (s *Server) Close(wait time.Duration) {
	s.cancel()
	done := make(chan struct{})
	go func() { s.bg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(wait):
	}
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
	mux.Handle("POST /api/index", admin(s.startIndex))
	mux.Handle("GET /api/index", admin(s.indexStatus))
	mux.Handle("GET /api/settings/status", admin(s.settingsStatus))
	mux.Handle("GET /api/settings/auto-index", admin(s.getAutoIndex))
	mux.Handle("PUT /api/settings/auto-index", admin(s.putAutoIndex))
	mux.Handle("GET /api/assets/{id}/thumb/{size}", admin(s.thumb))
	mux.Handle("GET /api/folders", admin(s.folders))
	mux.Handle("PATCH /api/folders/{id}", admin(s.setCover))
	mux.Handle("GET /api/folders/{id}/assets", admin(s.folderAssets))
	mux.Handle("GET /api/assets", admin(s.allAssets))
	mux.Handle("GET /api/assets/facets", admin(s.assetFacets))
	mux.Handle("GET /api/assets/{id}", admin(s.asset))
	mux.Handle("PATCH /api/assets/{id}", admin(s.setFavorite))
	mux.Handle("GET /api/assets/{id}/download", admin(s.download))
	mux.Handle("GET /api/uploads", admin(s.listUploads))
	mux.Handle("POST /api/uploads", admin(s.startUpload))
	mux.Handle("POST /api/uploads/{id}/complete", admin(s.completeUpload))
	mux.Handle("DELETE /api/uploads/{id}", admin(s.abortUpload))
	s.albumRoutes(mux, admin)
	s.trashRoutes(mux, admin)
	s.shareRoutes(mux, admin)
	s.visitorRoutes(mux) // the one public surface besides the login: it checks the link, not a session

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
