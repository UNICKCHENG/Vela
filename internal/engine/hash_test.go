package engine

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/backend/onedrive"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/hash"
)

// provider stands in for a cloud backend on a local directory. It reports
// only the given hash types, as metadata, and counts content bytes served.
// It can also damage the bytes it stores or serves.
type provider struct {
	fs.Fs
	types                     hash.Set
	read                      atomic.Int64
	damageWrites, damageReads bool
}

func (f *provider) Put(ctx context.Context, in io.Reader, src fs.ObjectInfo, options ...fs.OpenOption) (fs.Object, error) {
	if f.damageWrites {
		in = &flip{Reader: in}
	}
	o, err := f.Fs.Put(ctx, in, src, options...)
	if err != nil {
		return nil, err
	}
	return f.wrap(o), nil
}

// flip inverts the first byte that passes through.
type flip struct {
	io.Reader
	done bool
}

func (r *flip) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if n > 0 && !r.done {
		b[0] ^= 0xff
		r.done = true
	}
	return n, err
}

func (f *provider) Hashes() hash.Set { return f.types }

func (f *provider) wrap(o fs.Object) fs.Object { return &stored{Object: o, f: f} }

func (f *provider) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := f.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = f.wrap(o)
		}
	}
	return entries, err
}

func (f *provider) NewObject(ctx context.Context, remote string) (fs.Object, error) {
	o, err := f.Fs.NewObject(ctx, remote)
	if err != nil {
		return nil, err
	}
	return f.wrap(o), nil
}

type stored struct {
	fs.Object
	f *provider
}

func (o *stored) Fs() fs.Info { return o.f }

// The local object hashes the file directly, like a provider returning
// a stored checksum. Only Open counts as a download.
func (o *stored) Hash(ctx context.Context, t hash.Type) (string, error) {
	if !o.f.types.Contains(t) {
		return "", hash.ErrUnsupported
	}
	return o.Object.Hash(ctx, t)
}

func (o *stored) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	r, err := o.Object.Open(ctx, options...)
	if err != nil {
		return nil, err
	}
	if o.f.damageReads {
		r = struct {
			io.Reader
			io.Closer
		}{&flip{Reader: r}, r}
	}
	return counter{r, &o.f.read}, nil
}

type counter struct {
	io.ReadCloser
	n *atomic.Int64
}

func (c counter) Read(b []byte) (int, error) {
	n, err := c.ReadCloser.Read(b)
	c.n.Add(int64(n))
	return n, err
}

func newProvider(t *testing.T, types ...hash.Type) (Volume, *provider, string) {
	t.Helper()
	dir := t.TempDir()
	v, err := connect(t.Context(), "local", dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{Fs: v.backend, types: hash.NewHashSet(types...)}
	v.backend = p
	return v, p, dir
}

func TestScanReadsNoContent(t *testing.T) {
	v, p, dir := newProvider(t, onedrive.QuickXorHashType)
	for _, name := range []string{"a.txt", "b.bin"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name, 1<<16)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var rows []Entry
	for range 3 {
		var err error
		rows, err = v.List(t.Context(), "", func(string) bool { return true })
		if err != nil || len(rows) != 2 {
			t.Fatal(rows, err)
		}
	}
	if n := p.read.Load(); n != 0 {
		t.Fatalf("3 scans downloaded %d bytes", n)
	}
	for _, r := range rows {
		if r.Hashes[onedrive.QuickXorHashType.String()] == "" {
			t.Fatal("missing provider hash", r)
		}
	}
}

func TestDamagedBlockIsNotWrongPassword(t *testing.T) {
	dir := t.TempDir()
	root, err := Local(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := root.Encrypt("fixture password", "full")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("block ", 1<<14)
	if err = v.Put(t.Context(), "a.txt", strings.NewReader(text), int64(len(text)), time.Now(), nil, nil); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	f, err := os.OpenFile(files[0], os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 1)
	if _, err = f.ReadAt(b, 60); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteAt([]byte{^b[0]}, 60); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err = v.Read(t.Context(), "a.txt", int64(len(text))); !errors.Is(err, ErrVerify) || errors.Is(err, ErrDecrypt) {
		t.Fatal("damaged content reported as", err)
	}
}

func TestScanWithoutProviderHash(t *testing.T) {
	v, p, dir := newProvider(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := v.List(t.Context(), "", func(string) bool { return true })
	if err != nil || len(rows) != 1 || len(rows[0].Hashes) != 0 || rows[0].ModTime == "" {
		t.Fatal(rows, err)
	}
	if n := p.read.Load(); n != 0 {
		t.Fatalf("scanning downloaded %d bytes", n)
	}
}

func TestUploadCheckedWithoutReadback(t *testing.T) {
	for _, tc := range []struct {
		mode string
		hash hash.Type
	}{{"", onedrive.QuickXorHashType}, {"full", hash.MD5}} {
		v, p, _ := newProvider(t, tc.hash)
		if tc.mode != "" {
			var err error
			if v, err = v.Encrypt("fixture password", tc.mode); err != nil {
				t.Fatal(err)
			}
		}
		text := strings.Repeat("upload ", 1<<14)
		put := func() error {
			return v.Put(t.Context(), "a.txt", strings.NewReader(text), int64(len(text)), time.Now(), nil, nil)
		}
		if err := put(); err != nil {
			t.Fatal("clean upload", err)
		}
		p.damageWrites = true
		if err := put(); !errors.Is(err, ErrVerify) {
			t.Fatalf("%s: upload stored with different bytes returned %v", tc.hash, err)
		}
		if n := p.read.Load(); n != 0 {
			t.Fatalf("%s: verification downloaded %d bytes", tc.hash, n)
		}
	}
}

func TestDownloadChecksStoredHash(t *testing.T) {
	v, p, dir := newProvider(t, hash.MD5)
	text := strings.Repeat("download ", 1<<14)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if b, err := v.Read(t.Context(), "a.txt", int64(len(text))); err != nil || string(b) != text {
		t.Fatal("clean download", err)
	}
	p.damageReads = true
	if _, err := v.Read(t.Context(), "a.txt", int64(len(text))); !errors.Is(err, ErrVerify) {
		t.Fatal("download damaged in transit returned", err)
	}
}

// S3 stores an MD5 for a multipart upload only when the caller supplies
// it before the first part. Record what this minimal endpoint receives.
func TestS3MultipartGetsSourceMD5(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	meta := map[string]string{}
	var announced []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		key, q := r.URL.Path, r.URL.Query()
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case r.Method == "POST" && q.Has("uploads"):
			announced = append(announced, r.Header.Get("X-Amz-Meta-Md5chksum"))
			meta[key] = r.Header.Get("X-Amz-Meta-Md5chksum")
			fmt.Fprintf(w, "<InitiateMultipartUploadResult><Bucket>bucket</Bucket><Key>%s</Key><UploadId>u</UploadId></InitiateMultipartUploadResult>", key)
		case r.Method == "PUT" && q.Has("partNumber"):
			b, _ := io.ReadAll(r.Body)
			objects[key] = append(objects[key], b...)
			w.Header().Set("ETag", fmt.Sprintf("\"%x\"", md5.Sum(b)))
		case r.Method == "POST" && q.Has("uploadId"):
			fmt.Fprintf(w, "<CompleteMultipartUploadResult><Bucket>bucket</Bucket><Key>%s</Key><ETag>\"0-1\"</ETag></CompleteMultipartUploadResult>", key)
		case r.Method == "HEAD":
			b, ok := objects[key]
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(b)))
			w.Header().Set("ETag", "\"0-1\"")
			w.Header().Set("Last-Modified", "Tue, 01 Dec 2026 00:00:00 GMT")
			if m := meta[key]; m != "" {
				w.Header().Set("X-Amz-Meta-Md5chksum", m)
			}
		default:
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cloud, err := connect(ctx, "s3", "", map[string]string{"provider": "Other", "endpoint": server.URL, "region": "us-east-1", "access_key_id": "local-key", "secret_access_key": "fixture-secret", "no_check_bucket": "true", "force_path_style": "true", "upload_cutoff": "1Mi", "chunk_size": "5Mi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cloud.Close(ctx)
	dir := t.TempDir()
	data := []byte(strings.Repeat("multipart ", 1<<18))
	if err = os.WriteFile(filepath.Join(dir, "big.bin"), data, 0600); err != nil {
		t.Fatal(err)
	}
	local, err := Local(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := local.Open(ctx, "big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err = cloud.Sub("bucket/plain").Put(ctx, "big.bin", r, int64(len(data)), time.Now(), nil, nil); err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum(data)
	mu.Lock()
	defer mu.Unlock()
	if want := base64.StdEncoding.EncodeToString(sum[:]); len(announced) != 1 || announced[0] != want {
		t.Fatalf("multipart upload announced MD5 %q, want %q", announced, want)
	}
}
