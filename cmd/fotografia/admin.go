package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"fotografia/internal/api/auth"
	"fotografia/internal/config"
	"fotografia/internal/db"
	"fotografia/internal/jobs"
	"fotografia/internal/library"
	"fotografia/internal/storage"
	"fotografia/internal/thumbs"
)

// maxPasswordInput caps what the command reads from stdin, far above any real password.
const maxPasswordInput = 1024

// runAdmin runs `fotografia admin <args>`: set-password or index.
func runAdmin(ctx context.Context, args []string, stdin io.Reader, getenv func(string) string) error {
	switch {
	case len(args) == 1 && args[0] == "set-password":
		return setPassword(ctx, stdin, getenv)
	case len(args) == 1 && args[0] == "index":
		return runIndex(ctx, getenv, false)
	case len(args) == 2 && args[0] == "index" && args[1] == "--retry-failed":
		return runIndex(ctx, getenv, true)
	}
	return errors.New("usage: fotografia admin set-password   (the password is read from stdin)\n       fotografia admin index [--retry-failed]   (lists the bucket into the library and makes the thumbnails; --retry-failed tries the failed ones again)")
}

// runIndex lists the bucket into the library, like POST /api/index, and prints what changed.
func runIndex(ctx context.Context, getenv func(string) string, retryFailed bool) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	if cfg.B2.Bucket == "" {
		return errors.New("the bucket is not configured: set the FOTOGRAFIA_B2_* variables")
	}
	store, err := storage.NewS3(cfg.B2)
	if err != nil {
		return err
	}
	d, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer d.Close() //nolint:errcheck // closing at exit, nothing left to do on failure
	if active, err := jobs.MoveActive(ctx, d); err != nil {
		return err
	} else if active {
		return errors.New("a folder move is queued or running: wait for it to finish before indexing")
	}
	svc := &thumbs.Service{Store: store, DB: d, Dir: cfg.ThumbDir}
	if retryFailed {
		n, err := svc.RetryFailed(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("retrying %d failed thumbnails\n", n)
	}
	res, err := library.Index(ctx, store, d, nil)
	if err != nil {
		return err
	}
	fmt.Printf("added %d, changed %d, hidden %d, moved %d, duplicates %d, failed %d\n", res.Added, res.Changed, res.Hidden, res.Moved, res.Duplicates, res.Failed)
	n := svc.Run(ctx, nil)
	fmt.Printf("thumbnails: %d assets handled\n", n)
	return nil
}

// setPassword reads the password from stdin (never from an argument or a flag, so it stays out of the shell history)
// and creates the admin or replaces its password.
func setPassword(ctx context.Context, stdin io.Reader, getenv func(string) string) error {
	if f, ok := stdin.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return errors.New("stdin is a terminal, which would echo the password; pipe it instead, e.g.\n" +
				"  read -rs P && printf '%s' \"$P\" | fotografia admin set-password")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, maxPasswordInput+1))
	if err != nil {
		return err
	}
	if len(raw) > maxPasswordInput {
		return fmt.Errorf("the password is too long (more than %d bytes)", maxPasswordInput)
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")

	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	d, err := db.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer d.Close() //nolint:errcheck // closing at exit, nothing left to do on failure
	if err := auth.SetAdminPassword(ctx, d, password); err != nil {
		return fmt.Errorf("password not set: %w", err)
	}
	return nil
}
