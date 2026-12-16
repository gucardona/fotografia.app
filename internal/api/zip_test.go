package api

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestWriteZipStreamsInStoreModeAndStopsWhenTheVisitorLeaves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	calls := 0
	entry := func(name string) zipEntry {
		return zipEntry{name, func(_ context.Context, w io.Writer) error {
			calls++
			_, err := io.WriteString(w, strings.Repeat("x", 1000))
			cancel() // the visitor closes the page while the first file is going out
			return err
		}}
	}
	err := writeZip(ctx, &out, time.Now(), []zipEntry{entry("a"), entry("b")})
	if err != context.Canceled || calls != 1 {
		t.Fatalf("err = %v after %d entries, want context.Canceled after 1", err, calls)
	}
	if _, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len())); err == nil {
		t.Error("a stopped archive must not read as a whole one")
	}

	out.Reset()
	ok := zipEntry{"a", func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, "hello"); return err }}
	if err := writeZip(context.Background(), &out, time.Now(), []zipEntry{ok}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil || len(zr.File) != 1 || zr.File[0].Method != zip.Store {
		t.Fatalf("zip = %v, %v", zr, err)
	}
}

func TestSafeNameAndUniqueName(t *testing.T) {
	for in, want := range map[string]string{"a.jpg": "a.jpg", `a/b\c"d.jpg`: "a_b_c_d.jpg", "..": "arquivo", "../../etc/passwd": "_.._etc_passwd", "": "arquivo", "x\r\ny.jpg": "x__y.jpg", "foto\u202Egpj.exe": "fotogpj.exe", "a\u200b\u2066b\ufeff.jpg": "ab.jpg", "Praia ☀.jpg": "Praia ☀.jpg"} { //nolint:gosec // hostile names are the inputs under test
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
	seen := map[string]bool{}
	var got []string
	for _, n := range []string{"a.jpg", "A.jpg", "a.jpg", "b", "b"} {
		got = append(got, uniqueName(seen, n))
	}
	if strings.Join(got, "|") != "a.jpg|A (2).jpg|a (3).jpg|b|b (2)" {
		t.Errorf("names = %v", got)
	}
}
