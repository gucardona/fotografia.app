// Package config reads the server settings from FOTOGRAFIA_* environment variables.
package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"fotografia/internal/storage"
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
	ThumbDir     string           // where the thumbnails are kept, next to the database
	B2           storage.S3Config // empty when no bucket is configured
}

// Load reads the configuration from getenv (os.Getenv in production) and fails early on invalid values.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:      or(getenv("FOTOGRAFIA_ADDR"), "127.0.0.1:8003"),
		DBPath:    or(getenv("FOTOGRAFIA_DB_PATH"), "./data/fotografia.db"),
		BackupDir: or(getenv("FOTOGRAFIA_BACKUP_DIR"), "./data/backups"),
	}

	c.ThumbDir = filepath.Join(filepath.Dir(c.DBPath), "thumbs")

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
	c.B2 = storage.S3Config{
		Endpoint: getenv("FOTOGRAFIA_B2_ENDPOINT"), Bucket: getenv("FOTOGRAFIA_B2_BUCKET"),
		KeyID: getenv("FOTOGRAFIA_B2_KEY_ID"), AppKey: getenv("FOTOGRAFIA_B2_APP_KEY"),
	}
	// either all four are set or none: a half-set bucket is a mistake to report at start, never a value to echo
	if set := c.B2.Endpoint != "" || c.B2.Bucket != "" || c.B2.KeyID != "" || c.B2.AppKey != ""; set &&
		(c.B2.Endpoint == "" || c.B2.Bucket == "" || c.B2.KeyID == "" || c.B2.AppKey == "") {
		return Config{}, errors.New("set all of FOTOGRAFIA_B2_ENDPOINT, FOTOGRAFIA_B2_BUCKET, FOTOGRAFIA_B2_KEY_ID and FOTOGRAFIA_B2_APP_KEY, or none")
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
