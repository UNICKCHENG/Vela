package engine

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestImportProtectedCopy(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "rclone.conf")
	raw := "[Cloud]\ntype = drive\ntoken = private-test-token\n[Bad]\ntype = local\n[Vault]\ntype = crypt\nremote = Cloud:secure\n[BadVault]\ntype = crypt\nremote = Bad:/tmp\n[External]\ntype = drive\npassword_command = /bin/false\n"
	if e := os.WriteFile(source, []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	p, e := ReadProfiles(source, "", false)
	if e != nil || len(p) != 2 || p["Vault"] == nil || p["Cloud"] == nil {
		t.Fatal("dependencies", e)
	}
	a := Accounts{File: filepath.Join(dir, "accounts.conf")}
	const pass = "vault password"
	if e = a.SetPassword("", pass); e != nil {
		t.Fatal(e)
	}
	if e = a.Add(p); e != nil {
		t.Fatal(e)
	}
	if e = a.Add(p); !errors.Is(e, ErrDuplicate) {
		t.Fatal(e)
	}
	a.Clear()
	if _, e = a.List(t.Context(), "wrong"); !errors.Is(e, ErrLocked) {
		t.Fatal(e)
	}
	if _, e = a.List(t.Context(), pass); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(a.File)
	if e != nil || strings.Contains(string(b), "private-test-token") {
		t.Fatal("unprotected copy")
	}
	b, e = os.ReadFile(source)
	if e != nil || string(b) != raw {
		t.Fatal("source modified")
	}
}

// Two keys in one session encrypt names apart and never read each
// other's files, and a cancelled transfer stops.
func TestIsolatedCiphersAndCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(Scope(t.Context(), "one"))
	defer cancel()
	other := Scope(t.Context(), "two")
	dir := filepath.ToSlash(t.TempDir())
	d := Disk()
	defer d.Close()
	open := func(sub, password string) (Folder, Key) {
		k, e := NewKey(password, "full")
		if e != nil {
			t.Fatal(e)
		}
		f, e := d.Encrypted(t.Context(), dir+"/"+sub, "", k)
		if e != nil {
			t.Fatal(e)
		}
		return f, k
	}
	a, ka := open("a", "password one")
	b, _ := open("b", "password two")
	name := "nested/same.txt"
	for _, v := range []Folder{a, b} {
		if e := v.Write(other, name, []byte(v.dir)); e != nil {
			t.Fatal(e)
		}
	}
	stored := func(sub string) string {
		entries, e := os.ReadDir(filepath.Join(dir, sub))
		if e != nil || len(entries) != 1 {
			t.Fatal(entries, e)
		}
		return entries[0].Name()
	}
	if stored("a") == stored("b") || a.f.Name() == b.f.Name() {
		t.Fatal("shared key")
	}
	src := filepath.Join(t.TempDir(), "same.txt")
	if e := os.WriteFile(src, []byte(strings.Repeat("x", 1<<20)), 0600); e != nil {
		t.Fatal(e)
	}
	files, e := d.Folder(t.Context(), filepath.ToSlash(filepath.Dir(src)))
	if e != nil {
		t.Fatal(e)
	}
	cancel()
	if e = Copy(ctx, files, a, []string{"same.txt"}, nil); !errors.Is(e, context.Canceled) {
		t.Fatal("cancel ignored", e)
	}
	if _, e = a.Stat(other, "same.txt"); !errors.Is(e, ErrMissing) {
		t.Fatal("cancelled copy stored", e)
	}
	data, e := b.Read(other, name, 1024)
	if e != nil || string(data) != b.dir {
		t.Fatal("other key affected", e)
	}
	wrong, e := d.Encrypted(t.Context(), dir+"/b", "", ka)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = wrong.Read(other, name, 1024); e == nil {
		t.Fatal("wrong key could read")
	}
}

func TestS3Loopback(t *testing.T) {
	// A minimal S3-compatible endpoint. All data and keys are synthetic.
	var mu sync.Mutex
	data := map[string]string{}
	var interrupted, resumed, copied bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(r.Header.Get("Authorization"), "local-key/") {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/bucket" || r.URL.Path == "/bucket/" {
			if r.Method == "HEAD" {
				return
			}
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, "<ListBucketResult><Name>bucket</Name><IsTruncated>false</IsTruncated>")
			for p, v := range data {
				fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-12-01T00:00:00.000Z</LastModified><ETag>\"%x\"</ETag></Contents>", strings.TrimPrefix(p, "/bucket/"), len(v), md5.Sum([]byte(v)))
			}
			fmt.Fprint(w, "</ListBucketResult>")
			return
		}
		p := r.URL.Path
		if r.Method == "PUT" {
			if source := r.Header.Get("X-Amz-Copy-Source"); source != "" {
				value, exists := data["/"+strings.TrimPrefix(source, "/")]
				if !exists {
					w.WriteHeader(404)
					return
				}
				data[p] = value
				copied = true
				w.Header().Set("Content-Type", "application/xml")
				fmt.Fprintf(w, "<CopyObjectResult><LastModified>2026-12-01T00:00:00.000Z</LastModified><ETag>\"%x\"</ETag></CopyObjectResult>", md5.Sum([]byte(value)))
				return
			}
			b, _ := io.ReadAll(r.Body)
			data[p] = string(b)
		}
		v, ok := data[p]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("ETag", fmt.Sprintf("\"%x\"", md5.Sum([]byte(v))))
		w.Header().Set("Last-Modified", "Tue, 01 Dec 2026 00:00:00 GMT")
		if r.Method == "GET" || r.Method == "HEAD" {
			w.Header().Set("Content-Length", fmt.Sprint(len(v)))
		}
		if r.Method == "GET" {
			// Disconnect halfway through the first read. The next request
			// must resume at the missing byte, without replaying the prefix.
			if !interrupted {
				interrupted = true
				io.WriteString(w, v[:3])
				return
			}
			if strings.HasPrefix(r.Header.Get("Range"), "bytes=3-") {
				resumed = true
				w.Header().Set("Content-Length", "3")
				w.Header().Set("Content-Range", "bytes 3-5/6")
				w.WriteHeader(http.StatusPartialContent)
				v = v[3:]
			}
			io.WriteString(w, v)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cloud, e := connect(ctx, "s3", "", map[string]string{"provider": "Other", "endpoint": server.URL, "region": "us-east-1", "access_key_id": "local-key", "secret_access_key": "fixture-secret", "no_check_bucket": "true", "force_path_style": "true"}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer cloud.Close()
	v, e := cloud.Folder(ctx, "bucket/prefix")
	if e != nil {
		t.Fatal(e)
	}
	d := Disk()
	defer d.Close()
	dir := t.TempDir()
	files, e := d.Folder(ctx, filepath.ToSlash(dir))
	if e != nil {
		t.Fatal(e)
	}
	put := func(text string, history *Folder) {
		t.Helper()
		if e := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
		if e := Copy(ctx, files, v, []string{"notes.txt"}, history); e != nil {
			t.Fatal("put", e)
		}
	}
	put("sample", nil)
	all, _ := NewRules("")
	var rows []Entry
	if e = v.Walk(ctx, all, func(r Entry) error { rows = append(rows, r); return nil }); e != nil || len(rows) != 1 || rows[0].Path != "notes.txt" {
		t.Fatal("list", e, rows)
	}
	b, e := v.Read(ctx, "notes.txt", 6)
	if e != nil || string(b) != "sample" {
		t.Fatal("read", e)
	}
	// The replaced version moves to history on the server.
	history, e := cloud.Folder(ctx, "bucket/prefix-history")
	if e != nil {
		t.Fatal(e)
	}
	put("change", &history)
	mu.Lock()
	defer mu.Unlock()
	if !resumed || !copied || data["/bucket/prefix-history/notes.txt"] != "sample" || data["/bucket/prefix/notes.txt"] != "change" {
		t.Fatalf("range resume %v, server copy %v", resumed, copied)
	}
}

func TestRcloneConnectionRules(t *testing.T) {
	const name = "工作+files@example.com"
	source := filepath.Join(t.TempDir(), "rclone.conf")
	if err := os.WriteFile(source, []byte("["+name+"]\ntype = drive\n[bad:name]\ntype = drive\n"), 0600); err != nil {
		t.Fatal(err)
	}
	profiles, err := ReadProfiles(source, "", false)
	if err != nil || len(profiles) != 1 || profiles[name] == nil {
		t.Fatal("name handling", err)
	}
	t.Setenv("RCLONE_S3_REGION", "unexpected")
	t.Setenv("RCLONE_S3_ACCESS_KEY_ID", "external-credential")
	_, m, err := options("s3", map[string]string{"region": "us-east-1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Get("region"); got != "us-east-1" {
		t.Fatal("profile was overridden")
	}
	if got, _ := m.Get("access_key_id"); got != "" {
		t.Fatal("external credential used")
	}
}

func TestS3Profiles(t *testing.T) {
	aws, err := S3Profile("Amazon S3", "ap-southeast-1", "key", "secret", "", false)
	if err != nil || aws["Amazon S3"]["provider"] != "AWS" || aws["Amazon S3"]["endpoint"] != "" {
		t.Fatal("AWS profile", err)
	}
	other, err := S3Profile("S3", "auto", "key", "secret", "https://storage.example.com:9000/", true)
	if err != nil || other["S3"]["provider"] != "Other" || other["S3"]["endpoint"] != "https://storage.example.com:9000" || !supported(other["S3"], false) {
		t.Fatal("S3 profile", err)
	}
	for _, endpoint := range []string{"", "http://storage.example.com", "https://u:p@storage.example.com", "https://storage.example.com?key=1", "https://:9000"} {
		if _, err := S3Profile("S3", "auto", "key", "secret", endpoint, true); err != ErrEndpoint {
			t.Fatal("invalid endpoint accepted", endpoint)
		}
	}
}

func TestVaultPasswordLifecycle(t *testing.T) {
	const old, next = "original password", "replacement password"
	a := &Accounts{File: filepath.Join(t.TempDir(), "accounts.conf")}
	drive := Profiles{"Drive": {"type": "drive", "scope": "drive.file", "token": "test fixture"}}
	if err := a.Add(drive); !errors.Is(err, ErrLocked) {
		t.Fatal("saved credentials before initialization", err)
	}
	if err := a.SetPassword("", "short"); err == nil {
		t.Fatal("accepted short password")
	}
	if err := a.SetPassword("", old); err != nil {
		t.Fatal(err)
	}
	a.Clear()
	if _, err := a.List(t.Context(), ""); !errors.Is(err, ErrLocked) {
		t.Fatal("empty vault did not lock", err)
	}
	if err := a.SetPassword("", next); !errors.Is(err, ErrLocked) {
		t.Fatal("overwrote existing vault", err)
	}
	if clouds, err := a.List(t.Context(), old); err != nil || len(clouds) != 0 {
		t.Fatal("empty vault did not unlock", err)
	}
	if err := a.Add(drive); err != nil {
		t.Fatal(err)
	}
	if err := a.Add(Profiles{"Archive": {"type": "crypt", "remote": "Drive:archive", "password": "fixture-key"}}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(a.File)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "wrong password"} {
		if err := a.SetPassword(bad, next); !errors.Is(err, ErrLocked) {
			t.Fatal("accepted wrong password", err)
		}
	}
	after, err := os.ReadFile(a.File)
	if err != nil || string(before) != string(after) {
		t.Fatal("failed change modified the vault")
	}
	if err := a.SetPassword(old, next); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadProfiles(a.File, old, false); !errors.Is(err, ErrLocked) {
		t.Fatal("old password still valid", err)
	}
	if err := a.Add(Profiles{"Other": {"type": "dropbox"}}); err != nil {
		t.Fatal(err)
	}
	p, err := ReadProfiles(a.File, next, false)
	if err != nil || len(p) != 3 || p["Drive"]["scope"] != "drive.file" || p["Drive"]["token"] != "test fixture" || p["Archive"]["password"] != "fixture-key" {
		t.Fatal("connection data changed", err)
	}
}
