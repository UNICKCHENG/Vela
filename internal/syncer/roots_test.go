package syncer

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// twoClouds is a service with two cloud accounts, "test" and "other".
// The caller closes it.
func twoClouds(t *testing.T) (s *Service, root string, spec Spec) {
	t.Helper()
	root, _ = filepath.EvalSymlinks(t.TempDir())
	for _, p := range []string{"sync/local", "a", "b"} {
		if e := os.MkdirAll(root+"/"+p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	write(t, root+"/rclone.conf", "[test]\ntype = alias\nremote = "+root+"/a\n\n[other]\ntype = alias\nremote = "+root+"/b\n")
	s, e := New(root+"/rclone.conf", root+"/db")
	if e != nil {
		t.Fatal(e)
	}
	s.c.Test = true
	return s, root, Spec{Local: root + "/sync/local", Cloud: "test", Remote: "remote", Direction: "both", Frequency: Manual}
}

// One local folder syncs to two clouds, as two rclone jobs can: a change
// from either cloud reaches the other through the folder.
func TestOneFolderSyncsToTwoClouds(t *testing.T) {
	s, root, x := twoClouds(t)
	defer func() { s.Close() }()
	write(t, x.Local+"/notes.txt", "mine")
	drive := add(t, s, x, "")
	y := x
	y.Cloud = "other"
	s3 := add(t, s, y, "")
	run(t, s, drive, "", "ok")
	run(t, s, s3, "", "ok")
	for _, cloud := range []string{"a", "b"} {
		if read(t, root+"/"+cloud+"/remote/notes.txt") != "mine" {
			t.Fatal("not synced to", cloud)
		}
	}
	write(t, root+"/a/remote/from-drive.txt", "drive")
	run(t, s, drive, "", "ok")
	run(t, s, s3, "", "ok")
	if read(t, root+"/b/remote/from-drive.txt") != "drive" {
		t.Fatal("a change from one cloud did not reach the other")
	}
	if got := s.Search(t.Context(), "notes", ""); len(got) != 1 {
		t.Fatalf("a shared folder's file listed %d times", len(got))
	}
	// Saved syncs that share a folder load again.
	s.Close()
	var e error
	if s, e = New(root+"/rclone.conf", root+"/db"); e != nil {
		t.Fatal(e)
	}
	if len(s.Statuses()) != 2 {
		t.Fatal("saved syncs not loaded")
	}
}

func TestSyncsThatCannotShare(t *testing.T) {
	s, root, x := twoClouds(t)
	t.Cleanup(s.Close)
	add(t, s, x, "")
	cases := []struct {
		name string
		edit func(*Spec)
		want error
	}{
		{"download into a shared folder", func(y *Spec) { y.Cloud, y.Direction = "other", "down" }, errSharedDownload},
		{"mirror download into a shared folder", func(y *Spec) { y.Cloud, y.Direction, y.Mirror = "other", "down", true }, errSharedDownload},
		{"a folder inside a synced one", func(y *Spec) { y.Cloud, y.Local = "other", y.Local+"/inner" }, errOverlap},
		{"a folder around a synced one", func(y *Spec) { y.Cloud, y.Local = "other", root+"/sync" }, errOverlap},
		{"the same cloud folder", func(y *Spec) { y.Local = root + "/elsewhere" }, errOverlap},
		{"a cloud folder inside a synced one", func(y *Spec) { y.Local, y.Remote = root+"/elsewhere", "remote/inner" }, errOverlap},
	}
	for _, c := range cases {
		y := x
		c.edit(&y)
		_ = os.MkdirAll(y.Local, 0700)
		if _, err := s.Add(t.Context(), y, ""); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	y := x
	y.Cloud, y.Direction = "other", "up"
	if _, err := s.Add(t.Context(), y, ""); err != nil {
		t.Errorf("upload only from a shared folder: %v", err)
	}
}

// A sync already downloading into a folder keeps others out of it.
func TestDownloadSyncKeepsItsFolder(t *testing.T) {
	s, _, x := twoClouds(t)
	t.Cleanup(s.Close)
	x.Direction = "down"
	add(t, s, x, "")
	y := x
	y.Cloud, y.Direction = "other", "both"
	if _, err := s.Add(t.Context(), y, ""); !errors.Is(err, errSharedDownload) {
		t.Fatalf("got %v, want %v", err, errSharedDownload)
	}
}
