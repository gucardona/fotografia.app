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
)

// maxPasswordInput caps what the command reads from stdin, far above any real password.
const maxPasswordInput = 1024

// runAdmin runs `fotografia admin <args>`. The only subcommand is set-password, which reads the password from stdin
// (never from an argument or a flag, so it stays out of the shell history) and creates the admin or replaces its password.
func runAdmin(ctx context.Context, args []string, stdin io.Reader, getenv func(string) string) error {
	if len(args) != 1 || args[0] != "set-password" {
		return errors.New("usage: fotografia admin set-password   (the password is read from stdin)")
	}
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
