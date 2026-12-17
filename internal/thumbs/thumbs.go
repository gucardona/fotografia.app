// Package thumbs makes the two JPEG sizes of a photo or video, reads its EXIF once and keeps the files on disk.
// It shells out to exiftool (metadata, the preview inside a raw file), heif-convert (HEIC) and ffmpeg (decoding, scaling, video frames).
package thumbs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // registers the decoder for image.DecodeConfig
	"io"
	"log/slog"
	"mime"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"fotografia/internal/library"
	"fotografia/internal/storage"
)

// _wallLayout is the camera's wall-clock time as stored in taken_at; with an offset the layout adds "-07:00".
const _wallLayout = "2006-01-02T15:04:05"

// takenString writes a time as stored in taken_at: the camera's wall clock as written, with the offset when the
// camera recorded one and without any "Z" or zone when it did not (the zone is unknown).
func takenString(t time.Time) string {
	if t.Location() == time.UTC {
		return t.Format(_wallLayout)
	}
	return t.Format(_wallLayout + "-07:00")
}

// Sizes maps a size name to the length of the long edge in pixels. Nothing is ever scaled up.
var Sizes = map[string]int{"small": 480, "large": 1920}

// ErrNoThumb means the asset has no thumbnail to serve: it is unknown, in the trash, not a photo or video, or its
// thumbnail failed.
var ErrNoThumb = errors.New("no thumbnail")

// _workers is how many assets are processed at once.
const _workers = 2

// Result is what Generate makes of one file. Width and Height are those of the large preview.
type Result struct {
	Small, Large  []byte
	Width, Height int
	TakenAt       time.Time // zero when the file has no date
	EXIF          map[string]string
	Rating        *int   // the stars in the file's own XMP; nil when it has none
	Label         string // the color label in the file's own XMP
}

// _exifTags is the allow-list of tags kept in exif_json. GPS stays (it is stripped only when sharing); the "#"
// asks exiftool for decimal degrees.
var _exifTags = []string{"Make", "Model", "LensModel", "ISO", "FNumber", "ExposureTime", "FocalLength", "GPSLatitude#", "GPSLongitude#"}

// _transpose maps the EXIF orientation to the ffmpeg filters that make the picture upright.
var _transpose = map[string]string{"2": "hflip,", "3": "hflip,vflip,", "4": "vflip,", "5": "transpose=0,", "6": "transpose=1,", "7": "transpose=3,", "8": "transpose=2,"}

// MimeOf guesses the type of a bucket key from its extension (the formats the library holds).
func MimeOf(key string) string {
	switch ext := strings.ToLower(path.Ext(key)); ext {
	case ".arw":
		return "image/x-sony-arw"
	case ".heic":
		return "image/heic"
	case ".mov":
		return "video/quicktime"
	default:
		return mime.TypeByExtension(ext)
	}
}

// Generate reads the file once and returns its two JPEG sizes, the date it was taken and its EXIF. mime picks the
// way in: a raw file gives its embedded preview (exiftool), a video its frame at about 1 s (ffmpeg), a HEIC file is first converted to JPEG (heif-convert), anything else
// is decoded by ffmpeg. The file is copied into a private temporary directory that is removed before returning.
func Generate(ctx context.Context, r io.Reader, mime string) (res Result, err error) {
	dir, err := os.MkdirTemp("", "fotografia-thumbs-") // mode 0700
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(dir) //nolint:errcheck // temporary files; nothing to do if the removal fails
	raw := strings.Contains(mime, "arw")
	suffix := ""
	if raw {
		suffix = ".arw" // exiftool tells raw files from plain TIFF by the extension
	}
	f, err := os.CreateTemp(dir, "original-*"+suffix)
	if err != nil {
		return res, err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return res, err
	}
	src := f.Name() // absolute, so no tool reads it as an option

	meta, err := readMeta(ctx, src)
	if err != nil {
		return res, err
	}
	res.EXIF, res.TakenAt, res.Rating, res.Label = meta.exif, meta.takenAt, meta.rating, meta.label

	video := strings.HasPrefix(mime, "video/")
	if raw { // the raw data is no picture; its preview is
		preview, err := run(ctx, "exiftool", "-b", "-PreviewImage", "--", src)
		if err != nil {
			return res, err
		}
		if len(preview) == 0 {
			return res, fileError{errors.New("no preview in the raw file")}
		}
		if src = filepath.Join(dir, "preview.jpg"); os.WriteFile(src, preview, 0o600) != nil {
			return res, errors.New("cannot write the preview")
		}
	}
	orientation := meta.orientation
	if strings.Contains(mime, "heic") { // ffmpeg cannot decode HEIC; libheif can, and it applies the rotation itself
		jpg := filepath.Join(dir, "heic.jpg")
		if _, err := run(ctx, "heif-convert", "-q", "92", "--", src, jpg); err != nil {
			if errors.Is(err, exec.ErrNotFound) {
				return res, errors.New("heif-convert not installed (apt-get install libheif-examples libheif-plugin-libde265)")
			}
			return res, err
		}
		src, orientation = jpg, ""
	}
	large := filepath.Join(dir, "large.jpg")
	if err := frame(ctx, src, large, Sizes["large"], video, orientation); err != nil {
		return res, err
	}
	small := filepath.Join(dir, "small.jpg")
	if err := frame(ctx, large, small, Sizes["small"], false, ""); err != nil {
		return res, err
	}
	// both files are in our private temporary directory
	res.Large, err = os.ReadFile(large) //nolint:gosec // see above
	if err != nil {
		return res, err
	}
	if res.Small, err = os.ReadFile(small); err != nil { //nolint:gosec // see above
		return res, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(res.Large))
	if err != nil {
		return res, fileError{err}
	}
	res.Width, res.Height = cfg.Width, cfg.Height
	return res, nil
}

// frame writes one JPEG of src to dst with the long edge at most edge pixels. A video gives the frame at 1 s, or
// the first frame when the clip is shorter than that. orientation is the EXIF value to undo, "" for none.
func frame(ctx context.Context, src, dst string, edge int, video bool, orientation string) error {
	e := strconv.Itoa(edge)
	// commas inside the filter expressions are escaped for ffmpeg's filter parser, not for a shell (there is none)
	vf := _transpose[orientation] + `scale=w=if(gt(iw\,ih)\,min(` + e + `\,iw)\,-2):h=if(gt(iw\,ih)\,-2\,min(` + e + `\,ih)),format=yuvj420p`
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-protocol_whitelist", "file"}
	if !video {
		args = append(args, "-noautorotate") // the orientation is applied above; newer ffmpeg would also do it
	}
	tail := []string{"-i", src, "-frames:v", "1", "-vf", vf, "-q:v", "3", dst}
	if video {
		if _, err := run(ctx, "ffmpeg", append(append(args, "-ss", "1"), tail...)...); err == nil {
			if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
				return nil
			}
		}
		// shorter than 1 s: ffmpeg writes nothing; take the first frame
	}
	_, err := run(ctx, "ffmpeg", append(args, tail...)...)
	return err
}

// meta is what exiftool reports about the original.
type meta struct {
	exif        map[string]string
	takenAt     time.Time
	orientation string
	rating      *int
	label       string
}

// readMeta runs exiftool once for the allow-listed tags, the date and the orientation.
func readMeta(ctx context.Context, src string) (m meta, err error) {
	args := []string{"-j", "-d", "%Y-%m-%dT%H:%M:%S", "-DateTimeOriginal", "-OffsetTimeOriginal", "-CreateDate", "-Orientation#", "-XMP-xmp:Rating", "-XMP-xmp:Label"}
	for _, t := range _exifTags {
		args = append(args, "-"+t)
	}
	out, err := run(ctx, "exiftool", append(args, "--", src)...)
	if err != nil {
		return m, err
	}
	var all []map[string]any
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	if err := dec.Decode(&all); err != nil || len(all) != 1 {
		return m, fileError{fmt.Errorf("exiftool output: %v", err)}
	}
	tags := map[string]string{}
	for k, v := range all[0] {
		tags[k] = fmt.Sprint(v)
	}
	m.exif = map[string]string{}
	for _, t := range _exifTags {
		if v, ok := tags[strings.TrimSuffix(t, "#")]; ok && v != "" {
			m.exif[strings.TrimSuffix(t, "#")] = v
		}
	}
	// EXIF dates are the camera's wall clock. Without OffsetTimeOriginal the time keeps no zone (UTC is only a
	// placeholder; takenString writes it without a "Z"); with it, the time carries the offset.
	for _, k := range []string{"DateTimeOriginal", "CreateDate"} {
		t, err := time.Parse(_wallLayout, tags[k])
		if err != nil || !m.takenAt.IsZero() {
			continue
		}
		m.takenAt = t
		if off, err := time.Parse("-07:00", tags["OffsetTimeOriginal"]); err == nil && k == "DateTimeOriginal" {
			_, secs := off.Zone()
			m.takenAt = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.FixedZone("", secs))
		}
	}
	m.orientation = tags["Orientation"]
	if n, err := strconv.Atoi(tags["Rating"]); err == nil && n >= 0 && n <= 5 {
		m.rating = &n
	}
	m.label = tags["Label"]
	return m, nil
}

// Service makes the thumbnails of the library's assets and keeps them in Dir as <id>/<size>.jpg. Store may be
// nil (no bucket configured): then only files already on disk are served.
type Service struct {
	Store storage.Store
	DB    *sql.DB
	Dir   string
	Log   *slog.Logger
	mu    sync.Mutex // one Run at a time

	gen      func(context.Context, io.Reader, string) (Result, error) // Generate; replaced in tests
	semOnce  sync.Once
	sem      chan struct{}           // the _workers slots shared by Run and Ensure
	imu      sync.Mutex              // guards inflight
	inflight map[int64]chan struct{} // ids being regenerated by Ensure, closed when done
}

// slots returns the semaphore that limits every generation, from Run or Ensure, to _workers at once.
func (s *Service) slots() chan struct{} {
	s.semOnce.Do(func() { s.sem = make(chan struct{}, _workers) })
	return s.sem
}

// RetryFailed clears thumb_failed on every asset, so the next Run tries them again (a new tool, for example,
// can make files that failed before). It returns how many assets were cleared.
func (s *Service) RetryFailed(ctx context.Context) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `UPDATE assets SET thumb_failed = 0 WHERE thumb_failed = 1`)
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

// Run makes the thumbnails of every live photo or video that has none and has not failed, with two workers, and
// returns how many assets it handled. An asset whose file cannot be decoded is marked thumb_failed and left alone
// from then on (see RetryFailed); an asset that fails for any other reason (storage, disk, a cancelled ctx) is
// left as it was and tried again by the next Run. The CLI and the server each serialise their own runs, so running
// both at once repeats some work, harmlessly. progress, when not nil, gets (0, total) once the assets are listed
// and (done, total) after each one is handled.
func (s *Service) Run(ctx context.Context, progress func(done, total int)) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM assets WHERE kind IN ('photo','video') AND width IS NULL
		AND thumb_failed = 0 AND hidden = 0 AND deleted_at IS NULL ORDER BY id`)
	if err != nil {
		s.log().Error("thumbnails: listing assets", "err", err)
		return 0
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()

	var mu sync.Mutex
	done := 0
	report := func(add int) {
		if progress != nil {
			mu.Lock()
			done += add
			progress(done, len(ids))
			mu.Unlock()
		}
	}
	report(0)
	work := make(chan int64)
	var wg sync.WaitGroup
	for range _workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range work {
				_ = s.make(ctx, id)
				report(1)
			}
		}()
	}
	fed := 0
feed:
	for _, id := range ids {
		select {
		case work <- id:
			fed++
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	wg.Wait()
	return fed
}

// Ensure returns the path of the asset's thumbnail. Only an asset that was made before (width set), is in the
// library and not in the trash is served; when its file is gone from disk it is made again, once at a time per id
// and within the same _workers slots as Run. ErrNoThumb means there is nothing to serve (an asset not made yet
// is the job's, not a request's).
func (s *Service) Ensure(ctx context.Context, id int64, size string) (string, error) {
	return s.ensure(ctx, id, size, false)
}

// EnsureTrashed is Ensure for the trash screen: it serves only an asset that is in the trash.
func (s *Service) EnsureTrashed(ctx context.Context, id int64, size string) (string, error) {
	return s.ensure(ctx, id, size, true)
}

func (s *Service) ensure(ctx context.Context, id int64, size string, trashed bool) (string, error) {
	if _, ok := Sizes[size]; !ok {
		return "", ErrNoThumb
	}
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM assets WHERE id = ? AND kind IN ('photo','video') AND width IS NOT NULL
		AND thumb_failed = 0 AND hidden = 0 AND (deleted_at IS NOT NULL) = ?`, id, trashed).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoThumb
	} else if err != nil {
		return "", err
	}
	p := filepath.Join(s.Dir, strconv.FormatInt(id, 10), size+".jpg")
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if s.Store == nil {
		return "", ErrNoThumb
	}
	return p, s.regenerate(ctx, id, p)
}

// regenerate makes the thumbnails of id unless another request is already doing it, in which case it waits for
// that one and answers from the file it leaves.
func (s *Service) regenerate(ctx context.Context, id int64, p string) error {
	s.imu.Lock()
	if s.inflight == nil {
		s.inflight = map[int64]chan struct{}{}
	}
	if ch, ok := s.inflight[id]; ok {
		s.imu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, err := os.Stat(p); err != nil {
			return ErrNoThumb
		}
		return nil
	}
	ch := make(chan struct{})
	s.inflight[id] = ch
	s.imu.Unlock()
	defer func() {
		s.imu.Lock()
		delete(s.inflight, id)
		s.imu.Unlock()
		close(ch)
	}()
	err := s.make(ctx, id)
	var fe fileError
	if errors.As(err, &fe) {
		return fmt.Errorf("%w: %v", ErrNoThumb, err)
	}
	return err
}

// make downloads the original, generates and stores the thumbnails and records the metadata. A failure marks the
// asset thumb_failed only when the error is about the file (fileError) and the context is alive: storage, disk,
// a killed tool and cancellation leave it untouched, to be tried again. It takes one of the _workers slots and
// never panics.
func (s *Service) make(ctx context.Context, id int64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
		var fe fileError
		if err != nil && ctx.Err() == nil {
			s.log().Error("thumbnail failed", "asset", id, "err", err)
			if errors.As(err, &fe) {
				_, _ = s.DB.ExecContext(context.WithoutCancel(ctx), `UPDATE assets SET thumb_failed = 1 WHERE id = ?`, id)
			}
		}
	}()
	select {
	case s.slots() <- struct{}{}:
		defer func() { <-s.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	var key string
	if err = s.DB.QueryRowContext(ctx, `SELECT key FROM assets WHERE id = ?`, id).Scan(&key); err != nil {
		return err
	}
	rc, err := s.Store.Get(ctx, key)
	if err != nil {
		return err
	}
	defer rc.Close() //nolint:errcheck // read-only
	mt := MimeOf(key)
	gen := s.gen
	if gen == nil {
		gen = Generate
	}
	res, err := gen(ctx, rc, mt)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.Dir, strconv.FormatInt(id, 10))
	if err = os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	for name, b := range map[string][]byte{"small": res.Small, "large": res.Large} {
		if err = writeAtomic(filepath.Join(dir, name+".jpg"), b); err != nil {
			return err
		}
	}
	var taken, exif any
	if !res.TakenAt.IsZero() {
		taken = takenString(res.TakenAt)
	}
	if len(res.EXIF) > 0 {
		j, _ := json.Marshal(res.EXIF)
		exif = string(j)
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE assets SET width = ?, height = ?, taken_at = ?, exif_json = ?,
		mime = CASE WHEN mime = '' THEN ? ELSE mime END, thumb_failed = 0,
		day = COALESCE(substr(?, 1, 10), NULLIF(?, '')),
		rating = COALESCE(rating, ?), label = COALESCE(label, NULLIF(?, '')) WHERE id = ?`, res.Width, res.Height, taken, exif, mt, taken, library.DayOf(key), res.Rating, res.Label, id)
	return err
}

// writeAtomic writes through a temporary file and a rename, so a reader never sees half a thumbnail.
func writeAtomic(p string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(p), "tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// log returns the logger, or the default one when none is set.
func (s *Service) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}
