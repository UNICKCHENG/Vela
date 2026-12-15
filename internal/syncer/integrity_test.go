package syncer

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// damage flips one byte inside the first authenticated block of every
// stored file below root, keeping its size.
func damage(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == markerName {
			return err
		}
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		b := make([]byte, 1)
		if _, err = f.ReadAt(b, 60); err != nil {
			return err
		}
		b[0] ^= 0xff
		_, err = f.WriteAt(b, 60)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDamagedCloudBlockKeepsFolderUnlocked(t *testing.T) {
	s, x, r := fixture(t)
	x.Crypt = "full"
	x.Direction = "up"
	const pass = "fixture password"
	text := strings.Repeat("local copy ", 1<<13)
	write(t, x.Local+"/notes.txt", text)
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	damage(t, r)
	// The damaged copy is backed up as stored and replaced by the local one.
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if s.Statuses()[0].Locked {
		t.Fatal("a damaged file locked the folder as if the password were wrong")
	}
	ep, err := s.c.open(t.Context(), x, pass, s.tasks[id].Marker)
	if err != nil {
		t.Fatal(err)
	}
	defer ep.root.Close(t.Context())
	if b, err := ep.data.Read(t.Context(), "notes.txt", int64(len(text))); err != nil || string(b) != text {
		t.Fatal("cloud copy not repaired", err)
	}
}

func TestStaleDownloadPartIsCleaned(t *testing.T) {
	s, x, r := fixture(t)
	if err := os.Mkdir(x.Local+"/dir", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/dir/a.txt", "content")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	// A crash during a download leaves its hidden temporary file behind.
	stale := []string{x.Local + "/.vela-part-0123456789abcdef", x.Local + "/dir/.vela-part-fedcba9876543210"}
	for _, p := range stale {
		write(t, p, "partial")
	}
	// A preview runs outside the writer slot, beside a possible download.
	if _, err := s.PreviewEdit(t.Context(), id, x, ""); err != nil {
		t.Fatal(err)
	}
	for _, p := range stale {
		if _, err := os.Stat(p); err != nil {
			t.Fatal("preview removed a part file", err)
		}
	}
	run(t, s, id, "", "ok")
	for _, p := range stale {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("stale part kept", p)
		}
	}
	if names, _ := filepath.Glob(r + "/*/.vela-part-*"); len(names) != 0 {
		t.Fatal("uploaded a temporary file", names)
	}
}

func TestSaveDuringDownloadIsKept(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/report.txt", "first draft")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	// A large new cloud version keeps the download running for a while.
	if err := os.Truncate(r+"/report.txt", 256<<20); err != nil {
		t.Fatal(err)
	}
	// Progress notifications arrive on the worker during the transfer.
	// Save the file the first time the download's part file exists.
	var saved atomic.Bool
	var saveErr error
	s.OnChange(func() {
		if parts, _ := filepath.Glob(x.Local + "/.vela-part-*"); len(parts) > 0 && !saved.Load() {
			saveErr = os.WriteFile(x.Local+"/report.txt", []byte("saved during download"), 0600)
			saved.Store(true)
		}
	})
	run(t, s, id, "", "error")
	if !saved.Load() || saveErr != nil {
		t.Fatal("no save during the download", saveErr)
	}
	if read(t, x.Local+"/report.txt") != "saved during download" {
		t.Fatal("download replaced a save made while it ran")
	}
	if parts, _ := filepath.Glob(x.Local + "/.vela-part-*"); len(parts) != 0 {
		t.Fatal("left the rejected download behind", parts)
	}
}
