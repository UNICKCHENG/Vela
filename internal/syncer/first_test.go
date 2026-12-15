package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// cloudFiles fills the cloud folder of a fixture.
func cloudFiles(t *testing.T, r string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(r, 0700); err != nil {
		t.Fatal(err)
	}
	for name, v := range files {
		write(t, filepath.Join(r, name), v)
	}
}

func touch(t *testing.T, when time.Time, names ...string) {
	t.Helper()
	for _, p := range names {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
	}
}

// A cloud folder with files links to an empty local folder by downloading
// them, with nothing to approve.
func TestFirstSyncDownloadsIntoEmptyFolder(t *testing.T) {
	s, x, r := fixture(t)
	cloudFiles(t, r, map[string]string{"a.txt": "cloud a", "b.txt": "cloud b"})
	id := add(t, s, x, "")
	run(t, s, id, "", "ok")
	if read(t, x.Local+"/a.txt") != "cloud a" || read(t, x.Local+"/b.txt") != "cloud b" {
		t.Fatal("not downloaded")
	}
}

// The first two-way sync merges both sides as rclone bisync --resync does:
// the same file on both sides is recorded without a transfer, a file on one
// side is copied to the other, and a file that differs keeps both versions.
func TestFirstSyncMergesBothSides(t *testing.T) {
	s, x, r := fixture(t)
	cloudFiles(t, r, map[string]string{
		"same.txt":    "identical",
		"touched.txt": "identical",
		"cloud.txt":   "only in the cloud",
		"longer.txt":  "the cloud version",
		"equal.txt":   "cloud",
	})
	for name, v := range map[string]string{
		"same.txt":    "identical",
		"touched.txt": "identical",
		"local.txt":   "only on this device",
		"longer.txt":  "mine",
		"equal.txt":   "local",
	} {
		write(t, filepath.Join(x.Local, name), v)
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	touch(t, when, x.Local+"/same.txt", r+"/same.txt")
	// Same content with another modification time and no stored hash.
	touch(t, when.Add(time.Hour), r+"/touched.txt")
	id := add(t, s, x, "")
	run(t, s, id, "", "ok")

	// Two copies and two conflicts.
	if got := s.History()[0].Message; got != verifiedChanges.Count(4) {
		t.Fatal("changes", got)
	}
	for _, dir := range []string{x.Local, r} {
		for name, want := range map[string]string{
			"same.txt": "identical", "touched.txt": "identical",
			"cloud.txt": "only in the cloud", "local.txt": "only on this device",
			"longer.txt": "the cloud version", "equal.txt": "cloud",
		} {
			if got := read(t, filepath.Join(dir, name)); got != want {
				t.Fatal(dir, name, got)
			}
		}
		for stem, want := range map[string]string{"longer": "mine", "equal": "local"} {
			copies, _ := filepath.Glob(filepath.Join(dir, stem+" (conflict *).txt"))
			if len(copies) != 1 || read(t, copies[0]) != want {
				t.Fatal("conflict copy", dir, stem, copies)
			}
		}
	}
	base := s.tasks[id].Base
	if base == nil || len(base.Local) != 8 || len(base.Remote) != 8 {
		t.Fatal("baseline", base)
	}
	if _, err := os.Stat(filepath.Join(r, markerName)); err != nil || s.tasks[id].Marker.ID == "" {
		t.Fatal("cloud folder not marked", err)
	}
	// The next run finds nothing to do.
	run(t, s, id, "", "ok")
	if got := s.History()[0].Message; got != verifiedChanges.Count(0) {
		t.Fatal("not converged", got)
	}
}

// A first run that stopped after moving a local file aside for a conflict
// finishes on the next run, which plans from the files it finds.
func TestFirstSyncResumesAfterConflictRename(t *testing.T) {
	s, x, r := fixture(t)
	cloudFiles(t, r, map[string]string{"doc.txt": "the cloud version"})
	write(t, x.Local+"/doc.txt", "mine")
	id := add(t, s, x, "")
	ep, err := s.c.open(t.Context(), x, "", marker{})
	if err != nil {
		t.Fatal(err)
	}
	defer ep.close()
	if err = ep.initialize(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.tasks[id].Marker = marker{ID: id}
	copied := x.Local + "/doc (conflict 2026-01-02 030405).txt"
	if err = os.Rename(x.Local+"/doc.txt", copied); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	for _, dir := range []string{x.Local, r} {
		entries, _ := filepath.Glob(filepath.Join(dir, "doc*"))
		if len(entries) != 2 || read(t, filepath.Join(dir, "doc.txt")) != "the cloud version" ||
			read(t, filepath.Join(dir, filepath.Base(copied))) != "mine" {
			t.Fatal("not converged", dir, entries)
		}
	}
}

// Without a baseline nothing is deleted: a file on one side is a new file.
// One the same on both sides, by a hash both hold or by size and time,
// needs nothing; one that differs keeps both versions.
func TestFirstPlanNeverDeletes(t *testing.T) {
	when := "2026-01-02T03:04:05Z"
	l := Tree{
		"local":    {Size: 1, ModTime: when},
		"hash":     {Size: 2, ModTime: when, Hashes: map[string]string{"md5": "x"}},
		"time":     {Size: 3, ModTime: when},
		"conflict": {Size: 4, ModTime: when},
	}
	r := Tree{
		"cloud":    {Size: 1, ModTime: when},
		"hash":     {Size: 2, ModTime: "2026-02-02T03:04:05Z", Hashes: map[string]string{"md5": "x"}},
		"time":     {Size: 3, ModTime: when},
		"conflict": {Size: 4, Hashes: map[string]string{"md5": "y"}},
	}
	p, err := compare(Spec{Direction: "both"}, nil, Snapshot{Local: l, Remote: r}, "conflict", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range p.Changes {
		got = append(got, c.Path+":"+c.Action)
	}
	if strings.Join(got, " ") != "cloud:down conflict:conflict local:up" || p.Risk {
		t.Fatal(got, p.Risk)
	}
}

// Whether the cloud folder has files no longer matters to a two-way sync.
// A run that writes to the cloud marks a folder that has no marker as
// Vela's. Download only writes nothing there, so it needs the folder and,
// to decrypt, its marker. Encryption starts only in an empty folder.
func TestFirstRunMarkerRules(t *testing.T) {
	for _, tt := range []struct {
		name, direction, crypt string
		cloud                  map[string]string // nil: no cloud folder
		create                 bool
		err                    error
	}{
		{"two-way into files", "both", "", map[string]string{"a": "x"}, true, nil},
		{"two-way into nothing", "both", "", nil, true, nil},
		{"two-way encrypts an empty folder", "both", "full", map[string]string{}, true, nil},
		{"upload into files", "up", "", map[string]string{"a": "x"}, true, nil},
		{"download leaves the cloud alone", "down", "", map[string]string{"a": "x"}, false, nil},
		{"download needs the folder", "down", "", nil, false, missing},
		{"encryption over plain files", "both", "full", map[string]string{"a": "x"}, false, errNotEmpty},
		{"encrypted upload over plain files", "up", "full", map[string]string{"a": "x"}, false, errNotEmpty},
		{"download without a marker", "down", "full", map[string]string{}, false, errNoRecovery},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, x, r := fixture(t)
			if tt.cloud != nil {
				cloudFiles(t, r, tt.cloud)
			}
			x.Direction, x.Crypt = tt.direction, tt.crypt
			ep, err := s.c.open(t.Context(), x, "a long folder secret", marker{})
			if err == nil {
				defer ep.close()
			}
			if !errors.Is(err, tt.err) || err == nil && ep.create != tt.create {
				t.Fatal(err, ep.create)
			}
		})
	}
}
