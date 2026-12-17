package api

import "time"

// HoldIndex makes the server believe an index run is in progress until the returned function is called.
func (s *Server) HoldIndex() func() { s.indexing.Add(1); return func() { s.indexing.Add(-1) } }

// HoldStreams fills n of the places for public downloads until the returned function is called.
func (s *Server) HoldStreams(n int) func() {
	for range n {
		s.streams <- struct{}{}
	}
	return func() {
		for range n {
			<-s.streams
		}
	}
}

// HoldZips makes the address (as the limits see it) look like it has n ZIPs open.
func (s *Server) HoldZips(ip string, n int) func() {
	for range n {
		s.zips.take(ip)
	}
	return func() {
		for range n {
			s.zips.drop(ip)
		}
	}
}

// HoldRun makes the server believe a run is in its reading phase until the returned function ends it.
func (s *Server) HoldRun() func() {
	s.prog.update(time.Now(), func(p *indexProgress) { p.Phase = _reading })
	return func() { s.prog.update(time.Now(), func(p *indexProgress) { p.Phase = _done }) }
}

// SetThumbWait shortens the pause of the thumbnail loop that runs while the index reads.
func (s *Server) SetThumbWait(d time.Duration) { s.thumbWait = d }
