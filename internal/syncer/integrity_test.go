package syncer

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
