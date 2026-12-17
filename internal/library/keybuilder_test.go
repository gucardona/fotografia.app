package library

import (
	"errors"
	"strings"
	"testing"
)

func TestBuildKey(t *testing.T) {
	const ev, day = "2026-09_Serra-Catarinense", "2026-09-06"
	ok := []struct{ name, event, day, place, sub, file, want string }{
		{"plain", ev, day, "Rio-do-Rastro", "01-Originals", "DSC00123.ARW", "2026/2026-09_Serra-Catarinense/2026-09-06_Rio-do-Rastro/01-Originals/DSC00123.ARW"},
		{"new layout", ev, day, "Rio", "3-Videos", "C0001.MP4", "2026/2026-09_Serra-Catarinense/2026-09-06_Rio/3-Videos/C0001.MP4"},
		{"accents and spaces", "2026-09_Serra Catarinense", day, "Praia da Armação", "02-Exports", "Pôr do sol #1.JPG", "2026/2026-09_Serra-Catarinense/2026-09-06_Praia-da-Armacao/02-Exports/Por-do-sol-1.JPG"},
		{"unknown day", ev, "2026-09-xx", "Criciuma", "", "a.mp4", "2026/2026-09_Serra-Catarinense/2026-09-xx_Criciuma/a.mp4"},
		{"event only", ev, "", "", "", "a.png", "2026/2026-09_Serra-Catarinense/a.png"},
		{"dots and a leading slash", ev, day, "X", "", "/../..//etc/a..b.jpeg", "2026/2026-09_Serra-Catarinense/2026-09-06_X/a.b.jpeg"},
		{"double hyphen kept", ev, day, "X", "", "a--b.jpg", "2026/2026-09_Serra-Catarinense/2026-09-06_X/a--b.jpg"},
		{"windows path", ev, day, "X", "", `C:\fotos\a.heic`, "2026/2026-09_Serra-Catarinense/2026-09-06_X/a.heic"},
		{"case-insensitive extension", ev, day, "X", "", "a.PNG", "2026/2026-09_Serra-Catarinense/2026-09-06_X/a.PNG"},
	}
	for _, c := range ok {
		got, err := BuildKey("2026", c.event, c.day, c.place, c.sub, c.file)
		if err != nil || got != c.want {
			t.Errorf("%s: BuildKey = %q, %v; want %q", c.name, got, err, c.want)
		} else if _, parsed := ParseKey(got); !parsed || !strings.HasPrefix(got, "2026/2026-09_Serra-Catarinense/") {
			t.Errorf("%s: %q does not parse back under the chosen folder", c.name, got)
		}
	}

	// presets go under _presets/ and ignore the folder fields, even invalid ones
	for _, file := range []string{"Meu Preset.XmP", "/../Meu Preset.xmp"} {
		if got, err := BuildKey("", "", "", "", "", file); err != nil || got != "_presets/Meu-Preset."+file[len(file)-3:] {
			t.Errorf("preset %q: %q, %v", file, got, err)
		}
	}
	if got, _ := BuildKey("2026", ev, day, "X", "01-Originals", "a.xmp"); got != "_presets/a.xmp" {
		t.Errorf("preset with folder fields: %q", got)
	}
	if _, parsed := ParseKey("_presets/a.xmp"); !parsed {
		t.Error("a preset key does not parse")
	}

	bad := []struct{ name, year, event, day, place, sub, file, field, msg string }{
		{"type", "2026", ev, day, "X", "", "a.exe", "name", "Tipo de arquivo não aceito"},
		{"no extension", "2026", ev, day, "X", "", "README", "name", "Tipo de arquivo não aceito"},
		{"only dots", "2026", ev, day, "X", "", "../..", "name", "Tipo de arquivo não aceito"},
		{"300 characters", "2026", ev, day, "X", "", strings.Repeat("a", 296) + ".jpg", "name", "Nome do arquivo muito longo"},
		{"year", "26", ev, day, "X", "", "a.jpg", "year", "Ano inválido"},
		{"event", "2026", "Serra", day, "X", "", "a.jpg", "event", "Evento inválido"},
		{"event from another year", "2025", ev, day, "X", "", "a.jpg", "event", "Evento inválido"},
		{"empty event name", "2026", "2026-09_ ##", day, "X", "", "a.jpg", "event", "Evento inválido"},
		{"day", "2026", ev, "2026-02-31", "X", "", "a.jpg", "day", "Data inválida"},
		{"day from another year", "2026", ev, "2025-09-06", "X", "", "a.jpg", "day", "Data inválida"},
		{"day without place", "2026", ev, day, "", "", "a.jpg", "place", "Informe o local"},
		{"place without day", "2026", ev, "", "X", "", "a.jpg", "day", "Data inválida"},
		{"sub folder", "2026", ev, day, "X", "../..", "a.jpg", "sub", "Pasta inválida"},
	}
	for _, c := range bad {
		_, err := BuildKey(c.year, c.event, c.day, c.place, c.sub, c.file)
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != c.field || fe.Message != c.msg {
			t.Errorf("%s: err = %v, want field %q: %q", c.name, err, c.field, c.msg)
		}
	}
}

func TestCleanFolder(t *testing.T) {
	for p, want := range map[string]string{
		"2026/2026-09_Serra":                                  "2026/2026-09_Serra",
		"2026/2026-09_Serra/2026-09-06_Rio":                   "2026/2026-09_Serra/2026-09-06_Rio",
		"2026/2026-09_Serra/2026-09-xx_Rio/02-Exports":        "2026/2026-09_Serra/2026-09-xx_Rio/02-Exports",
		"2026/2026-09_Serra/01-Originals":                     "2026/2026-09_Serra/01-Originals",
		"2026/2026-09_Serra/1-Originals":                      "2026/2026-09_Serra/1-Originals",
		"2026/2026-09_Serra/2026-09-06_Rio/2-Exports":         "2026/2026-09_Serra/2026-09-06_Rio/2-Exports",
		"2026/2026-09_Serra Catarinense":                      "2026/2026-09_Serra-Catarinense", // sanitized, not refused
		"2026/2026-09_Praia da Armação/2026-09-06_Pôr do Sol": "2026/2026-09_Praia-da-Armacao/2026-09-06_Por-do-Sol",
		"2026":                            "", // a year is not movable
		"":                                "",
		"2026/2026-09_Serra/../2026-09_X": "",
		"2026/2026-09_Serra/2026-09-06_Rio/Outra": "", // not one of the sub folders
		"2026/2026-09_Serra/2-Exports/1-JPG":      "", // a nested sub folder is shown, but moves only with its event or day
		"2026/2026-09_Serra/2026-13-06_Rio":       "",
		"2025/2026-09_Serra":                      "", // the year must match the event
		"2026/2026-09_..":                         "",
		"_presets":                                "",
		"2026/2026-09_Serra/":                     "",
	} {
		if got, ok := CleanFolder(p); got != want || ok != (want != "") {
			t.Errorf("CleanFolder(%q) = %q, %v; want %q", p, got, ok, want)
		}
	}
}
