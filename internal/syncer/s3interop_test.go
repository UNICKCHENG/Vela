//go:build rcloneinterop

package syncer

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"

	"vela/internal/engine"
)

// An independent S3 server backed by a fresh directory. The TLS proxy lets
// us revoke access between runs without touching any user account or keychain.
func TestS3EndToEnd(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cloud := filepath.Join(root, "storage")
	local := filepath.Join(root, "local")
	restore := filepath.Join(root, "restore")
	for _, dir := range []string{filepath.Join(cloud, "vela-bucket"), local, restore} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()
	key := randomID()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rclone", "serve", "s3", cloud, "--addr", addr, "--auth-key", "fixture,"+key, "--config", os.DevNull)
	cmd.Env = []string{"HOME=" + root}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = cmd.Wait() }()
	for start := time.Now(); ; {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		if time.Since(start) > 4*time.Second {
			t.Fatal("local S3 server failed to start")
		}
		time.Sleep(30 * time.Millisecond)
	}
	const pass = "test folder only"
	backend := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: addr})
	var denied atomic.Bool
	// Count object downloads other than the folder marker and its copy.
	markerCopy := storedName(t, pass, "full", markerName)
	var downloads atomic.Int64
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if denied.Load() {
			http.Error(w, "access denied", http.StatusForbidden)
			return
		}
		key, inBucket := strings.CutPrefix(r.URL.Path, "/vela-bucket/")
		q := r.URL.Query()
		if r.Method == http.MethodGet && inBucket && key != "" && path.Base(key) != markerName && path.Base(key) != markerCopy && !q.Has("prefix") && !q.Has("list-type") {
			downloads.Add(1)
		}
		backend.ServeHTTP(w, r)
	}))
	downloaded := func(want int64, step string) {
		t.Helper()
		if n := downloads.Load(); n != want {
			t.Fatalf("%s: %d object downloads, want %d", step, n, want)
		}
	}
	defer server.Close()
	cert := filepath.Join(root, "test.pem")
	write(t, cert, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})))
	ci := fs.GetConfig(t.Context())
	old := ci.CaCert
	ci.CaCert = []string{cert}
	defer func() { ci.CaCert = old }()
	newDevice := func(name string) *Service {
		dir := filepath.Join(root, name)
		s, err := New(filepath.Join(dir, "accounts.conf"), dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	s := newDevice("first")
	accounts, err := engine.S3Profile("Lab", "us-east-1", "fixture", key, server.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetConfigPassword("", fixturePass); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAccounts(accounts, ""); err != nil {
		t.Fatal(err)
	}
	if buckets, err := s.Folders(ctx, "Lab", ""); err != nil || len(buckets) != 1 || buckets[0] != "vela-bucket" {
		t.Fatal("list", buckets, err)
	}
	x := Spec{Name: "Lab", Local: local, Cloud: "Lab", Remote: "vela-bucket/Photos", Direction: "both", Crypt: "full", Frequency: Manual}
	bucket := x
	bucket.Remote = "vela-bucket"
	if ep, err := s.c.open(ctx, bucket, pass, marker{}); err == nil {
		ep.close()
		t.Fatal("history must stay inside the selected bucket")
	}
	write(t, filepath.Join(local, "旅行.txt"), "first")
	// rclone's backends encode these names, so they sync like any other.
	odd := []string{"a:b.txt", `back\slash.txt`, " lead.txt", "trail .txt"}
	for _, name := range odd {
		write(t, filepath.Join(local, name), "odd "+name)
	}
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	downloaded(0, "first upload")
	before := digest(s.tasks[id].Base)
	denied.Store(true)
	run(t, s, id, "", "error")
	if digest(s.tasks[id].Base) != before || read(t, filepath.Join(local, "旅行.txt")) != "first" {
		t.Fatal("lost data after access failure")
	}
	denied.Store(false)
	write(t, filepath.Join(local, "旅行.txt"), "second")
	run(t, s, id, "", "ok")
	downloaded(0, "replacing upload with backup")
	export := filepath.Join(root, "portable.conf")
	data, err := s.ExportConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveExport(export, data); err != nil {
		t.Fatal(err)
	}
	imported, err := engine.ReadProfiles(export, fixturePass, false)
	if err != nil || imported["Vela-Lab"] == nil {
		t.Fatal("missing exported connection", err)
	}
	second := newDevice("second")
	if err := second.SetConfigPassword("", "new device password"); err != nil {
		t.Fatal(err)
	}
	if err := second.AddAccounts(imported, export); err != nil {
		t.Fatal(err)
	}
	x.Local = restore
	x.FromCloud = true
	other := add(t, second, x, pass)
	run(t, second, other, "", "review")
	run(t, second, other, second.Plan(other).Digest, "ok")
	if read(t, filepath.Join(restore, "旅行.txt")) != "second" {
		t.Fatal("restore failed")
	}
	for _, name := range odd {
		if read(t, filepath.Join(restore, name)) != "odd "+name {
			t.Fatal("encrypted round trip", name)
		}
	}
	downloaded(int64(1+len(odd)), "restore of each file once")
	write(t, filepath.Join(restore, "new.txt"), "from second device")
	run(t, second, other, "", "ok")
	run(t, s, id, "", "ok")
	if read(t, filepath.Join(local, "new.txt")) != "from second device" {
		t.Fatal("reverse sync failed")
	}
	// Without encryption the names are the object keys themselves.
	plain := Spec{Name: "Plain", Local: filepath.Join(root, "plain"), Cloud: "Lab", Remote: "vela-bucket/Plain", Direction: "both", Frequency: Manual}
	if err := os.Mkdir(plain.Local, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range odd {
		write(t, filepath.Join(plain.Local, name), "plain "+name)
	}
	pid := add(t, s, plain, "")
	run(t, s, pid, "", "review")
	run(t, s, pid, s.Plan(pid).Digest, "ok")
	for _, name := range odd {
		if read(t, filepath.Join(cloud, "vela-bucket", "Plain", name)) != "plain "+name {
			t.Fatal("object key", name)
		}
	}
	if err := s.Remove(pid); err != nil {
		t.Fatal(err)
	}
	plain.Local = filepath.Join(root, "plain-restore")
	plain.FromCloud = true
	if err := os.Mkdir(plain.Local, 0700); err != nil {
		t.Fatal(err)
	}
	pid = add(t, s, plain, "")
	run(t, s, pid, "", "review")
	run(t, s, pid, s.Plan(pid).Digest, "ok")
	for _, name := range odd {
		if read(t, filepath.Join(plain.Local, name)) != "plain "+name {
			t.Fatal("plain round trip", name)
		}
	}
	if st := s.Statuses(); slices.ContainsFunc(st, func(v Status) bool { return v.Skipped != nil }) {
		t.Fatal("skipped an encodable name")
	}
}

// storedName is the name rclone's crypt stores name under with pass in mode.
func storedName(t *testing.T, pass, mode, name string) string {
	t.Helper()
	dir := t.TempDir()
	d := engine.Disk()
	defer d.Close()
	k, err := engine.NewKey(pass, mode)
	if err != nil {
		t.Fatal(err)
	}
	v, err := d.Encrypted(t.Context(), filepath.ToSlash(dir), "", k)
	if err == nil {
		err = v.Write(t.Context(), name, nil)
	}
	entries, _ := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	return entries[0].Name()
}
