package config

import (
	"testing"
	_ "time/tzdata"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != "127.0.0.1:8003" || c.DBPath != "./data/fotografia.db" || c.BackupKeep != 14 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.Location.String() != "America/Sao_Paulo" || !c.CookieSecure || c.Dev {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadInvalid(t *testing.T) {
	for _, m := range []map[string]string{
		{"FOTOGRAFIA_BACKUP_KEEP": "0"},
		{"FOTOGRAFIA_BACKUP_KEEP": "x"},
		{"FOTOGRAFIA_TZ": "Marte/Base"},
		{"FOTOGRAFIA_COOKIE_SECURE": "talvez"},
		{"FOTOGRAFIA_DEV": "sim"},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("Load(%v) should fail", m)
		}
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{
		"FOTOGRAFIA_ADDR": "127.0.0.1:8003", "FOTOGRAFIA_COOKIE_SECURE": "false", "FOTOGRAFIA_DEV": "true", "FOTOGRAFIA_BACKUP_KEEP": "3",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != "127.0.0.1:8003" || c.CookieSecure || !c.Dev || c.BackupKeep != 3 {
		t.Fatalf("overrides ignored: %+v", c)
	}
}
