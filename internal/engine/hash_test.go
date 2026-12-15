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

// Features are the local backend's, but with hashes stored as metadata,
// and moves that see through the provider's objects.
func (f *provider) Features() *fs.Features {
	ft := *f.Fs.Features()
	ft.SlowHash = false
	move := ft.Move
	ft.Move = func(ctx context.Context, src fs.Object, remote string) (fs.Object, error) {
		if o, ok := src.(*stored); ok {
			src = o.Object
		}
		o, err := move(ctx, src, remote)
		if err != nil {
			return nil, err
		}
		return f.wrap(o), nil
	}
	return &ft
}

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

// newProvider is a cloud account on a directory whose backend is the
// provider. It returns the account's top folder.
func newProvider(t *testing.T, types ...hash.Type) (*Remote, *provider, string) {
	t.Helper()
	dir := t.TempDir()
	ri, m, err := options("local", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{types: hash.NewHashSet(types...)}
	r := newRemote("test", dir, func(ctx context.Context, name, root string) (fs.Fs, error) {
		if p.Fs != nil {
			return nil, errors.New("one folder only")
		}
		f, err := ri.NewFs(ctx, name, root, m)
		if err != nil {
			return nil, err
		}
		p.Fs = f
		return p, nil
	})
	t.Cleanup(r.Close)
	return r, p, dir
}

// localFiles is a folder on this disk holding files.
func localFiles(t *testing.T, files map[string]string) Folder {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := Disk()
	t.Cleanup(d.Close)
	f, err := d.Folder(t.Context(), filepath.ToSlash(dir))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func listAll(t *testing.T, v Folder) []Entry {
	t.Helper()
	all, err := NewRules("")
	if err != nil {
		t.Fatal(err)
	}
	var rows []Entry
	if err = v.Walk(t.Context(), all, func(e Entry) error { rows = append(rows, e); return nil }); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestScanReadsNoContent(t *testing.T) {
	r, p, dir := newProvider(t, onedrive.QuickXorHashType)
	for _, name := range []string{"a.txt", "b.bin"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(name, 1<<16)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	v, err := r.Folder(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []Entry
	for range 3 {
		if rows = listAll(t, v); len(rows) != 2 {
			t.Fatal(rows)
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

// A scan records the one hash type rclone picks for the backend, as
// --checksum does, for every file.
func TestScanRecordsOneHashType(t *testing.T) {
	r, _, dir := newProvider(t, hash.SHA256, hash.MD5)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := r.Folder(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	want := hash.NewHashSet(hash.SHA256, hash.MD5).GetOne().String()
	if rows := listAll(t, v); len(rows) != 1 || len(rows[0].Hashes) != 1 || rows[0].Hashes[want] == "" {
		t.Fatal(rows)
	}
}

// A damaged encrypted file fails its transfer like any other, and is not
// taken for a wrong password. Read, which reads Vela's own small files, says
// the password is wrong.
func TestDamagedBlockIsNotWrongPassword(t *testing.T) {
	dir := t.TempDir()
	d := Disk()
	defer d.Close()
	k, err := NewKey("fixture password", "full")
	if err != nil {
		t.Fatal(err)
	}
	v, err := d.Encrypted(t.Context(), filepath.ToSlash(dir), "", k)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("block ", 1<<14)
	if err = v.Write(t.Context(), "a.txt", []byte(text)); err != nil {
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
	if err = Copy(t.Context(), v, localFiles(t, nil), []string{"a.txt"}, nil); err == nil || errors.Is(err, ErrDecrypt) {
		t.Fatal("damaged download reported as", err)
	}
	if _, err = v.Read(t.Context(), "a.txt", int64(len(text))); !errors.Is(err, ErrDecrypt) {
		t.Fatal("damaged small file read as", err)
	}
}

func TestScanWithoutProviderHash(t *testing.T) {
	r, p, dir := newProvider(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := r.Folder(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rows := listAll(t, v); len(rows) != 1 || len(rows[0].Hashes) != 0 || rows[0].ModTime == "" {
		t.Fatal(rows)
	}
	if n := p.read.Load(); n != 0 {
		t.Fatalf("scanning downloaded %d bytes", n)
	}
}

// rclone checks an upload against the hash the backend stores, and an
// encrypted upload against the stored hash of its ciphertext, without
// downloading it.
func TestUploadCheckedWithoutReadback(t *testing.T) {
	for _, tc := range []struct {
		mode string
		hash hash.Type
	}{{"", onedrive.QuickXorHashType}, {"full", hash.MD5}} {
		r, p, _ := newProvider(t, tc.hash)
		v, err := r.Folder(t.Context(), "")
		if tc.mode != "" {
			var k Key
			if k, err = NewKey("fixture password", tc.mode); err == nil {
				v, err = r.Encrypted(t.Context(), "", "", k)
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		put := func(text string) error {
			return Copy(t.Context(), localFiles(t, map[string]string{"a.txt": text}), v, []string{"a.txt"}, nil)
		}
		if err := put(strings.Repeat("upload ", 1<<14)); err != nil {
			t.Fatal("clean upload", err)
		}
		p.damageWrites = true
		if err := put(strings.Repeat("change ", 1<<14)); err == nil {
			t.Fatalf("%s: upload stored with different bytes succeeded", tc.hash)
		}
		if n := p.read.Load(); n != 0 {
			t.Fatalf("%s: verification downloaded %d bytes", tc.hash, n)
		}
	}
}

func TestDownloadChecksStoredHash(t *testing.T) {
	r, p, dir := newProvider(t, hash.MD5)
	text := strings.Repeat("download ", 1<<14)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := r.Folder(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	get := func() (Folder, error) {
		dst := localFiles(t, nil)
		return dst, Copy(t.Context(), v, dst, []string{"a.txt"}, nil)
	}
	dst, err := get()
	if err != nil {
		t.Fatal("clean download", err)
	}
	if b, err := dst.Read(t.Context(), "a.txt", int64(len(text))); err != nil || string(b) != text {
		t.Fatal("clean download", err)
	}
	p.damageReads = true
	if dst, err = get(); err == nil {
		t.Fatal("download damaged in transit succeeded")
	}
	if _, err = dst.Stat(t.Context(), "a.txt"); !errors.Is(err, ErrMissing) {
		t.Fatal("kept a download damaged in transit", err)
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
		case r.Method == "GET" && strings.Trim(key, "/") == "bucket":
			fmt.Fprint(w, "<ListBucketResult><Name>bucket</Name><IsTruncated>false</IsTruncated></ListBucketResult>")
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
	defer cloud.Close()
	data := strings.Repeat("multipart ", 1<<18)
	dst, err := cloud.Folder(ctx, "bucket/plain")
	if err != nil {
		t.Fatal(err)
	}
	if err = Copy(ctx, localFiles(t, map[string]string{"big.bin": data}), dst, []string{"big.bin"}, nil); err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte(data))
	mu.Lock()
	defer mu.Unlock()
	if want := base64.StdEncoding.EncodeToString(sum[:]); len(announced) != 1 || announced[0] != want {
		t.Fatalf("multipart upload announced MD5 %q, want %q", announced, want)
	}
}
