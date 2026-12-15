package syncer

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/webdav"

	"vela/internal/engine"
)

// davServer serves dir over WebDAV at /dav/ to alice with pass, as a plain
// WebDAV server does: no hashes, and a modification time it sets itself.
func davServer(t *testing.T, dir, pass string) *httptest.Server {
	t.Helper()
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, got, ok := r.BasicAuth(); !ok || user != "alice" || got != pass {
			w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server
}

// Vela syncs with a plain WebDAV server, vendor "other", which keeps no
// hashes and cannot take a modification time. Each side is compared with
// its own last listing, so a run after a sync finds nothing to do.
func TestWebDAVEndToEnd(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cloud, local, restore := filepath.Join(root, "cloud"), filepath.Join(root, "local"), filepath.Join(root, "restore")
	for _, dir := range []string{cloud, local, restore} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	const davPass = "dav pass"
	server := davServer(t, cloud, davPass)
	device := func(name string) *Service {
		dir := filepath.Join(root, name)
		s, err := New(filepath.Join(dir, "accounts.conf"), dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		if err = s.SetConfigPassword("", fixturePass); err != nil {
			t.Fatal(err)
		}
		p, err := engine.WebDAVProfile("NAS", server.URL+"/dav/", "other", "alice", davPass)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.AddAccounts(p, ""); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := device("first")
	// changes checks what the last run of task id did.
	changes := func(s *Service, id string, want int) {
		t.Helper()
		s.mu.Lock()
		got := s.tasks[id].History[0].Message
		s.mu.Unlock()
		if got != verifiedChanges.Count(want) {
			t.Fatalf("%d changes, want %d", got.N, want)
		}
	}

	x := Spec{Local: local, Cloud: "NAS", Remote: "Docs", Direction: "both", Frequency: Manual}
	if err := os.Mkdir(filepath.Join(local, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(local, "a.txt"), "first")
	write(t, filepath.Join(local, "sub", "b.txt"), "beta")
	id := add(t, s, x, "")
	run(t, s, id, "", "ok")
	changes(s, id, 2)
	if read(t, filepath.Join(cloud, "Docs", "a.txt")) != "first" || read(t, filepath.Join(cloud, "Docs", "sub", "b.txt")) != "beta" {
		t.Fatal("upload")
	}
	run(t, s, id, "", "ok")
	changes(s, id, 0)

	// Another client saves a new version on the server.
	req, err := http.NewRequest(http.MethodPut, server.URL+"/dav/Docs/a.txt", strings.NewReader("from the server"))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("alice", davPass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode/100 != 2 {
		t.Fatal("remote edit", resp, err)
	}
	resp.Body.Close()
	run(t, s, id, "", "ok")
	changes(s, id, 1)
	if read(t, filepath.Join(local, "a.txt")) != "from the server" {
		t.Fatal("download")
	}
	run(t, s, id, "", "ok")
	changes(s, id, 0)

	write(t, filepath.Join(local, "sub", "b.txt"), "beta, longer")
	run(t, s, id, "", "ok")
	changes(s, id, 1)
	if read(t, filepath.Join(cloud, "Docs", "sub", "b.txt")) != "beta, longer" {
		t.Fatal("upload of a local edit")
	}
	run(t, s, id, "", "ok")
	changes(s, id, 0)

	// An edit that keeps the size, as a fixed typo does.
	write(t, filepath.Join(local, "sub", "b.txt"), "BETA, LONGER")
	run(t, s, id, "", "ok")
	changes(s, id, 1)
	if got := read(t, filepath.Join(cloud, "Docs", "sub", "b.txt")); got != "BETA, LONGER" {
		t.Fatalf("upload of a same-size edit: the server holds %q", got)
	}
	kept, _ := filepath.Glob(filepath.Join(cloud, ".vela-history", "*", "*", "sub", "b.txt"))
	if !slices.ContainsFunc(kept, func(p string) bool { return read(t, p) == "beta, longer" }) {
		t.Fatal("replaced version not kept in history", kept)
	}
	run(t, s, id, "", "ok")
	changes(s, id, 0)

	// An encrypted folder on the same server restores into another folder.
	const secret = "folder secret 2026"
	y := Spec{Local: filepath.Join(root, "private"), Cloud: "NAS", Remote: "Private", Direction: "both", Crypt: "full", Frequency: Manual}
	if err := os.Mkdir(y.Local, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(y.Local, "旅行.txt"), "secret notes")
	enc := add(t, s, y, secret)
	run(t, s, enc, "", "ok")
	run(t, s, enc, "", "ok")
	changes(s, enc, 0)
	stored, err := os.ReadDir(filepath.Join(cloud, "Private"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range stored {
		if e.Name() != markerName && strings.Contains(e.Name(), "旅行") {
			t.Fatal("name stored in the clear", e.Name())
		}
	}
	second := device("second")
	y.Local = restore
	back := add(t, second, y, secret)
	run(t, second, back, "", "ok")
	if read(t, filepath.Join(restore, "旅行.txt")) != "secret notes" {
		t.Fatal("encrypted round trip")
	}
	// The server lists whole seconds and no hash, so a new version of the
	// same size shows only from the next second on, as it does to rclone.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	write(t, filepath.Join(restore, "旅行.txt"), "SECRET NOTES")
	run(t, second, back, "", "ok")
	changes(second, back, 1)
	run(t, s, enc, "", "ok")
	changes(s, enc, 1)
	if read(t, filepath.Join(root, "private", "旅行.txt")) != "SECRET NOTES" {
		t.Fatal("encrypted same-size edit")
	}
	run(t, s, enc, "", "ok")
	changes(s, enc, 0)
}
