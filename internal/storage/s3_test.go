package storage_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"fotografia/internal/storage"
	"fotografia/internal/storage/fakes3"
)

const _bucket = "gustavo-fotos"

// newStore returns an S3Store talking to a fake bucket.
func newStore(t *testing.T) (*storage.S3Store, *fakes3.Server) {
	t.Helper()
	fake := fakes3.New(t, _bucket)
	st, err := storage.NewS3(storage.S3Config{Endpoint: fake.URL, Bucket: _bucket, KeyID: "id", AppKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	return st, fake
}

func TestListGetCopyDelete(t *testing.T) {
	st, fake := newStore(t)
	ctx := context.Background()
	fake.Put("2026/a b.jpg", []byte("one"))
	fake.Put("2026/c.jpg", []byte("two"))
	fake.Put("other/d.jpg", []byte("three"))

	var got []string
	if err := st.List(ctx, "2026/", func(o storage.Object) error {
		got = append(got, o.Key)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "2026/a b.jpg,2026/c.jpg" {
		t.Fatalf("listed %v", got)
	}

	rc, err := st.Get(ctx, "2026/a b.jpg")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(b) != "one" {
		t.Fatalf("got %q", b)
	}

	if err := st.Copy(ctx, "2026/a b.jpg", "moved/é.jpg"); err != nil {
		t.Fatal(err)
	}
	if b, ok := fake.Data("moved/é.jpg"); !ok || string(b) != "one" {
		t.Fatalf("copy: %q, %v", b, ok)
	}
	if err := st.Delete(ctx, "2026/a b.jpg"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.Data("2026/a b.jpg"); ok {
		t.Fatal("object still there after Delete")
	}
	if _, err := st.Get(ctx, "nope"); err == nil {
		t.Fatal("Get of a missing key succeeded")
	}
	stop := errors.New("stop")
	if err := st.List(ctx, "", func(storage.Object) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("List did not stop on the callback's error: %v", err)
	}
}

func TestMultipartFlowAndPresignedURLs(t *testing.T) {
	st, fake := newStore(t)
	ctx := context.Background()
	id, err := st.CreateMultipart(ctx, "2026/big.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if un, err := st.ListUnfinished(ctx); err != nil || len(un) != 1 || un[0].Key != "2026/big.mp4" || un[0].UploadID != id {
		t.Fatalf("unfinished = %+v, %v", un, err)
	}
	var parts []storage.Part
	for n, body := range []string{"aaa", "bbb"} {
		u, err := st.PresignPart(ctx, "2026/big.mp4", id, n+1, 3, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPut, u, strings.NewReader(body))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		parts = append(parts, storage.Part{Number: n + 1, ETag: res.Header.Get("ETag")})
	}
	if err := st.CompleteMultipart(ctx, "2026/big.mp4", id, parts); err != nil {
		t.Fatal(err)
	}
	if b, _ := fake.Data("2026/big.mp4"); string(b) != "aaabbb" {
		t.Fatalf("assembled %q", b)
	}

	id2, _ := st.CreateMultipart(ctx, "2026/x.mp4")
	if err := st.AbortMultipart(ctx, "2026/x.mp4", id2); err != nil {
		t.Fatal(err)
	}
	if un, _ := st.ListUnfinished(ctx); len(un) != 0 {
		t.Fatalf("unfinished after abort and complete: %+v", un)
	}

	u, err := st.PresignGet(ctx, "2026/big.mp4", time.Minute, "Foto Ç.mp4")
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(u) //nolint:gosec,noctx // URL of the local fake server
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // test
	if b, _ := io.ReadAll(res.Body); string(b) != "aaabbb" {
		t.Fatalf("presigned GET returned %q", b)
	}
	if !strings.Contains(u, "X-Amz-Signature") || !strings.Contains(u, "attachment") {
		t.Fatalf("URL is not signed or lacks the filename: %s", u)
	}
}

func TestNewS3RejectsABadEndpoint(t *testing.T) {
	if _, err := storage.NewS3(storage.S3Config{Endpoint: "not a url"}); err == nil {
		t.Fatal("want an error")
	}
}

func TestStatAndListParts(t *testing.T) {
	st, fake := newStore(t)
	ctx := context.Background()
	fake.Put("a/b.jpg", []byte("12345"))
	if o, err := st.Stat(ctx, "a/b.jpg"); err != nil || o.Size != 5 || o.Key != "a/b.jpg" || o.ETag == "" {
		t.Fatalf("Stat = %+v, %v", o, err)
	}
	if _, err := st.Stat(ctx, "a/none.jpg"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("Stat of a missing key: %v, want ErrNotFound", err)
	}

	id, _ := st.CreateMultipart(ctx, "a/big.mp4")
	u, _ := st.PresignPart(ctx, "a/big.mp4", id, 2, 2, time.Minute)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, u, strings.NewReader("bb"))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	parts, err := st.ListParts(ctx, "a/big.mp4", id)
	if err != nil || len(parts) != 1 || parts[0].Number != 2 || parts[0].ETag != res.Header.Get("ETag") {
		t.Fatalf("ListParts = %+v, %v (ETag sent %q)", parts, err, res.Header.Get("ETag"))
	}
	if _, err := st.ListParts(ctx, "a/big.mp4", "gone"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("ListParts of an unknown upload: %v, want ErrNotFound", err)
	}
}

// A browser PUTs parts from another origin: the fake answers the preflight and exposes the ETag, as the bucket's CORS rule will.
func TestFakeAnswersCORS(t *testing.T) {
	_, fake := newStore(t)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodOptions, fake.URL+"/"+_bucket+"/k?partNumber=1&uploadId=x", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "PUT")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	h := res.Header
	if res.StatusCode != 204 || h.Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(h.Get("Access-Control-Allow-Methods"), "PUT") || h.Get("Access-Control-Expose-Headers") != "ETag" {
		t.Fatalf("preflight: %d %v", res.StatusCode, h)
	}
}

// Presigned URLs stay on the endpoint's own host (path style) and sign the part's exact length.
func TestPresignedURLsUsePathStyleAndSignTheLength(t *testing.T) {
	st, err := storage.NewS3(storage.S3Config{Endpoint: "https://s3.us-east-005.backblazeb2.com", Bucket: "b", KeyID: "i", AppKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	put, _ := st.PresignPart(context.Background(), "a/b.mp4", "u", 1, 5, time.Minute)
	get, _ := st.PresignGet(context.Background(), "a/b.jpg", time.Minute, "b.jpg")
	for _, raw := range []string{put, get} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host != "s3.us-east-005.backblazeb2.com" || !strings.HasPrefix(u.Path, "/b/") {
			t.Fatalf("presigned URL %s is not path style on the endpoint", u.Redacted())
		}
	}
	if !strings.Contains(put, "content-length") {
		t.Fatal("the part URL does not sign the content length")
	}
}

func TestPutRoundTrips(t *testing.T) {
	st, fake := newStore(t)
	ctx := context.Background()
	if err := st.Put(ctx, "fotografia.app/_backups/x.db", strings.NewReader("bytes"), 5); err != nil {
		t.Fatal(err)
	}
	if b, ok := fake.Data("fotografia.app/_backups/x.db"); !ok || string(b) != "bytes" {
		t.Fatalf("bucket has %q, %v", b, ok)
	}
	rc, err := st.Get(ctx, "fotografia.app/_backups/x.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rc.Close() }()
	if b, _ := io.ReadAll(rc); string(b) != "bytes" {
		t.Fatalf("got %q", b)
	}
}
