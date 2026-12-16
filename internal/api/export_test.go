package api

// HoldIndex makes the server believe an index run is in progress until the returned function is called.
func (s *Server) HoldIndex() func() { s.indexing.Add(1); return func() { s.indexing.Add(-1) } }
