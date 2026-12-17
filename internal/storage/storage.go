// Package storage is the bucket the originals live in: an interface and its S3-compatible (Backblaze B2) implementation.
package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// Object is one key of the bucket as a listing reports it.
type Object struct {
	Key      string
	Size     int64
	ETag     string
	Modified time.Time
}

// ErrNotFound is what Stat and ListParts return for a key or an upload that does not exist.
var ErrNotFound = errors.New("storage: not found")

// Part is one uploaded part of a multipart upload, as CompleteMultipart needs it.
type Part struct {
	Number int
	ETag   string
}

// Unfinished is a multipart upload that was started and never completed or aborted.
type Unfinished struct {
	Key       string
	UploadID  string
	Initiated time.Time
}

// Store is the bucket. Implementations never log credentials.
type Store interface {
	// List calls fn for every key under prefix, in key order, and stops at the first error fn returns.
	List(ctx context.Context, prefix string, fn func(Object) error) error
	// Stat reports the object's size and ETag without reading it, or ErrNotFound.
	Stat(ctx context.Context, key string) (Object, error)
	// Get opens the object's bytes; the caller closes them.
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// Put stores size bytes read from r at key, replacing any object there. For small objects: one request, no multipart.
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	// Copy copies the object server-side.
	Copy(ctx context.Context, from, to string) error
	// Delete removes the object.
	Delete(ctx context.Context, key string) error
	// PresignGet returns a URL that downloads the object for ttl, saved by the browser as filename.
	PresignGet(ctx context.Context, key string, ttl time.Duration, filename string) (string, error)
	// CreateMultipart starts a multipart upload and returns its id.
	CreateMultipart(ctx context.Context, key string) (uploadID string, err error)
	// PresignPart returns a URL the browser PUTs part number part (from 1) to; the URL is only good for a body of exactly size bytes.
	PresignPart(ctx context.Context, key, uploadID string, part int, size int64, ttl time.Duration) (string, error)
	// CompleteMultipart joins the parts into the object.
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []Part) error
	// ListParts lists the parts already uploaded to a multipart upload, or ErrNotFound when it no longer exists.
	ListParts(ctx context.Context, key, uploadID string) ([]Part, error)
	// AbortMultipart discards an upload and its parts.
	AbortMultipart(ctx context.Context, key, uploadID string) error
	// ListUnfinished lists every multipart upload still open in the bucket.
	ListUnfinished(ctx context.Context) ([]Unfinished, error)
}
