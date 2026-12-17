package thumbs_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	_ "image/jpeg" // registers the decoder for image.DecodeConfig
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"fotografia/internal/db"
	"fotografia/internal/library"
	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
	"fotografia/internal/testutil"
	"fotografia/internal/thumbs"
)

// fixture reads a file of testdata.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name)) //nolint:gosec // fixed fixture names
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// size returns the dimensions of a JPEG.
func size(t *testing.T, b []byte) (w, h int) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" {
		t.Fatalf("not a JPEG: %v (%s)", err, format)
	}
	return cfg.Width, cfg.Height
}

func TestGenerateJPEGReturnsBothSizesTakenAtAndEXIF(t *testing.T) {
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "photo.jpg")), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, res.Small); w != 480 || h != 360 {
		t.Errorf("small is %dx%d, want 480x360", w, h)
	}
	if w, h := size(t, res.Large); w != 640 || h != 480 {
		t.Errorf("large is %dx%d, want 640x480 (never upscaled)", w, h)
	}
	if res.Width != 640 || res.Height != 480 {
		t.Errorf("size %dx%d, want 640x480", res.Width, res.Height)
	}
	if want := time.Date(2024, 5, 17, 14, 30, 5, 0, time.UTC); !res.TakenAt.Equal(want) {
		t.Errorf("TakenAt = %v, want %v", res.TakenAt, want)
	}
	for k, want := range map[string]string{"Make": "TestCam", "Model": "TC-1", "ISO": "400", "FNumber": "2.8", "ExposureTime": "1/250", "GPSLatitude": "-23.5", "GPSLongitude": "-46.6"} {
		if res.EXIF[k] != want {
			t.Errorf("EXIF[%s] = %q, want %q", k, res.EXIF[k], want)
		}
	}
	if _, ok := res.EXIF["SourceFile"]; ok {
		t.Error("EXIF holds a tag outside the allow-list")
	}
}

func TestGenerateARWUsesTheEmbeddedPreview(t *testing.T) {
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "sample.arw")), "image/x-sony-arw")
	if err != nil {
		t.Fatal(err)
	}
	// the raw image is 4x4; the preview is 320x240
	if w, h := size(t, res.Large); w != 320 || h != 240 {
		t.Errorf("large is %dx%d, want the 320x240 preview", w, h)
	}
	if res.TakenAt.Year() != 2023 || res.EXIF["Make"] != "SONY" {
		t.Errorf("TakenAt %v, EXIF %v", res.TakenAt, res.EXIF)
	}
}

func TestGenerateHEICMakesJPEGsKeepsTheDateAndUprightsPortraits(t *testing.T) {
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "sample.heic")), "image/heic")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, res.Large); w != 320 || h != 240 {
		t.Errorf("large is %dx%d, want 320x240", w, h)
	}
	if res.TakenAt.Year() != 2024 || res.EXIF["Make"] != "TestCam" {
		t.Errorf("TakenAt %v, EXIF %v", res.TakenAt, res.EXIF)
	}
	// portrait.heic is stored 160x120 with a 90 degree rotation; libheif turns it, so it must not turn twice
	res, err = thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "portrait.heic")), "image/heic")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, res.Large); w != 120 || h != 160 {
		t.Errorf("portrait large is %dx%d, want 120x160", w, h)
	}
}

func TestGenerateVideoReturnsAFrame(t *testing.T) {
	// the second clip is DNxHR, a codec browsers cannot play, and shorter than the 1 s the frame is taken at
	for _, tc := range []struct{ file, mime string }{{"clip.mp4", "video/mp4"}, {"short-dnxhr.mov", "video/quicktime"}} {
		res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, tc.file)), tc.mime)
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if w, h := size(t, res.Small); w == 0 || h == 0 || res.Width == 0 {
			t.Errorf("%s: empty frame", tc.file)
		}
	}
}

func TestGenerateCorruptFilesFailWithoutPanicking(t *testing.T) {
	for _, mime := range []string{"image/jpeg", "image/x-sony-arw", "image/heic", "video/mp4"} {
		if _, err := thumbs.Generate(context.Background(), bytes.NewReader([]byte("not a real file")), mime); err == nil {
			t.Errorf("%s: want an error", mime)
		}
	}
}

func TestGenerateStopsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := thumbs.Generate(ctx, bytes.NewReader(fixture(t, "clip.mp4")), "video/mp4"); err == nil {
		t.Fatal("want an error")
	}
}

// service returns a Service over a fake bucket that holds the files, already indexed.
func service(t *testing.T, files map[string][]byte) (*thumbs.Service, *sql.DB) {
	t.Helper()
	fake := fakes3.New(t, "b")
	for k, v := range files {
		fake.Put(k, v)
	}
	st, err := storage.NewS3(storage.S3Config{Endpoint: fake.URL, Bucket: "b", KeyID: "id", AppKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(testutil.TempDir(t), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := library.Index(context.Background(), st, d, nil); err != nil {
		t.Fatal(err)
	}
	return &thumbs.Service{Store: st, DB: d, Dir: testutil.TempDir(t)}, d
}

func TestRunGeneratesThumbsMarksFailuresAndDoesNotRetryThem(t *testing.T) {
	const day = "2026/2026-12_Evento/"
	s, d := service(t, map[string][]byte{
		day + "a.jpg": fixture(t, "photo.jpg"), day + "b.ARW": fixture(t, "sample.arw"), day + "c.mp4": fixture(t, "clip.mp4"),
		day + "-bad.jpg": []byte("corrupt"), // a name that starts with "-" is never part of a command line
	})
	var ticks [][2]int
	if n := s.Run(context.Background(), func(done, total int) { ticks = append(ticks, [2]int{done, total}) }); n != 4 {
		t.Fatalf("Run handled %d assets, want 4", n)
	}
	if want := [][2]int{{0, 4}, {1, 4}, {2, 4}, {3, 4}, {4, 4}}; !reflect.DeepEqual(ticks, want) {
		t.Errorf("progress = %v, want %v", ticks, want)
	}
	var ok, failed int
	row := d.QueryRow(`SELECT COUNT(*) FILTER (WHERE width > 0 AND thumb_failed = 0), COUNT(*) FILTER (WHERE thumb_failed = 1) FROM assets`)
	if err := row.Scan(&ok, &failed); err != nil || ok != 3 || failed != 1 {
		t.Fatalf("ok %d, failed %d, err %v; want 3 and 1", ok, failed, err)
	}
	var taken, exif, mime string
	if err := d.QueryRow(`SELECT taken_at, exif_json, mime FROM assets WHERE key LIKE '%a.jpg'`).Scan(&taken, &exif, &mime); err != nil {
		t.Fatal(err)
	}
	if taken != "2024-05-17T14:30:05" || !bytes.Contains([]byte(exif), []byte(`"Make":"TestCam"`)) || mime != "image/jpeg" {
		t.Errorf("taken_at %q, exif_json %q, mime %q", taken, exif, mime)
	}
	if n := s.Run(context.Background(), nil); n != 0 {
		t.Errorf("second Run handled %d assets, want 0 (done or failed)", n)
	}
}

func TestEnsureRegeneratesAMissingFile(t *testing.T) {
	s, d := service(t, map[string][]byte{"2026/2026-12_Evento/a.jpg": fixture(t, "photo.jpg")})
	s.Run(context.Background(), nil)
	var id int64
	if err := d.QueryRow(`SELECT id FROM assets`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	p, err := s.Ensure(context.Background(), id, "small")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if p2, err := s.Ensure(context.Background(), id, "small"); err != nil || p2 != p {
		t.Fatalf("Ensure = %q, %v; want %q again", p2, err, p)
	}
	if b, err := os.ReadFile(p); err != nil { //nolint:gosec // a path Ensure returned
		t.Fatal(err)
	} else if w, _ := size(t, b); w != 480 {
		t.Errorf("regenerated width %d", w)
	}
}

func TestGenerateAppliesTheEXIFOrientation(t *testing.T) {
	// portrait.jpg is stored 160x120 with Orientation 6 (rotate 90 clockwise), so it shows as 120x160
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "portrait.jpg")), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := size(t, res.Large); w != 120 || h != 160 {
		t.Errorf("large is %dx%d, want 120x160", w, h)
	}
}

func TestTakenAtUsesOffsetTimeOriginalWhenThereIsOne(t *testing.T) {
	p := filepath.Join(t.TempDir(), "o.jpg")
	if err := os.WriteFile(p, fixture(t, "photo.jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("exiftool", "-overwrite_original", "-OffsetTimeOriginal=-03:00", p).CombinedOutput(); err != nil { //nolint:gosec // fixed test command
		t.Fatalf("%v: %s", err, out)
	}
	b, _ := os.ReadFile(p) //nolint:gosec // a temp file of this test
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(b), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if _, off := res.TakenAt.Zone(); off != -3*3600 || res.TakenAt.Hour() != 14 {
		t.Errorf("TakenAt = %v, want 14:30 at -03:00", res.TakenAt)
	}
}

// brokenStore fails every download, like a bucket that cannot be reached.
type brokenStore struct{ storage.Store }

func (brokenStore) Get(context.Context, string) (io.ReadCloser, error) {
	return nil, errors.New("bucket unreachable")
}

// failedCount returns how many assets are marked thumb_failed.
func failedCount(t *testing.T, d *sql.DB) (n int) {
	t.Helper()
	if err := d.QueryRow(`SELECT COUNT(*) FROM assets WHERE thumb_failed = 1`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOnlyAFileProblemMarksThumbFailed(t *testing.T) {
	files := map[string][]byte{"2026/2026-12_Evento/a.jpg": fixture(t, "photo.jpg")}

	s, d := service(t, files)
	s.Store = brokenStore{s.Store}
	s.Run(context.Background(), nil)
	if n := failedCount(t, d); n != 0 {
		t.Errorf("a storage error marked %d assets failed", n)
	}

	ctx, cancel := context.WithCancel(context.Background())
	s, d = service(t, files)
	s.SetGenerate(func(ctx context.Context, r io.Reader, mime string) (thumbs.Result, error) {
		cancel() // shutdown arrives while the tools run
		return thumbs.Generate(ctx, r, mime)
	})
	s.Run(ctx, nil)
	if n := failedCount(t, d); n != 0 {
		t.Errorf("a cancelled context marked %d assets failed", n)
	}

	s, d = service(t, map[string][]byte{"2026/2026-12_Evento/bad.jpg": []byte("corrupt")})
	s.Run(context.Background(), nil)
	if n := failedCount(t, d); n != 1 {
		t.Fatalf("a corrupt file marked %d assets failed, want 1", n)
	}
	if n, err := s.RetryFailed(context.Background()); err != nil || n != 1 || failedCount(t, d) != 0 {
		t.Errorf("RetryFailed = %d, %v; failed left: %d", n, err, failedCount(t, d))
	}
}

func TestEnsureSharesTheSlotsAndMakesEachMissingFileOnce(t *testing.T) {
	const day = "2026/2026-12_Evento/"
	s, d := service(t, map[string][]byte{day + "a.jpg": fixture(t, "photo.jpg"), day + "b.jpg": fixture(t, "portrait.jpg"),
		day + "c.arw": fixture(t, "sample.arw"), day + "d.mp4": fixture(t, "clip.mp4")})
	var calls, now, peak atomic.Int32
	s.SetGenerate(func(ctx context.Context, r io.Reader, mime string) (thumbs.Result, error) {
		calls.Add(1)
		n := now.Add(1)
		for p := peak.Load(); n > p; p = peak.Load() {
			if peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
		now.Add(-1)
		return thumbs.Generate(ctx, r, mime)
	})
	s.Run(context.Background(), nil)
	if calls.Load() != 4 || peak.Load() > 2 {
		t.Fatalf("Run: %d calls, %d at once", calls.Load(), peak.Load())
	}
	if err := os.RemoveAll(s.Dir); err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	peak.Store(0)
	var wg sync.WaitGroup
	for id := 1; id <= 4; id++ {
		for range 3 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.Ensure(context.Background(), int64(id), "small"); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	if calls.Load() != 4 || peak.Load() > 2 {
		t.Errorf("Ensure: %d Generate calls (want 4, one per id), %d at once (want at most 2)", calls.Load(), peak.Load())
	}

	// an asset that was never made is the job's, not the request's
	if _, err := d.Exec(`UPDATE assets SET width = NULL WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(s.Dir); err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	if _, err := s.Ensure(context.Background(), 1, "small"); !errors.Is(err, thumbs.ErrNoThumb) || calls.Load() != 0 {
		t.Errorf("Ensure on an asset without thumbnails = %v with %d calls, want ErrNoThumb and none", err, calls.Load())
	}
}

// gpsOf lists the GPS tags exiftool finds in a JPEG, in every group.
func gpsOf(t *testing.T, jpg []byte) string {
	t.Helper()
	cmd := exec.Command("exiftool", "-a", "-G1", "-s", "-gps*", "-LocationCreated*", "-LocationShown*", "-") //nolint:gosec // fixed argv in a test
	cmd.Stdin = bytes.NewReader(jpg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// photo.jpg has EXIF GPS (see testdata/README.md); the copy here also gets XMP GPS, which phones and Lightroom write.
func TestStripGPSRemovesExifAndXMPPositionAndKeepsThePicture(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "p.jpg")
	if err := os.WriteFile(p, fixture(t, "photo.jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command( //nolint:gosec // fixed argv in a test
		"exiftool", "-q", "-overwrite_original", "-xmp-exif:GPSLatitude=-23.5", "-xmp-exif:GPSLongitude=-46.6",
		"-XMP-iptcExt:LocationCreated={GPSLatitude=-23.5,GPSLongitude=-46.6}", "-XMP-iptcExt:LocationShown={GPSLatitude=-22.5,GPSLongitude=-45.6}", p).CombinedOutput(); err != nil { //nolint:gosec // fixed argv in a test
		t.Fatalf("%v: %s", err, out)
	}
	withGPS, _ := os.ReadFile(p) //nolint:gosec // a file of this test
	if got := gpsOf(t, withGPS); !strings.Contains(got, "[GPS]") || !strings.Contains(got, "[XMP-exif]") || !strings.Contains(got, "LocationCreatedGPS") || !strings.Contains(got, "LocationShownGPS") {
		t.Fatalf("the fixture should carry EXIF GPS, XMP GPS and the iptcExt locations:\n%s", got)
	}
	var clean []byte
	err := (&thumbs.Service{}).StripGPS(context.Background(), opener(bytes.NewReader(withGPS)), func(f *os.File, size int64) error {
		var err error
		clean, err = io.ReadAll(f)
		if int64(len(clean)) != size {
			t.Errorf("size %d, read %d", size, len(clean))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := gpsOf(t, clean); got != "" {
		t.Errorf("GPS left after stripping:\n%s", got)
	}
	if w, h := size(t, clean); w == 0 || h == 0 {
		t.Error("the stripped file is not a picture")
	}
	if err := (&thumbs.Service{}).StripGPS(context.Background(), opener(strings.NewReader("not a jpeg")), func(*os.File, int64) error { t.Error("use ran after a failure"); return nil }); err == nil {
		t.Error("a file exiftool rejects must be an error, never served as it is")
	}
}

// The thumbnails of a photo with a position never carry it, so the grid and the large download cannot leak it.
func TestThumbnailsCarryNoGPS(t *testing.T) {
	res, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "photo.jpg")), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"small": res.Small, "large": res.Large} {
		if got := gpsOf(t, b); got != "" {
			t.Errorf("%s thumbnail carries GPS:\n%s", name, got)
		}
	}
	raw, err := thumbs.Generate(context.Background(), bytes.NewReader(fixture(t, "sample.arw")), "image/x-sony-arw")
	if err != nil {
		t.Fatal(err)
	}
	if got := gpsOf(t, raw.Large); got != "" {
		t.Errorf("RAW preview carries GPS:\n%s", got)
	}
}

func opener(r io.Reader) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) { return io.NopCloser(r), nil }
}

// A visitor who reads slowly, or not at all, must not hold the thumbnail workers: the slot is free while use runs.
func TestStripGPSReleasesTheWorkerSlotBeforeStreaming(t *testing.T) {
	svc := &thumbs.Service{}
	jpg := fixture(t, "photo.jpg")
	release := make(chan struct{})
	var inside atomic.Int32
	var wg sync.WaitGroup
	for range 4 { // twice the number of workers
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = svc.StripGPS(context.Background(), opener(bytes.NewReader(jpg)), func(*os.File, int64) error {
				inside.Add(1)
				<-release // a stalled client
				return nil
			})
		}()
	}
	deadline := time.Now().Add(20 * time.Second)
	for inside.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := inside.Load()
	close(release)
	wg.Wait()
	if got != 4 {
		t.Errorf("only %d of 4 reached use: stalled streams are holding the worker slots", got)
	}
}

// A thumbnail run that finds the camera's date makes it the day; without one the day stays the folder's.
func TestRunWritesTheDayFromTheCameraOrTheKey(t *testing.T) {
	const day = "2026/2026-09_Serra/2026-09-06_Rio/"
	s, d := service(t, map[string][]byte{day + "a.jpg": fixture(t, "photo.jpg"), day + "b.mp4": fixture(t, "clip.mp4")})
	if _, err := d.Exec(`UPDATE assets SET day = '1999-01-01' WHERE key LIKE '%a.jpg'`); err != nil { // stale: the camera date wins
		t.Fatal(err)
	}
	s.Run(context.Background(), nil)
	var a, b sql.NullString
	if err := d.QueryRow(`SELECT (SELECT day FROM assets WHERE key LIKE '%a.jpg'), (SELECT day FROM assets WHERE key LIKE '%b.mp4')`).Scan(&a, &b); err != nil {
		t.Fatal(err)
	}
	if a.String != "2024-05-17" {
		t.Errorf("day with an EXIF date = %q, want 2024-05-17", a.String)
	}
	if b.String != "2026-09-06" { // the clip has no date
		t.Errorf("day without an EXIF date = %q, want the folder's 2026-09-06", b.String)
	}
}

// The stars and color inside a JPEG are read, and a sidecar's values win over them.
func TestRunReadsEmbeddedRatingsAndASidecarWins(t *testing.T) {
	const day = "2026/2026-09_Serra/2026-09-06_Rio/"
	s, d := service(t, map[string][]byte{day + "a.jpg": fixture(t, "rated.jpg"), day + "b.jpg": append(fixture(t, "rated.jpg"), 0), day + "c.jpg": fixture(t, "photo.jpg")})
	if _, err := d.Exec(`UPDATE assets SET rating = 2, label = 'Red' WHERE key LIKE '%b.jpg'`); err != nil { // what LinkSidecars wrote
		t.Fatal(err)
	}
	s.Run(context.Background(), nil)
	for key, want := range map[string]string{"a.jpg": "4/Blue", "b.jpg": "2/Red", "c.jpg": "null/null"} {
		var got string
		if err := d.QueryRow(`SELECT COALESCE(rating, 'null') || '/' || COALESCE(label, 'null') FROM assets WHERE key = ?`, day+key).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", key, got, err, want)
		}
	}
}
