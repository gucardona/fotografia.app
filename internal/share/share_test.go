package share_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"fotografia/internal/db"
	"fotografia/internal/share"
	"fotografia/internal/testutil"
)

func TestTokenIs32RandomBytesAndOnlyItsHashIsKept(t *testing.T) {
	a, b := share.NewToken(), share.NewToken()
	if len(a) != 43 || a == b || len(share.Hash(a)) != 32 || string(share.Hash(a)) == a {
		t.Fatalf("token %q, %q", a, b)
	}
}

func open(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestResolveAnswersTheSameForUnknownRevokedAndExpired(t *testing.T) {
	d := open(t)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	ins := func(token, exp, revoked any) {
		if _, err := d.Exec(`INSERT INTO shares (token_hash, target_type, target_id, expires_at, revoked_at, created_at) VALUES (?, 'folder', 1, ?, ?, 't')`, share.Hash(token.(string)), exp, revoked); err != nil {
			t.Fatal(err)
		}
	}
	ins("live", "2026-12-16T12:00:01Z", nil)
	ins("forever", nil, nil)
	ins("expired", "2026-12-16T12:00:00Z", nil) // the second it ends, it is gone
	ins("revoked", nil, "2026-12-01T00:00:00Z")
	for _, ok := range []string{"live", "forever"} {
		if sh, err := share.Resolve(t.Context(), d, now, ok); err != nil || sh.TargetType != "folder" {
			t.Errorf("%s: %+v, %v", ok, sh, err)
		}
	}
	for _, bad := range []string{"expired", "revoked", "unknown", ""} {
		if _, err := share.Resolve(t.Context(), d, now, bad); !errors.Is(err, share.ErrNotFound) {
			t.Errorf("%q: err = %v, want ErrNotFound", bad, err)
		}
	}
}

func TestUnlockValueBelongsToOneLinkAndItsExpiry(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	a := share.Share{ID: 1, PasswordHash: "hash-a"}
	b := share.Share{ID: 2, PasswordHash: "hash-b"}
	v := a.UnlockValue(now.Add(time.Hour))
	if !a.Unlocked(v, now) {
		t.Fatal("its own cookie must pass")
	}
	if b.Unlocked(v, now) || (share.Share{ID: 2, PasswordHash: "hash-a"}).Unlocked(v, now) {
		t.Error("a cookie of another link passed")
	}
	if a.Unlocked(v, now.Add(time.Hour)) {
		t.Error("an expired cookie passed")
	}
	for _, bad := range []string{"", "x", ".", v + "A", "9999999999." + v[len("0."):], "1.2.3"} {
		if a.Unlocked(bad, now) {
			t.Errorf("%q passed", bad)
		}
	}
	if (share.Share{ID: 1}).Unlocked(v, now) {
		t.Error("a link with no password has nothing to unlock")
	}
	ends := now.Add(time.Hour)
	if got := (share.Share{ExpiresAt: ends}).UnlockUntil(now); !got.Equal(ends) {
		t.Errorf("until = %v, want the link's end", got)
	}
	if got := (share.Share{}).UnlockUntil(now); !got.Equal(now.Add(12 * time.Hour)) {
		t.Errorf("until = %v, want 12 h", got)
	}
}

func TestLockLocksAfterFiveFailuresForFifteenMinutes(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	l := &share.Lock{Now: func() time.Time { return now }}
	for range 4 {
		l.Fail("ip:1", "link:a")
	}
	if l.Locked("ip:1", "link:a") != 0 {
		t.Fatal("locked after four")
	}
	l.Fail("ip:1", "link:a")
	if got := l.Locked("ip:2", "link:a"); got != 15*time.Minute { // the link is locked for everyone
		t.Errorf("link wait = %v", got)
	}
	if got := l.Locked("ip:1", "link:b"); got != 15*time.Minute { // the address is locked for every link
		t.Errorf("ip wait = %v", got)
	}
	if l.Locked("ip:2", "link:b") != 0 {
		t.Error("unrelated keys are locked")
	}
	now = now.Add(15*time.Minute + time.Second)
	if l.Locked("ip:1", "link:a") != 0 {
		t.Error("still locked after 15 minutes")
	}
	l.Fail("ip:1") // the count started again
	if l.Locked("ip:1") != 0 {
		t.Error("one failure after the lock locks again")
	}
}
