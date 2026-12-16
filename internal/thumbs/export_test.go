package thumbs

import (
	"context"
	"io"
)

// SetGenerate replaces Generate in tests (to count or delay it).
func (s *Service) SetGenerate(f func(ctx context.Context, r io.Reader, mime string) (Result, error)) {
	s.gen = f
}
