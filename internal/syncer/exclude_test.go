package syncer

import (
	"os"
	"testing"
)

// A file the rules exclude can hold the name a conflict copy would get.
// The copy takes the next free name and the folder keeps syncing.
func TestConflictCopySkipsExcludedName(t *testing.T) {
	s, x, r := fixture(t)
	x.Exclude = "notes (conflict 2026-12-01 093000).txt"
	id := synced(t, s, x, "notes.txt")
	write(t, x.Local+"/notes (conflict 2026-12-01 093000).txt", "unrelated")
	editBoth(t, x, r, "notes.txt", "mine", "theirs")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"notes.txt": "theirs", "notes (conflict 2026-12-01 093000 2).txt": "mine"})
	if got := read(t, x.Local+"/notes (conflict 2026-12-01 093000).txt"); got != "unrelated" {
		t.Fatalf("excluded file now holds %q", got)
	}
}

// Rules that exclude conflict copies keep the copy on this Mac only.
func TestExcludedConflictCopyStaysLocal(t *testing.T) {
	s, x, r := fixture(t)
	x.Exclude = "*(conflict*"
	id := synced(t, s, x, "notes.txt")
	editBoth(t, x, r, "notes.txt", "mine", "theirs")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"notes.txt": "theirs"})
	if got := read(t, x.Local+"/notes (conflict 2026-12-01 093000).txt"); got != "mine" {
		t.Fatalf("local copy holds %q", got)
	}
	if _, err := os.Stat(r + "/notes (conflict 2026-12-01 093000).txt"); !os.IsNotExist(err) {
		t.Fatal("an excluded copy was uploaded")
	}
}

// Files macOS and office apps write next to documents never sync, on
// either side, and are not reported as skipped.
func TestSystemFilesAreIgnored(t *testing.T) {
	s, x, r := fixture(t)
	junk := []string{".DS_Store", "._report.docx", "~$report.docx", "~WRL0001.tmp", ".~lock.report.odt#", "Icon\r", "Thumbs.db", "docs/.DS_Store", "docs/~$sheet.xlsx"}
	for _, dir := range []string{x.Local + "/docs"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range junk {
		write(t, x.Local+"/"+name, "junk")
	}
	write(t, x.Local+"/report.docx", "doc")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	write(t, r+"/._remote.txt", "junk")
	run(t, s, id, "", "ok")
	if got := read(t, r+"/report.docx"); got != "doc" {
		t.Fatalf("report.docx: %q", got)
	}
	for _, name := range junk {
		if _, err := os.Lstat(r + "/" + name); !os.IsNotExist(err) {
			t.Errorf("%q was uploaded", name)
		}
	}
	if _, err := os.Lstat(x.Local + "/._remote.txt"); !os.IsNotExist(err) {
		t.Error("._remote.txt was downloaded")
	}
	for _, v := range s.Statuses() {
		if v.ID == id && v.Skipped != nil {
			t.Errorf("reported as skipped: %v", v.Skipped.Paths)
		}
	}
}

// A file that a new rule excludes is left alone on both sides, even when
// a one-way mirror would remove files missing at the source.
func TestNewlyExcludedFileIsKept(t *testing.T) {
	s, x, r := fixture(t)
	x.Direction, x.Mirror = "up", true
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, x.Local+"/"+name, name)
	}
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	x.Exclude = "a.txt"
	rev, err := s.PreviewEdit(t.Context(), id, x, "")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(rev.Plan().Changes); n != 0 {
		t.Fatalf("excluding a file plans %v", rev.Plan().Changes)
	}
	if err = s.ApplyEdit(rev); err != nil {
		t.Fatal(err)
	}
	s.jobs.Wait()
	if v := s.Statuses()[0]; v.State != "ok" {
		t.Fatalf("after the edit: %s %v", v.State, v.Message)
	}
	if got := read(t, r+"/a.txt"); got != "a.txt" {
		t.Fatalf("cloud a.txt: %q", got)
	}
}
