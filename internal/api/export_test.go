package api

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
