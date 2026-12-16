package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// adminKey is the value of users.email for the one admin row. The frozen schema has no spare column for
// "this is the admin", so the identity column holds this fixed value and the app never shows it as an address.
const adminKey = "admin"

// adminName is the display name of the admin row (users.name is NOT NULL).
const adminName = "Admin"

// minPasswordLen is the shortest admin password, in characters.
const minPasswordLen = 12

// SetAdminPassword hashes password with bcrypt and creates the admin row or replaces its hash.
// Replacing it also ends every session, so a stolen cookie dies with the old password.
func SetAdminPassword(ctx context.Context, db *sql.DB, password string) error {
	if utf8.RuneCountInString(password) < minPasswordLen {
		return fmt.Errorf("the password must have at least %d characters", minPasswordLen)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		if errors.Is(err, bcrypt.ErrPasswordTooLong) {
			return errors.New("the password must have at most 72 bytes")
		}
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op once committed
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO users (name, email, password_hash) VALUES (?, ?, ?)
		 ON CONFLICT(email) DO UPDATE SET password_hash = excluded.password_hash`,
		adminName, adminKey, string(hash)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	return tx.Commit()
}
