package api

import (
	"testing"
	"time"
)

func TestAutoIndexDueAt(t *testing.T) {
	sp, _ := time.LoadLocation("America/Sao_Paulo")
	at := func(s string) time.Time { v, err := time.Parse(time.RFC3339, s); must(t, err); return v }
	cases := []struct {
		name string
		s    autoIndexSettings
		now  string
		want bool
	}{
		{"off never", autoIndexSettings{Mode: "off"}, "2026-12-17T12:00:00Z", false},
		{"hourly, never ran", autoIndexSettings{Mode: "hourly"}, "2026-12-17T12:00:00Z", true},
		{"hourly, 54 min ago", autoIndexSettings{Mode: "hourly", Last: "2026-12-17T11:06:00Z"}, "2026-12-17T12:00:00Z", false},
		{"hourly, 55 min ago (slack)", autoIndexSettings{Mode: "hourly", Last: "2026-12-17T11:05:00Z"}, "2026-12-17T12:00:00Z", true},
		{"every6h, 5 h ago", autoIndexSettings{Mode: "every6h", Last: "2026-12-17T07:00:00Z"}, "2026-12-17T12:00:00Z", false},
		{"every6h, 5 h 55 min ago", autoIndexSettings{Mode: "every6h", Last: "2026-12-17T06:05:00Z"}, "2026-12-17T12:00:00Z", true},
		{"hourly, unreadable last", autoIndexSettings{Mode: "hourly", Last: "garbage"}, "2026-12-17T12:00:00Z", true},
		{"daily, before the hour (02:59 local)", autoIndexSettings{Mode: "daily", Hour: 3}, "2026-12-17T05:59:00Z", false},
		{"daily, at the hour (03:00 local)", autoIndexSettings{Mode: "daily", Hour: 3}, "2026-12-17T06:00:00Z", true},
		{"daily, after the hour, ran today local", autoIndexSettings{Mode: "daily", Hour: 3, Last: "2026-12-17T06:04:00Z"}, "2026-12-17T20:00:00Z", false},
		{"daily, ran yesterday", autoIndexSettings{Mode: "daily", Hour: 3, Last: "2026-12-16T06:04:00Z"}, "2026-12-17T06:00:00Z", true},
		{"daily, local date differs from UTC date", autoIndexSettings{Mode: "daily", Hour: 22, Last: "2026-12-17T01:30:00Z"}, "2026-12-17T01:30:00Z", false}, // 22:30 on the 16th local, already ran
		{"daily at 0, just after local midnight", autoIndexSettings{Mode: "daily", Hour: 0, Last: "2026-12-16T05:00:00Z"}, "2026-12-17T03:00:00Z", true},
	}
	for _, c := range cases {
		if got := c.s.dueAt(at(c.now), sp); got != c.want {
			t.Errorf("%s: due = %v, want %v", c.name, got, c.want)
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
