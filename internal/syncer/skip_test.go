//go:build darwin || linux

package syncer

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
)

func skipped(t *testing.T, s *Service) []string {
	t.Helper()
	if st := s.Statuses()[0]; st.Skipped != nil {
		return st.Skipped.Paths
	}
	return nil
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// Names rclone's backends encode sync like any other. An entry Vela cannot
// sync safely is left alone and listed, and everything else keeps syncing.
func TestUnsupportedEntriesAreSkipped(t *testing.T) {
	s, x, r := fixture(t)
	x.Exclude = "node_modules"
	odd := []string{"a:b.txt", `back\slash.txt`, " lead.txt", "trail .txt"}
	for _, name := range append(odd, "a.txt") {
		write(t, filepath.Join(x.Local, name), "v-"+name)
	}
	// Package managers keep symlinks in folders people exclude.
	if err := os.MkdirAll(x.Local+"/node_modules/.bin", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../tool/cli.js", x.Local+"/node_modules/.bin/tool"); err != nil {
		t.Fatal(err)
	}
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	for _, name := range odd {
		if read(t, filepath.Join(r, name)) != "v-"+name {
			t.Fatal("name not synced", name)
		}
	}
	if got := skipped(t, s); len(got) != 0 {
		t.Fatal("reported an excluded path", got)
	}
	if err := os.Symlink(x.Local+"/a.txt", x.Local+"/link.txt"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(x.Local+"/pipe", 0600); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/bad\nname.txt", "line break")
	write(t, r+"/cloud\nbad.txt", "line break")
	write(t, x.Local+"/Readme.md", "local spelling")
	write(t, r+"/README.md", "cloud spelling")
	write(t, x.Local+"/clash", "a file here")
	if err := os.Mkdir(r+"/clash", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, r+"/clash/inner.txt", "a folder there")
	write(t, x.Local+"/new.txt", "syncs")
	run(t, s, id, "", "ok")
	if read(t, r+"/new.txt") != "syncs" {
		t.Fatal("other files stopped syncing")
	}
	// rclone shows a line break in a name as ␊.
	want := []string{"README.md", "Readme.md", "bad␊name.txt", "clash", "cloud␊bad.txt", "link.txt", "pipe"}
	if got := skipped(t, s); !slices.Equal(got, want) {
		t.Fatalf("skipped %q, want %q", got, want)
	}
	for _, name := range []string{"link.txt", "pipe", "bad\nname.txt", "Readme.md"} {
		if slices.Contains(names(t, r), name) {
			t.Fatal("uploaded", name)
		}
	}
	for _, name := range []string{"cloud\nbad.txt", "README.md"} {
		if slices.Contains(names(t, x.Local), name) {
			t.Fatal("downloaded", name)
		}
	}
	if read(t, x.Local+"/clash") != "a file here" || read(t, r+"/clash/inner.txt") != "a folder there" {
		t.Fatal("touched a file and folder with one name")
	}
	remove(t, x.Local+"/link.txt", x.Local+"/pipe", x.Local+"/bad\nname.txt", r+"/cloud\nbad.txt")
	run(t, s, id, "", "ok")
	if got := skipped(t, s); slices.Contains(got, "pipe") || len(got) != 3 {
		t.Fatal("kept reporting removed entries", got)
	}
}

// A skipped path is never seen as deleted. A synced file that becomes a
// symlink, or whose name now differs from the cloud's only in case, keeps
// the cloud copy and its baseline record.
func TestSkippedFileIsNeverDeleted(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "a", "b", "c", "doc")
	remove(t, x.Local+"/a")
	if err := os.Symlink(x.Local+"/b", x.Local+"/a"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(x.Local+"/doc", x.Local+"/Doc"); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/c", "edit")
	run(t, s, id, "", "ok")
	if read(t, r+"/a") != "base" || !slices.Contains(names(t, r), "doc") || read(t, r+"/c") != "edit" {
		t.Fatal("a skipped path changed the cloud")
	}
	if got := append(history(t, x, id, "a"), history(t, x, id, "doc")...); len(got) != 0 {
		t.Fatal("a skipped path was removed", got)
	}
	if got := skipped(t, s); !slices.Equal(got, []string{"Doc", "a", "doc"}) {
		t.Fatal(got)
	}
	// The baseline still holds a, so removing the symlink is a deletion.
	remove(t, x.Local+"/a")
	if err := os.Rename(x.Local+"/Doc", x.Local+"/doc"); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if got := history(t, x, id, "a"); len(got) != 1 || got[0] != "base" || read(t, r+"/doc") != "base" {
		t.Fatal("baseline record lost", got)
	}
	if got := skipped(t, s); len(got) != 0 {
		t.Fatal(got)
	}
}

// twice lists each entry named "twice.txt" two times, as Google Drive can.
type twice struct{ fs.Fs }

func (f twice) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := f.Fs.List(ctx, dir)
	var out fs.DirEntries
	for _, e := range entries {
		out = append(out, e)
		if filepath.Base(e.Remote()) == "twice.txt" {
			out = append(out, e)
		}
	}
	return out, err
}

func TestDuplicateCloudNameIsSkipped(t *testing.T) {
	ri, err := fs.Find("local")
	if err != nil {
		t.Fatal(err)
	}
	open := ri.NewFs
	ri.NewFs = func(ctx context.Context, name, root string, m configmap.Mapper) (fs.Fs, error) {
		f, err := open(ctx, name, root, m)
		if err != nil {
			return f, err
		}
		return twice{f}, nil
	}
	t.Cleanup(func() { ri.NewFs = open })
	s, x, r := fixture(t)
	if err := os.MkdirAll(r+"/docs", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, r+"/docs/twice.txt", "one of two")
	write(t, r+"/docs/once.txt", "only one")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, x.Local+"/docs/once.txt") != "only one" {
		t.Fatal("other files stopped syncing")
	}
	if _, err := os.Stat(x.Local + "/docs/twice.txt"); !os.IsNotExist(err) {
		t.Fatal("downloaded a duplicate name")
	}
	if got := skipped(t, s); !slices.Equal(got, []string{"docs/twice.txt"}) {
		t.Fatal(got)
	}
}
