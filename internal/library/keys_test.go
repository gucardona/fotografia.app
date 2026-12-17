package library

import "testing"

func TestParseKey(t *testing.T) {
	tests := []struct {
		key  string
		want Parsed
		ok   bool
	}{
		{"2026/2026-09_Serra-Catarinense/2026-09-06_Serra-do-Rio-do-Rastro/01-Originals/DSC00001.ARW",
			Parsed{Year: "2026", Event: "Serra-Catarinense", Day: "06", Place: "Serra-do-Rio-do-Rastro", Sub: "01-Originals"}, true},
		{"2026/2026-09_Serra-Catarinense/2026-09-xx_Criciuma/02-Exports/a.jpg",
			Parsed{Year: "2026", Event: "Serra-Catarinense", Day: "xx", Place: "Criciuma", Sub: "02-Exports"}, true},
		{"2026/2026-12_Troca-Faixa-Preta-Gabi/a.jpg", Parsed{Year: "2026", Event: "Troca-Faixa-Preta-Gabi"}, true},
		{"2026/2026-12_Troca-Faixa-Preta-Gabi/02-Exports/a.jpg", Parsed{Year: "2026", Event: "Troca-Faixa-Preta-Gabi", Sub: "02-Exports"}, true},
		{"_presets/look.xmp", Parsed{Preset: true}, true},
		{"random/file.jpg", Parsed{}, false},
		{"file.jpg", Parsed{}, false},
		{"2025/2026-09_Evento/a.jpg", Parsed{}, false}, // the event's year differs from the year folder
		{"2026/2026-09_Evento/2026-09-06_Lugar/02-Exports/1-JPG/a.jpg",
			Parsed{Year: "2026", Event: "Evento", Day: "06", Place: "Lugar", Sub: "02-Exports/1-JPG"}, true},
		{"2026/2026-12_Troca/03-Videos/Editados/Quebra de telhas/a.mp4",
			Parsed{Year: "2026", Event: "Troca", Sub: "03-Videos/Editados/Quebra de telhas"}, true},
		{"2026/2026-09_Evento/", Parsed{}, false},
	}
	for _, tc := range tests {
		got, ok := ParseKey(tc.key)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseKey(%q) = %+v, %v; want %+v, %v", tc.key, got, ok, tc.want, tc.ok)
		}
	}
}

func TestDayOf(t *testing.T) {
	for key, want := range map[string]string{
		"2026/2026-09_Serra/2026-09-06_Rio/01-Originals/a.jpg": "2026-09-06",
		"2026/2026-09_Serra/2026-09-06_Rio/a.jpg":              "2026-09-06",
		"2026/2026-09_Serra/2026-09-xx_Rio/a.jpg":              "", // the day is unknown
		"2026/2026-09_Serra/2026-02-31_Rio/a.jpg":              "", // not a date
		"2026/2026-12_Evento/a.jpg":                            "", // an event without day folders
		"random/file.jpg":                                      "",
		"_presets/look.xmp":                                    "",
	} {
		if got := DayOf(key); got != want {
			t.Errorf("DayOf(%q) = %q, want %q", key, got, want)
		}
	}
}
