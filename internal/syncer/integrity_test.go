package syncer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	rfs "github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"

	"vela/internal/engine"
)

// damage flips one byte inside the first authenticated block of every
// stored file below root larger than the markers, keeping its size.
func damage(t *testing.T, root string) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if st, err := d.Info(); err != nil || st.Size() < 1024 {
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
	defer ep.close()
	if b, err := ep.data.Read(t.Context(), "notes.txt", int64(len(text))); err != nil || string(b) != text {
		t.Fatal("cloud copy not repaired", err)
	}
}

// A run that stops during a download leaves the files it staged behind.
// The next writing run removes them, and they reach neither side.
func TestStaleStagingIsCleaned(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	stale := filepath.Join(filepath.Dir(x.Local), ".vela-staging", id, "20260101-000000-0123456789ab")
	if err := os.MkdirAll(stale, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, stale+"/a.txt", "staged")
	write(t, stale+"/b.txt.0123abcd"+engine.PartSuffix, "partial")
	write(t, x.Local+"/new.txt", "new")
	run(t, s, id, "", "ok")
	if _, err := os.Stat(filepath.Join(filepath.Dir(x.Local), ".vela-staging")); !os.IsNotExist(err) {
		t.Fatal("staging kept", err)
	}
	for _, p := range []string{x.Local + "/a.txt", r + "/a.txt"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("a stale staged file reached", p)
		}
	}
	both(t, x, r, map[string]string{"new.txt": "new"})
}

// saveMidway saves name in the local folder with content the first time
// a progress notification shows the run has copied at least done bytes
// and not all of them. It reports whether the save happened.
func saveMidway(t *testing.T, s *Service, x Spec, id, name, content string, done int64) func() bool {
	var saved atomic.Bool
	var mu sync.Mutex
	var saveErr error
	s.OnChange(func() {
		for _, v := range s.Statuses() {
			if v.ID == id && v.State == "run" && v.Done >= done && v.Done < v.Total && !saved.Swap(true) {
				mu.Lock()
				saveErr = os.WriteFile(filepath.Join(x.Local, name), []byte(content), 0600)
				mu.Unlock()
			}
		}
	})
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		if saveErr != nil {
			t.Fatal(saveErr)
		}
		return saved.Load()
	}
}

// A save during a download is not overwritten: the cloud version
// downloads to staging and moves in by rename, as rclone move does, after
// the saved version moves to the run's history.
func TestSaveDuringDownloadGoesToHistory(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "report.txt")
	// A large new cloud version keeps the download running for a while.
	slowCloud(t, r, 64<<20)
	if err := os.Truncate(r+"/report.txt", 64<<20); err != nil {
		t.Fatal(err)
	}
	saved := saveMidway(t, s, x, id, "report.txt", "saved during download", 1)
	run(t, s, id, "", "ok")
	if !saved() {
		t.Fatal("no save during the download")
	}
	for _, p := range []string{x.Local + "/report.txt", r + "/report.txt"} {
		if st, err := os.Stat(p); err != nil || st.Size() != 64<<20 {
			t.Fatal("planned version not in place", p, err)
		}
	}
	if got := history(t, x, id, "report.txt"); len(got) != 1 || got[0] != "saved during download" {
		t.Fatal("saved version not in history", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(x.Local), ".vela-staging")); !os.IsNotExist(err) {
		t.Fatal("staging kept", err)
	}
	run(t, s, id, "", "ok")
	if got := s.History()[0].Message; got != verifiedChanges.Count(0) {
		t.Fatal("the next run found changes", got)
	}
}

// A save during an upload stops that upload with rclone's check that its
// local source is being updated, so the cloud never holds a mix of the two
// versions. The saved version uploads on the next run.
func TestSaveDuringUploadStopsIt(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	// Reading the local file slowly keeps the upload running for a while.
	slowCloud(t, x.Local, 64<<20)
	write(t, x.Local+"/big.bin", "")
	if err := os.Truncate(x.Local+"/big.bin", 64<<20); err != nil {
		t.Fatal(err)
	}
	var saved atomic.Bool
	var mu sync.Mutex
	var saveErr error
	s.OnChange(func() {
		for _, v := range s.Statuses() {
			if v.ID == id && v.Done > 1<<20 && !saved.Swap(true) {
				f, err := os.OpenFile(x.Local+"/big.bin", os.O_APPEND|os.O_WRONLY, 0)
				if err == nil {
					_, err = f.WriteString("saved during upload")
					err = errors.Join(err, f.Close())
				}
				mu.Lock()
				saveErr = err
				mu.Unlock()
			}
		}
	})
	run(t, s, id, "", "error")
	mu.Lock()
	if !saved.Load() || saveErr != nil {
		t.Fatal("no save during the upload", saveErr)
	}
	mu.Unlock()
	if names, _ := filepath.Glob(r + "/big.bin*"); len(names) != 0 {
		t.Fatal("the cloud kept part of the upload", names)
	}
	run(t, s, id, "", "ok")
	want := int64(64<<20 + len("saved during upload"))
	if st, err := os.Stat(r + "/big.bin"); err != nil || st.Size() != want {
		t.Fatal("saved version not uploaded", err)
	}
}

// changeAfterPlan syncs four files, changes each on one side, and returns
// changes that alter each file again on the side the plan writes to.
func changeAfterPlan(t *testing.T, s *Service, x Spec, r string) (string, map[string]string) {
	id := synced(t, s, x, "pull.txt", "push.txt", "gone.txt", "drop.txt")
	write(t, r+"/pull.txt", "cloud update")
	write(t, x.Local+"/push.txt", "local update")
	remove(t, r+"/gone.txt")
	remove(t, x.Local+"/drop.txt")
	return id, map[string]string{
		x.Local + "/pull.txt": "local save",
		r + "/push.txt":       "other device",
		x.Local + "/gone.txt": "edited before removal",
		r + "/drop.txt":       "edited in the cloud",
	}
}

// appliedAsPlanned checks that the plan of changeAfterPlan landed and that
// each later change is in the run's history.
func appliedAsPlanned(t *testing.T, s *Service, x Spec, r, id string) {
	t.Helper()
	both(t, x, r, map[string]string{"pull.txt": "cloud update", "push.txt": "local update"})
	for _, name := range []string{"gone.txt", "drop.txt"} {
		for _, dir := range []string{x.Local, r} {
			if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Fatal("removal not applied in", dir, name, err)
			}
		}
	}
	for name, want := range map[string]string{"pull.txt": "local save", "push.txt": "other device", "gone.txt": "edited before removal", "drop.txt": "edited in the cloud"} {
		if got := history(t, x, id, name); len(got) != 1 || got[0] != want {
			t.Fatal("changed version not in history", name, got)
		}
	}
	run(t, s, id, "", "ok")
	if got := s.History()[0].Message; got != verifiedChanges.Count(0) {
		t.Fatal("the next run found changes", got)
	}
}

// A file that changes after the plan, before rclone reaches it, is
// replaced or removed as planned, as rclone bisync does, and the changed
// version moves to the run's history.
func TestChangeAfterPlanGoesToHistory(t *testing.T) {
	s, x, r := fixture(t)
	id, saves := changeAfterPlan(t, s, x, r)
	// So does a file that appears where the plan adds one.
	write(t, x.Local+"/new.txt", "new here")
	saves[r+"/new.txt"] = "appeared in the cloud"
	// The run reports it is transferring once the plan is made.
	var once sync.Once
	s.OnChange(func() {
		if st := s.Statuses()[0]; st.State == "run" && st.Message == transferring {
			once.Do(func() {
				for p, content := range saves {
					write(t, p, content)
				}
			})
		}
	})
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"new.txt": "new here"})
	if got := history(t, x, id, "new.txt"); len(got) != 1 || got[0] != "appeared in the cloud" {
		t.Fatal("replaced file not in history", got)
	}
	appliedAsPlanned(t, s, x, r, id)
}

// A save that lands just before rclone moves the file to history moves
// there with it.
func TestSaveBeforeHistoryMoveGoesToHistory(t *testing.T) {
	s, x, r := fixture(t)
	id, saves := changeAfterPlan(t, s, x, r)
	saveBeforeHistory(t, saves)
	run(t, s, id, "", "ok")
	appliedAsPlanned(t, s, x, r, id)
}

// saveBeforeHistory writes each file of saves, by absolute path, with its
// content just before rclone moves that file to a history folder.
func saveBeforeHistory(t *testing.T, saves map[string]string) {
	t.Helper()
	ri, err := rfs.Find("local")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	save := func(src rfs.Object) {
		mu.Lock()
		defer mu.Unlock()
		p := filepath.Join(src.Fs().Root(), src.Remote())
		if content, ok := saves[p]; ok {
			delete(saves, p)
			write(t, p, content)
		}
	}
	open := ri.NewFs
	ri.NewFs = func(ctx context.Context, name, dir string, m configmap.Mapper) (rfs.Fs, error) {
		f, err := open(ctx, name, dir, m)
		if err != nil || !strings.Contains(filepath.ToSlash(dir), "/.vela-history/") {
			return f, err
		}
		return saveFirst{f, save}, nil
	}
	t.Cleanup(func() {
		ri.NewFs = open
		if len(saves) != 0 {
			t.Error("never moved to history", saves)
		}
	})
}

type saveFirst struct {
	rfs.Fs
	save func(rfs.Object)
}

func (f saveFirst) Features() *rfs.Features {
	ft := *f.Fs.Features()
	move := ft.Move
	ft.Move = func(ctx context.Context, src rfs.Object, remote string) (rfs.Object, error) {
		f.save(src)
		return move(ctx, src, remote)
	}
	return &ft
}
