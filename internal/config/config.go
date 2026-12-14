// Package config reads the server settings from FOTOGRAFIA_* environment variables.
package config

import (
	"fmt"
	"strconv"
	"time"
)

// Config holds the server settings, read once at startup by Load.
type Config struct {
	Addr         string
	DBPath       string
	BackupDir    string
	BackupKeep   int
	Location     *time.Location
	CookieSecure bool
	Dev          bool
}

// Load reads the configuration from getenv (os.Getenv in production) and fails early on invalid values.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:      or(getenv("FOTOGRAFIA_ADDR"), "127.0.0.1:8003"),
		DBPath:    or(getenv("FOTOGRAFIA_DB_PATH"), "./data/fotografia.db"),
		BackupDir: or(getenv("FOTOGRAFIA_BACKUP_DIR"), "./data/backups"),
	}

	keep, err := strconv.Atoi(or(getenv("FOTOGRAFIA_BACKUP_KEEP"), "14"))
	if err != nil || keep < 1 {
		return Config{}, fmt.Errorf("invalid FOTOGRAFIA_BACKUP_KEEP: %q", getenv("FOTOGRAFIA_BACKUP_KEEP"))
	}
	c.BackupKeep = keep

	c.Location, err = time.LoadLocation(or(getenv("FOTOGRAFIA_TZ"), "America/Sao_Paulo"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid FOTOGRAFIA_TZ: %w", err)
	}
	if c.CookieSecure, err = parseBool("FOTOGRAFIA_COOKIE_SECURE", getenv, true); err != nil {
		return Config{}, err
	}
	if c.Dev, err = parseBool("FOTOGRAFIA_DEV", getenv, false); err != nil {
		return Config{}, err
	}
	return c, nil
}

// or returns v, or def when v is empty.
func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// parseBool reads the environment variable key as a boolean, returning def when it is unset.
func parseBool(key string, getenv func(string) string, def bool) (bool, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("invalid %s: %q", key, v)
	}
	return b, nil
}
