package syncer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// edited is the local modification time the conflict copies are named by.
var edited = time.Date(2026, 12, 1, 9, 30, 0, 0, time.Local)

func editBoth(t *testing.T, x Spec, r, name, mine, theirs string) {
	t.Helper()
	write(t, filepath.Join(x.Local, name), mine)
	if err := os.Chtimes(filepath.Join(x.Local, name), edited, edited); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(r, name), theirs)
}

func synced(t *testing.T, s *Service, x Spec, files ...string) string {
	t.Helper()
	for _, name := range files {
		write(t, filepath.Join(x.Local, name), "base")
	}
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	return id
}

func both(t *testing.T, x Spec, r string, want map[string]string) {
	t.Helper()
	for _, dir := range []string{x.Local, r} {
		for name, content := range want {
			if got := read(t, filepath.Join(dir, name)); got != content {
				t.Fatalf("%s: %q, want %q", filepath.Join(dir, name), got, content)
			}
		}
	}
}

func copies(t *testing.T, dir, pattern string) int {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	return len(matches)
}

// A file changed on both sides keeps both versions and the folder keeps
// syncing: the local one gets a new name, the cloud one keeps the path.
func TestConflictKeepsBothVersions(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "notes.txt", "same.txt", "other.txt", ".profile")
	editBoth(t, x, r, "notes.txt", "mine", "theirs")
	editBoth(t, x, r, ".profile", "mine", "theirs")
	editBoth(t, x, r, "same.txt", "both", "both")
	// An unrelated file already has the first copy name.
	write(t, r+"/notes (conflict 2026-12-01 093000).txt", "unrelated")
	write(t, x.Local+"/other.txt", "edit")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{
		"notes.txt": "theirs",
		"notes (conflict 2026-12-01 093000 2).txt": "mine",
		"notes (conflict 2026-12-01 093000).txt":   "unrelated",
		".profile":                                 "theirs",
		".profile (conflict 2026-12-01 093000)":    "mine",
		"same.txt":                                 "both",
		"other.txt":                                "edit",
	})
	for _, dir := range []string{x.Local, r} {
		if copies(t, dir, "same*") != 1 {
			t.Fatal("copied identical content")
		}
	}
	if got := history(t, x, id, "notes.txt"); len(got) != 0 {
		t.Fatal("a conflict replaced a file", got)
	}
	run(t, s, id, "", "ok")
	if got := s.History()[0].Message; got != verifiedChanges.Count(0) {
		t.Fatal("conflict did not settle", got)
	}
}

// A file deleted on one side and changed on the other is kept in its
// changed version. A file deleted on both sides needs nothing.
func TestModifiedWinsOverDeleted(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "a", "b", "c", "d", "e", "f")
	remove(t, x.Local+"/a")
	write(t, r+"/a", "cloud edit")
	write(t, x.Local+"/b", "local edit")
	remove(t, r+"/b", x.Local+"/c", r+"/c")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"a": "cloud edit", "b": "local edit", "d": "base"})
	if _, err := os.Stat(x.Local + "/c"); !os.IsNotExist(err) {
		t.Fatal("restored a file deleted on both sides")
	}
	run(t, s, id, "", "ok")
	if got := s.History()[0].Message; got != verifiedChanges.Count(0) {
		t.Fatal("did not settle", got)
	}
}

// A run that stops after moving the local version aside, or after also
// uploading it, leaves a state the next run finishes from what it finds.
func TestConflictConvergesAfterCrash(t *testing.T) {
	for _, step := range []string{"renamed", "uploaded"} {
		t.Run(step, func(t *testing.T) {
			s, x, r := fixture(t)
			id := synced(t, s, x, "notes.txt", "other.txt")
			editBoth(t, x, r, "notes.txt", "mine", "theirs")
			const kept = "notes (conflict 2026-12-01 093000).txt"
			if err := s.journal(id, Operation{Run: "crashed", Path: "notes.txt", Action: "conflict", Phase: "write"}); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(x.Local+"/notes.txt", x.Local+"/"+kept); err != nil {
				t.Fatal(err)
			}
			if step == "uploaded" {
				write(t, r+"/"+kept, "mine")
				if err := os.Chtimes(r+"/"+kept, edited, edited); err != nil {
					t.Fatal(err)
				}
			}
			run(t, s, id, "", "ok")
			both(t, x, r, map[string]string{"notes.txt": "theirs", kept: "mine", "other.txt": "base"})
			for _, dir := range []string{x.Local, r} {
				if copies(t, dir, "notes (*") != 1 {
					t.Fatal("extra copies in", dir)
				}
			}
			if s.interrupted(id) {
				t.Fatal("stale journal")
			}
		})
	}
}

func TestConflictLabel(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "notes.txt")
	for _, bad := range []string{"", "a/b", "..", "line\nbreak"} {
		s.SetConflictLabel(bad)
	}
	editBoth(t, x, r, "notes.txt", "mine", "theirs")
	run(t, s, id, "", "ok")
	s.SetConflictLabel("冲突")
	editBoth(t, x, r, "notes.txt", "again", "theirs again")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"notes (conflict 2026-12-01 093000).txt": "mine", "notes (冲突 2026-12-01 093000).txt": "again"})
}
