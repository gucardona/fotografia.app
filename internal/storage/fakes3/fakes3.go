// Package fakes3 is an in-memory S3 server over httptest, enough of the API for the tests of the storage and the
// library: path-style addressing, no signature check, ListObjectsV2 with pages of 1000 like the real one.
package fakes3

import (
	"crypto/md5" //nolint:gosec // S3 ETags are MD5 sums, not a security use
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// pageSize is how many keys one listing page holds, as in the real S3 API.
const pageSize = 1000

// Server is the fake bucket. Its URL is the endpoint to give the S3 client, with path-style addressing.
type Server struct {
	URL    string
	Bucket string

	mu      sync.Mutex
	objects map[string][]byte
	uploads map[string]*upload // by upload id
	nextUp  int
	srv     *httptest.Server
}

// upload is a multipart upload in progress.
type upload struct {
	key       string
	initiated time.Time
	parts     map[int][]byte
}

// New starts a fake server holding an empty bucket and stops it when the test ends.
func New(t *testing.T, bucket string) *Server {
	t.Helper()
	s, err := Start(bucket, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.srv.Close)
	return s
}

// Start serves an empty bucket on addr until the process ends. The e2e tests run it as a separate program.
func Start(bucket, addr string) (*Server, error) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := &Server{Bucket: bucket, objects: map[string][]byte{}, uploads: map[string]*upload{}}
	s.srv = httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	s.srv.Listener = l
	s.srv.Start()
	s.URL = s.srv.URL
	return s, nil
}

// Put stores data at key, replacing any object there.
func (s *Server) Put(key string, data []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = data
}

// Delete removes key.
func (s *Server) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
}

// Data returns the object at key and whether it exists.
func (s *Server) Data(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	return b, ok
}

// etag is the quoted MD5 of data, as S3 reports for a single-part upload.
func etag(data []byte) string {
	sum := md5.Sum(data) //nolint:gosec // see the import
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// serve routes one request by method and query, for paths /<bucket> and /<bucket>/<key>.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/"+s.Bucket)
	key := strings.TrimPrefix(path, "/")
	q := r.URL.Query()
	// permissive CORS, as the bucket's rule will be: browsers PUT parts from the app's origin and read the ETag
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "ETag")
	switch {
	case r.Method == http.MethodOptions:
		w.Header().Set("Access-Control-Allow-Methods", "GET, PUT, HEAD")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodHead:
		data, ok := s.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", etag(data))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	case r.Method == http.MethodGet && q.Has("uploadId"):
		s.listParts(w, q.Get("uploadId"))
	case r.Method == http.MethodGet && key == "" && q.Has("uploads"):
		s.listUploads(w)
	case r.Method == http.MethodGet && key == "":
		s.list(w, q.Get("prefix"), q.Get("continuation-token"))
	case r.Method == http.MethodGet:
		data, ok := s.objects[key]
		if !ok {
			http.Error(w, `<Error><Code>NoSuchKey</Code></Error>`, http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", etag(data))
		_, _ = w.Write(data)
	case r.Method == http.MethodPut && r.Header.Get("x-amz-copy-source") != "":
		src, _ := url.PathUnescape(strings.TrimPrefix(r.Header.Get("x-amz-copy-source"), s.Bucket+"/"))
		data, ok := s.objects[src]
		if !ok {
			http.Error(w, `<Error><Code>NoSuchKey</Code></Error>`, http.StatusNotFound)
			return
		}
		s.objects[key] = data
		_, _ = fmt.Fprint(w, `<CopyObjectResult></CopyObjectResult>`)
	case r.Method == http.MethodPut && q.Has("uploadId"):
		n, _ := strconv.Atoi(q.Get("partNumber"))
		data, _ := io.ReadAll(r.Body)
		if u := s.uploads[q.Get("uploadId")]; u != nil {
			u.parts[n] = data
		}
		w.Header().Set("ETag", etag(data))
	case r.Method == http.MethodPut:
		data, _ := io.ReadAll(r.Body)
		s.objects[key] = data
		w.Header().Set("ETag", etag(data))
	case r.Method == http.MethodDelete && q.Has("uploadId"):
		delete(s.uploads, q.Get("uploadId"))
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete:
		delete(s.objects, key)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && q.Has("uploads"):
		s.nextUp++
		id := fmt.Sprintf("up-%d", s.nextUp)
		s.uploads[id] = &upload{key: key, initiated: time.Now().UTC(), parts: map[int][]byte{}}
		_, _ = fmt.Fprintf(w, `<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>`, id)
	case r.Method == http.MethodPost && q.Has("uploadId"):
		s.complete(w, r, key, q.Get("uploadId"))
	default:
		http.Error(w, "not implemented by the fake", http.StatusNotImplemented)
	}
}

// list writes one ListObjectsV2 page of the keys under prefix, starting after the token (the last key of the page before).
func (s *Server) list(w http.ResponseWriter, prefix, token string) {
	var keys []string
	for k := range s.objects {
		if strings.HasPrefix(k, prefix) && k > token {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	type content struct {
		Key          string
		Size         int
		ETag         string
		LastModified string
	}
	out := struct {
		XMLName               xml.Name `xml:"ListBucketResult"`
		IsTruncated           bool
		NextContinuationToken string `xml:",omitempty"`
		Contents              []content
	}{}
	if len(keys) > pageSize {
		keys, out.IsTruncated, out.NextContinuationToken = keys[:pageSize], true, keys[pageSize-1]
	}
	for _, k := range keys {
		out.Contents = append(out.Contents, content{k, len(s.objects[k]), etag(s.objects[k]), "2026-01-01T00:00:00.000Z"})
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

// listUploads writes every open multipart upload.
func (s *Server) listUploads(w http.ResponseWriter) {
	type item struct {
		Key       string
		UploadID  string `xml:"UploadId"`
		Initiated string
	}
	out := struct {
		XMLName xml.Name `xml:"ListMultipartUploadsResult"`
		Upload  []item
	}{}
	for id, u := range s.uploads {
		out.Upload = append(out.Upload, item{u.key, id, u.initiated.Format(time.RFC3339)})
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

// listParts writes the parts uploaded so far, or NoSuchUpload.
func (s *Server) listParts(w http.ResponseWriter, id string) {
	u := s.uploads[id]
	if u == nil {
		http.Error(w, `<Error><Code>NoSuchUpload</Code></Error>`, http.StatusNotFound)
		return
	}
	type part struct {
		PartNumber int
		ETag       string
		Size       int
	}
	out := struct {
		XMLName xml.Name `xml:"ListPartsResult"`
		Part    []part
	}{}
	for n, data := range u.parts {
		out.Part = append(out.Part, part{n, etag(data), len(data)})
	}
	sort.Slice(out.Part, func(i, j int) bool { return out.Part[i].PartNumber < out.Part[j].PartNumber })
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

// complete joins the uploaded parts, in the order the request lists them, into the object.
func (s *Server) complete(w http.ResponseWriter, r *http.Request, key, id string) {
	var req struct {
		Part []struct{ PartNumber int } `xml:"Part"`
	}
	u := s.uploads[id]
	if err := xml.NewDecoder(r.Body).Decode(&req); err != nil || u == nil {
		http.Error(w, `<Error><Code>InvalidRequest</Code></Error>`, http.StatusBadRequest)
		return
	}
	var data []byte
	for _, p := range req.Part {
		data = append(data, u.parts[p.PartNumber]...)
	}
	s.objects[key] = data
	delete(s.uploads, id)
	_, _ = fmt.Fprint(w, `<CompleteMultipartUploadResult></CompleteMultipartUploadResult>`)
}
