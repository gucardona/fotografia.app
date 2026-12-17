package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3Config is the bucket's address and the application key. The key is a secret: never log or print a S3Config.
type S3Config struct {
	Endpoint string // https://s3.<region>.backblazeb2.com
	Bucket   string
	KeyID    string
	AppKey   string
}

// S3Store is a Store over an S3-compatible bucket.
type S3Store struct {
	c       *s3.Client
	presign *s3.PresignClient
	bucket  string
}

var _ Store = (*S3Store)(nil)

// NewS3 returns a Store for cfg. The region is read from the endpoint host (s3.<region>.backblazeb2.com).
func NewS3(cfg S3Config) (*S3Store, error) {
	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid B2 endpoint")
	}
	region := "us-east-1"
	if p := strings.Split(u.Hostname(), "."); len(p) > 2 && p[0] == "s3" {
		region = p[1]
	}
	c := s3.New(s3.Options{
		Region: region,
		// presigned URLs must stay on the endpoint's own origin (the CSP allows only that one), not <bucket>.<endpoint>
		UsePathStyle: true,
		BaseEndpoint: aws.String(cfg.Endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.KeyID, cfg.AppKey, ""),
		// B2 does not take the SDK's default checksum trailers; send them only where the API requires.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &S3Store{c: c, presign: s3.NewPresignClient(c), bucket: cfg.Bucket}, nil
}

// List implements Store.
func (s *S3Store) List(ctx context.Context, prefix string, fn func(Object) error) error {
	p := s3.NewListObjectsV2Paginator(s.c, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: &prefix})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, o := range page.Contents {
			if err := fn(Object{Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), ETag: strings.Trim(aws.ToString(o.ETag), `"`), Modified: aws.ToTime(o.LastModified)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Stat implements Store.
func (s *S3Store) Stat(ctx context.Context, key string) (Object, error) {
	out, err := s.c.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &key})
	var nf *types.NotFound
	if errors.As(err, &nf) {
		return Object{}, ErrNotFound
	} else if err != nil {
		return Object{}, err
	}
	return Object{Key: key, Size: aws.ToInt64(out.ContentLength), ETag: strings.Trim(aws.ToString(out.ETag), `"`), Modified: aws.ToTime(out.LastModified)}, nil
}

// Get implements Store.
func (s *S3Store) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.c.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

// Put implements Store with a single PutObject; r should be seekable (a file) so the SDK can sign and retry it.
func (s *S3Store) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	_, err := s.c.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: &key, Body: r, ContentLength: aws.Int64(size)})
	return err
}

// Copy implements Store.
func (s *S3Store) Copy(ctx context.Context, from, to string) error {
	_, err := s.c.CopyObject(ctx, &s3.CopyObjectInput{Bucket: &s.bucket, Key: &to, CopySource: aws.String(s.bucket + "/" + (&url.URL{Path: from}).EscapedPath())})
	return err
}

// Delete implements Store.
func (s *S3Store) Delete(ctx context.Context, key string) error {
	_, err := s.c.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	return err
}

// PresignGet implements Store.
func (s *S3Store) PresignGet(ctx context.Context, key string, ttl time.Duration, filename string) (string, error) {
	r, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: &s.bucket, Key: &key,
		ResponseContentDisposition: aws.String(`attachment; filename*=UTF-8''` + url.PathEscape(filename)),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}

// CreateMultipart implements Store.
func (s *S3Store) CreateMultipart(ctx context.Context, key string) (string, error) {
	out, err := s.c.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return "", err
	}
	return aws.ToString(out.UploadId), nil
}

// PresignPart implements Store.
func (s *S3Store) PresignPart(ctx context.Context, key, uploadID string, part int, size int64, ttl time.Duration) (string, error) {
	r, err := s.presign.PresignUploadPart(ctx, &s3.UploadPartInput{Bucket: &s.bucket, Key: &key, UploadId: &uploadID, PartNumber: aws.Int32(int32(part)), ContentLength: aws.Int64(size)}, //nolint:gosec // part numbers are 1 to 10000
		s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return r.URL, nil
}

// CompleteMultipart implements Store.
func (s *S3Store) CompleteMultipart(ctx context.Context, key, uploadID string, parts []Part) error {
	done := make([]types.CompletedPart, len(parts))
	for i, p := range parts {
		done[i] = types.CompletedPart{PartNumber: aws.Int32(int32(p.Number)), ETag: aws.String(p.ETag)} //nolint:gosec // part numbers are 1 to 10000
	}
	_, err := s.c.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: &s.bucket, Key: &key, UploadId: &uploadID, MultipartUpload: &types.CompletedMultipartUpload{Parts: done},
	})
	return err
}

// ListParts implements Store.
func (s *S3Store) ListParts(ctx context.Context, key, uploadID string) ([]Part, error) {
	var out []Part
	p := s3.NewListPartsPaginator(s.c, &s3.ListPartsInput{Bucket: &s.bucket, Key: &key, UploadId: &uploadID})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		var nu *types.NoSuchUpload
		if errors.As(err, &nu) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		for _, pt := range page.Parts {
			out = append(out, Part{Number: int(aws.ToInt32(pt.PartNumber)), ETag: aws.ToString(pt.ETag)})
		}
	}
	return out, nil
}

// AbortMultipart implements Store.
func (s *S3Store) AbortMultipart(ctx context.Context, key, uploadID string) error {
	_, err := s.c.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &s.bucket, Key: &key, UploadId: &uploadID})
	var nu *types.NoSuchUpload
	if errors.As(err, &nu) { // already gone: the goal is met
		return nil
	}
	return err
}

// ListUnfinished implements Store.
func (s *S3Store) ListUnfinished(ctx context.Context) ([]Unfinished, error) {
	var out []Unfinished
	in := &s3.ListMultipartUploadsInput{Bucket: &s.bucket}
	for {
		page, err := s.c.ListMultipartUploads(ctx, in)
		if err != nil {
			return nil, err
		}
		for _, u := range page.Uploads {
			out = append(out, Unfinished{Key: aws.ToString(u.Key), UploadID: aws.ToString(u.UploadId), Initiated: aws.ToTime(u.Initiated)})
		}
		if !aws.ToBool(page.IsTruncated) {
			return out, nil
		}
		in.KeyMarker, in.UploadIdMarker = page.NextKeyMarker, page.NextUploadIdMarker
	}
}
