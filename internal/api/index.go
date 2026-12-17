package api

import (
	"cmp"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"fotografia/internal/api/httpx"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
	"fotografia/internal/storage"
)

// Phases of an index run, as GET /api/index reports them; "idle" is only the answer before the first run.
const (
	_listing, _reading, _thumbnails, _done, _failed = "listing", "reading", "thumbnails", "done", "failed"
)

// _thumbWait is how long the thumbnail loop that runs beside the reading waits between runs. A run lists everything
// pending, so the pause costs little, and a thumbnail that fails on a storage error is not retried in a hot loop.
const _thumbWait = 15 * time.Second

// indexProgress is where the run in progress (or the last one) stands, kept in memory: a restart loses it.
type indexProgress struct {
	Phase        string          `json:"phase"`
	StartedAt    *time.Time      `json:"started_at,omitempty"`
	PhaseSeconds float64         `json:"phase_seconds"` // how long the current phase has run, by the server's clock, so a phone's clock does not matter
	ObjectsDone  int             `json:"objects_done"`
	ObjectsTotal int             `json:"objects_total"`
	BytesDone    int64           `json:"bytes_done"`
	BytesTotal   int64           `json:"bytes_total"`
	ThumbsDone   int             `json:"thumbs_done"`
	ThumbsTotal  int             `json:"thumbs_total"`
	Result       *library.Result `json:"result,omitempty"`
	Error        string          `json:"error,omitempty"`

	phaseAt time.Time
}

// progress is the Server's index progress and the lock that guards it.
type progress struct {
	mu sync.Mutex
	p  indexProgress
}

func (g *progress) active() bool {
	return g.p.Phase == _listing || g.p.Phase == _reading || g.p.Phase == _thumbnails
}

// update changes the progress under the lock; a new phase restarts the phase clock.
func (g *progress) update(now time.Time, f func(p *indexProgress)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	before := g.p.Phase
	f(&g.p)
	if g.p.Phase != before {
		g.p.phaseAt = now
	}
}

// snapshot returns a copy with the phase clock filled in.
func (g *progress) snapshot(now time.Time) indexProgress {
	g.mu.Lock()
	defer g.mu.Unlock()
	p := g.p
	if p.Phase == "" {
		return indexProgress{Phase: "idle"}
	}
	p.PhaseSeconds = now.Sub(p.phaseAt).Seconds()
	return p
}

// startIndex starts a run on the server's context and answers 202 with the progress. A run already going is left
// alone and its progress answered. The run, thumbnails included, holds the "indexing" count a folder move checks.
func (s *Server) startIndex(w http.ResponseWriter, _ *http.Request) error {
	store, err := s.store()
	if err != nil {
		return err
	}
	if _, err := s.begin(store); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusAccepted, s.prog.snapshot(s.Now()))
	return nil
}

// begin starts the run unless one is going, and says whether it started one.
func (s *Server) begin(store storage.Store) (bool, error) {
	s.prog.mu.Lock()
	defer s.prog.mu.Unlock()
	if s.prog.active() {
		return false, nil
	}
	s.indexing.Add(1) // before looking at the move jobs: a move that starts now sees this run and refuses
	if active, err := jobs.MoveActive(s.ctx, s.DB); err != nil {
		s.indexing.Add(-1)
		return false, err
	} else if active {
		s.indexing.Add(-1)
		return false, httpx.ErrConflict("Há uma pasta sendo movida. Espere ela terminar para sincronizar")
	}
	now := s.Now()
	s.prog.p = indexProgress{Phase: _listing, StartedAt: &now, phaseAt: now}
	s.bg.Add(1)
	go func() { // outlives the request on purpose: a locked phone or a closed tab must not stop it
		defer s.bg.Done()
		defer s.indexing.Add(-1)
		stop, looped := make(chan struct{}), make(chan struct{})
		go func() { defer close(looped); s.thumbsWhileReading(stop) }()
		res, err := library.Index(s.ctx, store, s.DB, func(r library.Reading) {
			s.prog.update(s.Now(), func(p *indexProgress) {
				p.Phase, p.ObjectsDone, p.ObjectsTotal, p.BytesDone, p.BytesTotal = _reading, r.Done, r.Total, r.DoneBytes, r.TotalBytes
			})
		})
		close(stop)
		<-looped // a run in hand finishes its thumbnails; the last Run below picks up the rest
		if err != nil {
			slog.ErrorContext(s.ctx, "index failed", "err", err)
			s.prog.update(s.Now(), func(p *indexProgress) {
				p.Phase, p.Error = _failed, "A indexação falhou. Veja o registro do servidor."
			})
			return
		}
		s.prog.update(s.Now(), func(p *indexProgress) { p.Phase, p.Result, p.ThumbsDone, p.ThumbsTotal = _thumbnails, &res, 0, 0 })
		s.thumbs.Run(s.ctx, func(done, total int) {
			s.prog.update(s.Now(), func(p *indexProgress) { p.ThumbsDone, p.ThumbsTotal = done, total })
		})
		s.prog.update(s.Now(), func(p *indexProgress) { p.Phase = _done })
	}()
	return true, nil
}

// indexStatus answers where the last run stands, or {"phase":"idle"} when the server has not run one yet.
func (s *Server) indexStatus(w http.ResponseWriter, _ *http.Request) error {
	httpx.WriteJSON(w, http.StatusOK, s.prog.snapshot(s.Now()))
	return nil
}

// thumbsWhileReading runs the thumbnails beside the reading, so the gallery fills in before the last object is
// read: a run and a pause, until stop closes or the server does. thumbs.Run serialises itself and takes only
// assets without a size, so no thumbnail is made twice, and what the reading adds after a run's listing is found by
// the next run. It uses the same two workers as the last phase. A run in hand always finishes its listing.
func (s *Server) thumbsWhileReading(stop <-chan struct{}) {
	wait := cmp.Or(s.thumbWait, _thumbWait)
	base := 0 // thumbnails of the runs already over
	for {
		s.thumbs.Run(s.ctx, func(done, total int) {
			s.prog.update(s.Now(), func(p *indexProgress) { p.ThumbsDone, p.ThumbsTotal = base+done, base+total })
		})
		s.prog.mu.Lock()
		base = s.prog.p.ThumbsDone
		s.prog.mu.Unlock()
		select {
		case <-stop:
			return
		case <-s.ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
