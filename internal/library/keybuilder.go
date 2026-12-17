package library

import (
	"context"
	"database/sql"
	"path"
	"regexp"
	"strings"
	"time"
)

// FieldError is a refused input, tied to the form field it came from so the API can answer with a field error.
type FieldError struct{ Field, Message string }

// Error returns the message.
func (e *FieldError) Error() string { return e.Field + ": " + e.Message }

var (
	_yearPattern  = regexp.MustCompile(`^\d{4}$`)
	_eventPattern = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])_(.*)$`)
	_dayPattern   = regexp.MustCompile(`^(\d{4})-(0[1-9]|1[0-2])-(\d{2}|xx)$`)
	_slugDrop     = regexp.MustCompile(`[^A-Za-z0-9-]+`)
	_nameDrop     = regexp.MustCompile(`[^A-Za-z0-9._()-]+`)
	_hyphens      = regexp.MustCompile(`-{2,}`)
	_dots         = regexp.MustCompile(`\.{2,}`)
	// accents folds the pt-BR letters; anything else non-ASCII is dropped by the patterns above.
	_accents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i", "ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ú", "u", "ù", "u", "û", "u", "ü", "u",
		"ç", "c", "ñ", "n", "Á", "A", "À", "A", "Â", "A", "Ã", "A", "É", "E", "Ê", "E", "Í", "I", "Ó", "O", "Ô", "O", "Õ", "O", "Ú", "U", "Ü", "U", "Ç", "C")
)

// _extensions are the file types the app accepts, lower case.
var _extensions = map[string]bool{".arw": true, ".jpeg": true, ".jpg": true, ".heic": true, ".png": true, ".mp4": true, ".mov": true, ".xmp": true}

// _maxName is the longest file name kept, so the whole key stays far below the 1024 bytes S3 allows.
const _maxName = 150

// slug turns free text into a folder name part: accents folded, spaces as hyphens, only letters, digits and hyphens.
func slug(s string) string {
	s = _slugDrop.ReplaceAllString(strings.Join(strings.Fields(_accents.Replace(s)), "-"), "")
	return strings.Trim(_hyphens.ReplaceAllString(s, "-"), "-")
}

// BuildKey builds the bucket key <year>/<YYYY-MM>_<Event>/[<YYYY-MM-DD>_<Place>/][<sub>/]<filename> from form fields,
// never from a raw key. event is "<YYYY-MM>_<name>", day is "<YYYY-MM-DD>" or "<YYYY-MM>-xx" (unknown) or empty for an
// event without day folders (then place is empty too), sub is "", "1-Originals", "2-Exports", "3-Videos", or the older "01-Originals" or "02-Exports". Names are
// sanitized (accents folded, spaces as hyphens, "#", "..", directories dropped); a field that cannot be made valid
// is refused with a *FieldError. The result always starts with the event folder, except an .xmp preset, which goes to _presets/<name> and ignores
// the folder fields.
func BuildKey(year, event, day, place, sub, filename string) (string, error) {
	name := cleanName(filename)
	if strings.EqualFold(path.Ext(name), ".xmp") {
		if len(name) > _maxName {
			return "", &FieldError{"name", "Nome do arquivo muito longo"}
		}
		return "_presets/" + name, nil // presets live under one prefix whatever the folder fields say
	}
	if !_yearPattern.MatchString(year) {
		return "", &FieldError{"year", "Ano inválido"}
	}
	em := _eventPattern.FindStringSubmatch(event)
	if em == nil || em[1] != year || slug(em[3]) == "" || len(em[3]) > 80 {
		return "", &FieldError{"event", "Evento inválido"}
	}
	dir := year + "/" + em[1] + "-" + em[2] + "_" + slug(em[3])
	if day != "" || place != "" {
		dm := _dayPattern.FindStringSubmatch(day)
		if dm == nil || dm[1] != year || (dm[3] != "xx" && !validDay(day)) {
			return "", &FieldError{"day", "Data inválida"}
		}
		if slug(place) == "" || len(place) > 80 {
			return "", &FieldError{"place", "Informe o local"}
		}
		dir += "/" + day + "_" + slug(place)
	}
	switch sub {
	case "":
	case "1-Originals", "2-Exports", "3-Videos", "01-Originals", "02-Exports": // the older names stay for the existing folders
		dir += "/" + sub
	default:
		return "", &FieldError{"sub", "Pasta inválida"}
	}
	if !_extensions[strings.ToLower(path.Ext(name))] {
		return "", &FieldError{"name", "Tipo de arquivo não aceito"}
	}
	if len(name) > _maxName {
		return "", &FieldError{"name", "Nome do arquivo muito longo"}
	}
	return dir + "/" + name, nil
}

// cleanName is the file name without directories, with accents folded, spaces as hyphens and only safe characters.
func cleanName(filename string) string {
	name := path.Base(strings.ReplaceAll(filename, `\`, "/"))
	name = _accents.Replace(strings.Join(strings.Fields(name), "-"))
	return strings.Trim(_dots.ReplaceAllString(_nameDrop.ReplaceAllString(name, ""), "."), ".")
}

// validDay reports whether s is a real calendar date.
func validDay(s string) bool { _, err := time.Parse("2006-01-02", s); return err == nil }

// CleanFolder returns the folder prefix p as BuildKey would write it (names sanitized: accents folded, spaces as
// hyphens), or false when p is not a folder of the bucket layout. Folder moves go through it, so a rename cannot
// leave the layout.
func CleanFolder(p string) (string, bool) {
	const probe = "/x.jpg"
	pr, ok := ParseKey(p + probe)
	if !ok || pr.Preset {
		return "", false
	}
	parts := strings.Split(p, "/")
	day := ""
	if pr.Day != "" {
		day = parts[2][:10] // "YYYY-MM-DD_Place" or "YYYY-MM-xx_Place"
	}
	k, err := BuildKey(pr.Year, parts[1], day, pr.Place, pr.Sub, "x.jpg")
	if err != nil {
		return "", false
	}
	return strings.TrimSuffix(k, probe), true
}

// EnsureFolder makes the folder row for prefix p and its parents when missing, and returns its id.
func EnsureFolder(ctx context.Context, db *sql.DB, p string) (int64, error) {
	return ensureFolder(ctx, db, map[string]int64{}, p)
}
