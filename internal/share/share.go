// Package share holds what the public links are made of: the random token and its hash, the lookup that treats an
// unknown, a revoked and an expired link alike, the signed cookie that remembers a correct password, and the lock
// that slows password guessing. It knows nothing about HTTP.
package share

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TSLayout is how the table stores a moment: UTC, second precision.
const TSLayout = "2006-01-02T15:04:05Z"

// ErrNotFound is the one answer for a token that is unknown, revoked or expired.
var ErrNotFound = errors.New("share: not found")

// Share is a live link as the visitor routes need it. The token itself is never kept.
type Share struct {
	ID           int64
	TargetType   string // folder, album or asset
	TargetID     int64
	PasswordHash string // empty: no password
	CanDownload  string // none, jpeg or original
	StripGPS     bool
	ExpiresAt    time.Time // zero: never
}

// NewToken returns 32 random bytes as base64url, 43 characters.
func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system's random source failing is not something to run on
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Hash is what the table keeps of a token. The token has 256 bits of entropy, so a plain SHA-256 is enough, and
// looking the row up by the hash means no token is ever compared byte by byte.
func Hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// Resolve finds the live link of token. An unknown token, a revoked link and an expired one all do the same work
// (one lookup by hash) and return ErrNotFound.
func Resolve(ctx context.Context, db *sql.DB, now time.Time, token string) (Share, error) {
	var sh Share
	var pw, exp, revoked sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, target_type, target_id, password_hash, can_download, strip_gps, expires_at, revoked_at
		FROM shares WHERE token_hash = ?`, Hash(token)).Scan(&sh.ID, &sh.TargetType, &sh.TargetID, &pw, &sh.CanDownload, &sh.StripGPS, &exp, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNotFound
	} else if err != nil {
		return Share{}, err
	}
	sh.PasswordHash = pw.String
	if exp.Valid {
		if sh.ExpiresAt, err = time.Parse(TSLayout, exp.String); err != nil {
			return Share{}, err
		}
	}
	if revoked.Valid || (!sh.ExpiresAt.IsZero() && !now.Before(sh.ExpiresAt)) {
		return Share{}, ErrNotFound
	}
	return sh, nil
}

// _unlockFor is how long a correct password is remembered, unless the link ends sooner.
const _unlockFor = 12 * time.Hour

// UnlockUntil is when a password entered now stops being remembered.
func (s Share) UnlockUntil(now time.Time) time.Time {
	until := now.Add(_unlockFor)
	if !s.ExpiresAt.IsZero() && s.ExpiresAt.Before(until) {
		return s.ExpiresAt
	}
	return until
}

// mac signs "unlock|<id>|<expiry>" with the link's own password hash: a secret the visitor never sees, that is
// different for every link (a cookie cannot open another one) and that survives a restart.
func (s Share) mac(exp int64) []byte {
	m := hmac.New(sha256.New, []byte(s.PasswordHash))
	m.Write([]byte("unlock|" + strconv.FormatInt(s.ID, 10) + "|" + strconv.FormatInt(exp, 10)))
	return m.Sum(nil)
}

// UnlockValue is the cookie value that proves the password was entered: the expiry and its signature.
func (s Share) UnlockValue(until time.Time) string {
	exp := until.Unix()
	return strconv.FormatInt(exp, 10) + "." + base64.RawURLEncoding.EncodeToString(s.mac(exp))
}

// Unlocked reports whether v is a cookie value this link signed that has not expired.
func (s Share) Unlocked(v string, now time.Time) bool {
	e, sig, ok := strings.Cut(v, ".")
	exp, err := strconv.ParseInt(e, 10, 64)
	got, err2 := base64.RawURLEncoding.DecodeString(sig)
	return ok && s.PasswordHash != "" && err == nil && err2 == nil && now.Unix() < exp && hmac.Equal(got, s.mac(exp))
}

// Lock limits the failed passwords of a key (a link, an address): MaxFails of them inside LockFor lock the key
// for LockFor. Counts live in memory: they only matter for 15 minutes, and a restart that forgets them hands
// an attacker nothing but five more tries.
type Lock struct {
	Now func() time.Time
	mu  sync.Mutex
	m   map[string]*lockRec
}

// MaxFails and LockFor are the limit and the length of the lock.
const (
	MaxFails = 5
	LockFor  = 15 * time.Minute
)

type lockRec struct {
	fails        int
	first, until time.Time
}

// Locked returns how long the first locked key still has to wait, or 0 when none is locked.
func (l *Lock) Locked(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	var wait time.Duration
	for _, k := range keys {
		if r := l.m[k]; r != nil {
			wait = max(wait, r.until.Sub(l.Now()))
		}
	}
	return wait
}

// Fail records a wrong password against every key.
func (l *Lock) Fail(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.Now()
	if l.m == nil {
		l.m = map[string]*lockRec{}
	}
	if len(l.m) > 1000 { // shortcut: a sweep on growth, enough for a personal app; upgrade if the map ever stays large
		for k, r := range l.m {
			if now.Sub(r.first) >= LockFor && !now.Before(r.until) {
				delete(l.m, k)
			}
		}
	}
	for _, k := range keys {
		r := l.m[k]
		if r == nil || now.Sub(r.first) >= LockFor {
			r = &lockRec{first: now}
			l.m[k] = r
		}
		if r.fails++; r.fails >= MaxFails {
			r.until = now.Add(LockFor)
		}
	}
}
