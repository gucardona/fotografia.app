package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"fotografia/internal/api/auth"
	"fotografia/internal/config"
	"fotografia/internal/db"
)

// maxPasswordInput caps what the command reads from stdin, far above any real password.
const maxPasswordInput = 1024

// runAdmin runs `fotografia admin <args>`. The only subcommand is set-password, which reads the password from stdin
// (never from an argument or a flag, so it stays out of the shell history) and creates the admin or replaces its password.
func runAdmin(ctx context.Context, args []string, stdin io.Reader, getenv func(string) string) error {
	if len(args) != 1 || args[0] != "set-password" {
		return errors.New("usage: fotografia admin set-password   (the password is read from stdin)")
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, maxPasswordInput))
	if err != nil {
		return err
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
