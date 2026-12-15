package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t testing.TB, p, v string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(v), 0600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fixture(t *testing.T) (*Service, Spec, string) {
	t.Helper()

	root, _ := filepath.EvalSymlinks(t.TempDir())
	local, cloud := root+"/local", root+"/cloud"
	for _, p := range []string{local, cloud} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	write(t, root+"/rclone.conf", "[test]\ntype = alias\nremote = "+cloud+"\n")
	s, e := New(root+"/rclone.conf", root+"/db")
	if e != nil {
		t.Fatal(e)
	}
	s.c.Test = true
	t.Cleanup(s.Close)
	return s, Spec{Local: local, Cloud: "test", Remote: "remote", Direction: "both", Frequency: Manual}, cloud + "/remote"
}

func run(t testing.TB, s *Service, id, approval, want string) {
	t.Helper()
	if err := s.Start(id, "", approval); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(90 * time.Second)
	for {
		for _, v := range s.Statuses() {
			if v.ID == id && v.State != "run" {
				if v.State != want {
					t.Fatalf("want %s, got %s %s", want, v.State, v.Message)
				}
				return
			}
		}
		select {
		case <-timeout:
			t.Fatal("timeout")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func add(t testing.TB, s *Service, spec Spec, pass string) string {
	t.Helper()
	id, err := s.Add(t.Context(), spec, pass)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBidirectional(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/a", "from mac")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	if _, err := os.Stat(r); !os.IsNotExist(err) {
		t.Fatal("preview wrote data")
	}
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, r+"/a") != "from mac" {
		t.Fatal("upload")
	}
	write(t, r+"/b", "cloud")
	run(t, s, id, "", "ok")
	if read(t, x.Local+"/b") != "cloud" {
		t.Fatal("download")
	}
	write(t, x.Local+"/a", "edit")
	run(t, s, id, "", "ok")
	if read(t, r+"/a") != "edit" {
		t.Fatal("edit")
	}
	if err := os.Remove(x.Local + "/a"); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if _, err := os.Stat(r + "/a"); !os.IsNotExist(err) {
		t.Fatal("deletion")
	}
}

func remove(t *testing.T, names ...string) {
	t.Helper()
	for _, p := range names {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
}

// history returns the saved versions of name from both history folders.
func history(t *testing.T, x Spec, id, name string) []string {
	t.Helper()
	cloud, _ := filepath.Glob(filepath.Join(filepath.Dir(x.Local), "cloud", ".vela-history", "*", "*", name))
	local, _ := filepath.Glob(filepath.Join(filepath.Dir(x.Local), ".vela-history", id, "*", name))
	var out []string
	for _, f := range append(cloud, local...) {
		out = append(out, read(t, f))
	}
	return out
}

// A deletion syncs without review, and the other side's copy moves to its
// history folder. Removing more than half of one side's files waits for
// review, as rclone bisync's --max-delete default does.
func TestDeletionsSyncIntoHistory(t *testing.T) {
	for _, mirror := range []bool{false, true} {
		t.Run(map[bool]string{false: "both", true: "mirror"}[mirror], func(t *testing.T) {
			s, x, r := fixture(t)
			if mirror {
				x.Direction, x.Mirror = "up", true
			}
			for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
				write(t, x.Local+"/"+name, "v-"+name)
			}
			id := add(t, s, x, "")
			run(t, s, id, "", "review")
			run(t, s, id, s.Plan(id).Digest, "ok")
			remove(t, x.Local+"/a")
			run(t, s, id, "", "ok")
			if _, err := os.Stat(r + "/a"); !os.IsNotExist(err) {
				t.Fatal("deletion not synced")
			}
			if got := history(t, x, id, "a"); len(got) != 1 || got[0] != "v-a" {
				t.Fatal("deleted file not in history", got)
			}
			if !mirror {
				remove(t, r+"/b")
				run(t, s, id, "", "ok")
				if _, err := os.Stat(x.Local + "/b"); !os.IsNotExist(err) {
					t.Fatal("cloud deletion not synced")
				}
				if got := history(t, x, id, "b"); len(got) != 1 || got[0] != "v-b" {
					t.Fatal("deleted file not in local history", got)
				}
			} else {
				remove(t, x.Local+"/b")
				run(t, s, id, "", "ok")
			}
			// Three of the four files left.
			remove(t, x.Local+"/c", x.Local+"/d", x.Local+"/e")
			run(t, s, id, "", "review")
			if p := s.Plan(id); !p.Risk || len(p.Changes) != 3 || read(t, r+"/c") != "v-c" {
				t.Fatal("mass deletion did not wait", p)
			}
			run(t, s, id, s.Plan(id).Digest, "ok")
			if got := history(t, x, id, "e"); len(got) != 1 || read(t, r+"/f") != "v-f" {
				t.Fatal("reviewed deletion", got)
			}
		})
	}
}

func TestRecovery(t *testing.T) {
	s, x, r := fixture(t)
	x.Crypt = "full"
	const pass = "temporary-test-secret"
	write(t, x.Local+"/隐私.txt", "hello Vela")
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if strings.Contains(read(t, s.home+"/"+id+".json"), pass) {
		t.Fatal("leak")
	}
	if _, e := os.Stat(r + "/隐私.txt"); !os.IsNotExist(e) {
		t.Fatal("plaintext")
	}
	if e := s.Remove(id); e != nil {
		t.Fatal(e)
	}
	x.Local = t.TempDir()
	x.Local, _ = filepath.EvalSymlinks(x.Local)
	id = add(t, s, x, "incorrect-password")
	run(t, s, id, "", "error")
	if files, _ := os.ReadDir(x.Local); len(files) != 0 {
		t.Fatal("wrote with wrong key")
	}
	if e := s.Remove(id); e != nil {
		t.Fatal(e)
	}
	id = add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, x.Local+"/隐私.txt") != "hello Vela" {
		t.Fatal("restore")
	}
}

func TestMirror(t *testing.T) {
	s, x, r := fixture(t)
	x.Direction = "up"
	x.Mirror = true
	if err := os.Mkdir(r, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, r+"/extra", "precious")
	write(t, x.Local+"/keep", "v")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if _, err := os.Stat(r + "/extra"); !os.IsNotExist(err) {
		t.Fatal("mirror failed")
	}
	files, _ := filepath.Glob(filepath.Dir(r) + "/.vela-history/*/*/extra")
	if len(files) != 1 || read(t, files[0]) != "precious" {
		t.Fatal("backup missing")
	}
}

func TestGuards(t *testing.T) {
	for _, p := range []string{"", "../a", "a/../b", "/", "a\nb", "x/.vela-history/b", "a/./b", "a/.vela.json"} {
		if validPath(p) {
			t.Fatal(p)
		}
	}
	for _, p := range []string{"x:", `a\b`, " lead", "trail /x"} {
		if !validPath(p) {
			t.Fatal(p)
		}
	}
	x := Spec{Direction: "both"}
	m := Tree{"a": File{Size: 1}}
	if _, e := compare(x, nil, Snapshot{Local: m, Remote: m}, "conflict", nil); e == nil {
		t.Fatal("unsafe merge")
	}
	if _, e := compare(Spec{Direction: "up", Mirror: true}, nil, Snapshot{Local: Tree{}, Remote: m}, "conflict", nil); e == nil {
		t.Fatal("empty mirror")
	}
}

func TestResumeFirstVerifiedSubset(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/a", "content")
	write(t, x.Local+"/b", "more")
	id := add(t, s, x, "")
	// Simulate a power loss after marker creation and copying only file a.
	ep, err := s.c.open(t.Context(), x, "", marker{})
	if err != nil {
		t.Fatal(err)
	}
	defer ep.close()
	if err = ep.initialize(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	s.tasks[id].Marker = marker{ID: id}
	write(t, r+"/a", "content")
	run(t, s, id, "", "review")
	p := s.Plan(id)
	if len(p.Changes) != 1 || p.Changes[0].Path != "b" {
		t.Fatal(p)
	}
	run(t, s, id, p.Digest, "ok")
	if read(t, r+"/b") != "more" {
		t.Fatal("did not resume")
	}
}

func TestDownloadOnly(t *testing.T) {
	s, x, r := fixture(t)
	x.Direction = "down"
	if e := os.Mkdir(r, 0700); e != nil {
		t.Fatal(e)
	}
	write(t, r+"/data", "remote")
	write(t, x.Local+"/data", "local")
	write(t, x.Local+"/extra", "keep")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	if !s.Plan(id).Risk {
		t.Fatal("overwrite missing")
	}
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, x.Local+"/data") != "remote" || read(t, x.Local+"/extra") != "keep" {
		t.Fatal("incorrect copy")
	}
	if _, e := os.Stat(r + "/.vela.json"); !os.IsNotExist(e) {
		t.Fatal("download modified remote")
	}
	files, _ := filepath.Glob(filepath.Dir(x.Local) + "/.vela-history/" + id + "/*/data")
	if len(files) != 1 || read(t, files[0]) != "local" {
		t.Fatal("missing backup")
	}
}

func TestReplacedAndMissingEndpoints(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/a", "file")
	id := add(t, s, x, "")
	if _, e := s.Add(t.Context(), x, ""); e == nil {
		t.Fatal("overlap")
	}
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if e := os.Rename(r, r+"-offline"); e != nil {
		t.Fatal(e)
	}
	run(t, s, id, "", "error")
	if read(t, x.Local+"/a") != "file" {
		t.Fatal("source removed")
	}
	if e := os.Rename(r+"-offline", r); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(x.Local, x.Local+"-offline"); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(x.Local, 0700); e != nil {
		t.Fatal(e)
	}
	run(t, s, id, "", "error")
	if read(t, r+"/a") != "file" {
		t.Fatal("destination removed")
	}
}

func TestStaleApprovalAndExclusions(t *testing.T) {
	s, x, r := fixture(t)
	x.Exclude = "*.tmp,node_modules"
	if err := os.Mkdir(x.Local+"/node_modules", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/node_modules/x", "ignored")
	write(t, x.Local+"/b.tmp", "ignored")
	write(t, x.Local+"/file", "one")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	p := s.Plan(id)
	if len(p.Changes) != 1 {
		t.Fatal(p)
	}
	write(t, x.Local+"/file", "two")
	run(t, s, id, p.Digest, "review")
	if _, err := os.Stat(r); !os.IsNotExist(err) {
		t.Fatal("stale consent")
	}
	if e := os.Symlink(x.Local+"/file", x.Local+"/symlink"); e != nil {
		t.Fatal(e)
	}
	run(t, s, id, s.Plan(id).Digest, "ok")
	if st := s.Statuses()[0]; st.Skipped == nil || len(st.Skipped.Paths) != 1 || st.Skipped.Paths[0] != "symlink" {
		t.Fatal("symlink not reported", st.Skipped)
	}
	if _, err := os.Lstat(r + "/symlink"); !os.IsNotExist(err) {
		t.Fatal("symlink synced")
	}
}

func TestCancelled(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/a", "data")
	id := add(t, s, x, "")
	if e := s.Start(id, "", ""); e != nil {
		t.Fatal(e)
	}
	if e := s.Pause(id); e != nil {
		t.Fatal(e)
	}
	s.jobs.Wait()
	if s.Statuses()[0].State != "pause" {
		t.Fatal("did not pause")
	}
	if _, err := os.Stat(r); !os.IsNotExist(err) {
		t.Fatal("cancelled before review")
	}
}

func TestContentEncryptionAndReinstall(t *testing.T) {
	s, x, r := fixture(t)
	const pass = "temporary password"
	x.Crypt = "content"
	x.Remote = "bucket/archive"
	r = filepath.Dir(r) + "/" + x.Remote
	if err := os.Mkdir(x.Local+"/notes", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/notes/project.txt", "private document")
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if raw := read(t, r+"/notes/project.txt.bin"); strings.Contains(raw, "private document") {
		t.Fatal("unencrypted document")
	}
	fresh, err := New(s.c.File, filepath.Dir(s.home)+"/new-db")
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	fresh.c.Test = true
	mode, err := fresh.Inspect(t.Context(), x.Cloud, x.Remote)
	if err != nil || mode != "content" {
		t.Fatal(mode, err)
	}
	x.Local = filepath.Dir(x.Local) + "/new-mac"
	if err = os.Mkdir(x.Local, 0700); err != nil {
		t.Fatal(err)
	}
	id = add(t, fresh, x, pass)
	run(t, fresh, id, "", "review")
	run(t, fresh, id, fresh.Plan(id).Digest, "ok")
	if read(t, x.Local+"/notes/project.txt") != "private document" {
		t.Fatal("restore failed")
	}
	write(t, x.Local+"/notes/project.txt", "updated on new computer")
	// A provider may allow writes to the folder but deny its sibling history.
	blocked := filepath.Dir(r) + "/.vela-history"
	write(t, blocked, "occupied")
	original := read(t, r+"/notes/project.txt.bin")
	run(t, fresh, id, "", "error")
	if read(t, r+"/notes/project.txt.bin") != original {
		t.Fatal("overwrote ciphertext without a verified backup")
	}
	if err = os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	// The retry plans from the files it finds and needs no new review.
	run(t, fresh, id, "", "ok")
	files, _ := filepath.Glob(filepath.Dir(r) + "/.vela-history/" + fresh.tasks[id].Marker.ID + "/*/notes/project.txt.bin")
	if len(files) != 1 || strings.Contains(read(t, files[0]), "private document") {
		t.Fatal("missing encrypted backup")
	}
}

func TestScheduleAndStateLock(t *testing.T) {
	s, _, _ := fixture(t)
	if second, e := New(s.c.File, s.home); e == nil {
		second.Close()
		t.Fatal("concurrent state writer")
	}
	if interval(Auto) != 5*time.Minute || interval(Manual) != 0 || interval(Once) != 0 {
		t.Fatal("schedule")
	}
	s.Schedule()
}

func TestLocalWorkspace(t *testing.T) {

	t.Setenv("TMPDIR", t.TempDir())
	s, root, err := NewLocalTest()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	x := Spec{Cloud: "TestCloud", Remote: "Demo", Local: root + "/Local", Direction: "both", Frequency: Manual}
	outside := x
	outside.Local, _ = filepath.EvalSymlinks(t.TempDir())
	if _, err = s.Add(t.Context(), outside, ""); err == nil {
		t.Fatal("test allowed outside local directory")
	}
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, root+"/Cloud/Demo/Hello.txt") != read(t, x.Local+"/Hello.txt") {
		t.Fatal("test upload failed")
	}
	write(t, root+"/Cloud/Demo/FromCloud.txt", "download")
	run(t, s, id, "", "ok")
	if read(t, x.Local+"/FromCloud.txt") != "download" {
		t.Fatal("test download failed")
	}
	if err = s.Remove(id); err != nil {
		t.Fatal(err)
	}
	x.Local = root + "/Restore"
	id = add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, x.Local+"/FromCloud.txt") != "download" {
		t.Fatal("test restore failed")
	}
}

func TestEncryptedRetryAfterCloudUnavailable(t *testing.T) {
	s, x, remote := fixture(t)
	x.Crypt = "full"
	write(t, x.Local+"/notes.txt", "original")
	id := add(t, s, x, "fixture password")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if err := os.Rename(remote, remote+"-offline"); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/notes.txt", "edited offline")
	run(t, s, id, "", "error")
	if s.Statuses()[0].Locked || read(t, x.Local+"/notes.txt") != "edited offline" {
		t.Fatal("lost session or local change")
	}
	if err := os.Rename(remote+"-offline", remote); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if len(s.Search(t.Context(), "NOTES", x.Cloud)) != 1 {
		t.Fatal("missing synced change")
	}
}

func TestProtectedConfigAndSearch(t *testing.T) {
	s, x, _ := fixture(t)
	real := filepath.Join(x.Local, "rclone.conf")
	if err := os.Rename(s.c.File, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, s.c.File); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(t.Context(), x, ""); err == nil {
		t.Fatal("configuration target could be synced")
	}
	s.tasks["one"] = &Task{Status: Status{ID: "one", Spec: Spec{Cloud: "One"}}, Base: &Snapshot{Local: Tree{"Shared/report.txt": {}, "Shared/other.txt": {}}}}
	s.tasks["two"] = &Task{Status: Status{ID: "two", Spec: Spec{Cloud: "Two"}}, Base: &Snapshot{Local: Tree{"Shared/report.txt": {}}}}
	s.tasks["locked"] = &Task{Status: Status{ID: "locked", Locked: true}, Base: &Snapshot{Local: Tree{"report.txt": {}}}}
	for range 5 {
		matches := s.Search(t.Context(), " REPORT ", "")
		if len(matches) != 2 || matches[0].ID != "one" || matches[1].ID != "two" {
			t.Fatalf("unstable results %v", matches)
		}
	}
	if m := s.Search(t.Context(), "shared/", "Two"); len(m) != 1 || m[0].ID != "two" {
		t.Fatal(m)
	}
}
