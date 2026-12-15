package thumbs

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// _timeout is how long one exiftool or ffmpeg run may take; a hung file never holds a worker for longer.
const _timeout = 2 * time.Minute

// run starts name with args (never through a shell: every argument is one argv entry) and returns its stdout.
// Callers only pass paths inside their own private directory, which are absolute and so never read as an option.
func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, _timeout)
	defer cancel()
	var out, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed program names and argv, no shell
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(tail(stderr.String())))
	}
	return out.Bytes(), nil
}

// tail keeps the last 300 bytes of a tool's message, enough to say what went wrong.
func tail(s string) string {
	if len(s) > 300 {
		return s[len(s)-300:]
	}
	return s
}
