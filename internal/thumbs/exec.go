package thumbs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// _timeout is how long one exiftool or ffmpeg run may take; a hung file never holds a worker for longer.
const _timeout = 2 * time.Minute

// _maxOutput caps what a tool may print on stdout (the biggest legitimate output is a raw file's preview).
const _maxOutput = 32 << 20

// fileError marks a failure that is about the file itself (the tool rejected it, it has no preview, it does not
// decode). Only these make an asset thumb_failed; storage, disk, timeouts and cancellation are retried later.
type fileError struct{ error }

// Unwrap returns the underlying error.
func (e fileError) Unwrap() error { return e.error }

// capBuf keeps at most _maxOutput bytes and remembers that more came, still draining the pipe so the tool ends.
type capBuf struct {
	buf  bytes.Buffer
	over bool
}

// Write stores p unless the cap was reached.
func (c *capBuf) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > _maxOutput {
		c.over = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

// run starts name with args (never through a shell: every argument is one argv entry) and returns its stdout.
// Callers only pass paths inside their own private directory, which are absolute and so never read as an option.
// A tool that exits with a status, or prints too much, gives a fileError; a tool that cannot start, is killed
// by a signal (timeout, cancellation) or runs under a cancelled ctx gives a plain error.
func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, _timeout)
	defer cancel()
	var out capBuf
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed program names and argv, no shell
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		err = fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(tail(stderr.String())))
		var ee *exec.ExitError
		if ctx.Err() == nil && errors.As(err, &ee) && ee.ExitCode() >= 0 {
			return nil, fileError{err}
		}
		return nil, err
	}
	if out.over {
		return nil, fileError{fmt.Errorf("%s: output over %d bytes", name, _maxOutput)}
	}
	return out.buf.Bytes(), nil
}

// tail keeps the last 300 bytes of a tool's message, enough to say what went wrong.
func tail(s string) string {
	if len(s) > 300 {
		return s[len(s)-300:]
	}
	return s
}
