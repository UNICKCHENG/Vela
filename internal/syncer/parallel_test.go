package syncer

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"

	"vela/internal/l10n"
)

// New files are copied several at a time. One that fails stops the run
// with its own error and the baseline stays as it was. The next run
// records what was copied and finishes the rest.
func TestFailedTransferKeepsBaseline(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a file this user cannot read")
	}
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	before := digest(s.tasks[id].Base)
	for i := range 12 {
		write(t, fmt.Sprintf("%s/new%02d.txt", x.Local, i), fmt.Sprint("new ", i))
	}
	locked := x.Local + "/new05.txt"
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "error")
	if got := s.tasks[id].Message; got != l10n.Denied {
		t.Fatal("reported", got, "instead of the failed file's error")
	}
	if digest(s.tasks[id].Base) != before {
		t.Fatal("a failed run changed the baseline")
	}
	if _, err := os.Stat(r + "/new05.txt"); !os.IsNotExist(err) {
		t.Fatal("uploaded an unreadable file", err)
	}
	if err := os.Chmod(locked, 0600); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	for i := range 12 {
		name := fmt.Sprintf("new%02d.txt", i)
		if read(t, r+"/"+name) != fmt.Sprint("new ", i) || s.tasks[id].Base.Remote[name].Size == 0 {
			t.Fatal("did not finish", name)
		}
	}
	if copies(t, x.Local, "* (conflict *") != 0 {
		t.Fatal("a copied file came back as a conflict")
	}
}

// One plan can add, replace, remove and keep both versions. Additions
// run in batches between the others, which still back up what they replace.
func TestMixedPlanAppliesEveryChange(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "b-edit.txt", "d-both.txt", "z-gone.txt", "keep1.txt", "keep2.txt")
	write(t, x.Local+"/a-new.txt", "a")
	write(t, x.Local+"/b-edit.txt", "edited")
	write(t, x.Local+"/c-new.txt", "c")
	write(t, r+"/c-cloud.txt", "from cloud")
	editBoth(t, x, r, "d-both.txt", "mine", "theirs")
	write(t, x.Local+"/e-new.txt", "e")
	remove(t, x.Local+"/z-gone.txt")
	run(t, s, id, "", "ok")
	both(t, x, r, map[string]string{"a-new.txt": "a", "b-edit.txt": "edited", "c-new.txt": "c", "c-cloud.txt": "from cloud", "d-both.txt": "theirs", "e-new.txt": "e"})
	if copies(t, x.Local, "d-both (conflict *).txt") != 1 || copies(t, r, "d-both (conflict *).txt") != 1 {
		t.Fatal("conflict copy missing")
	}
	if _, err := os.Stat(r + "/z-gone.txt"); !os.IsNotExist(err) {
		t.Fatal("removal not synced")
	}
	saved := history(t, x, id, "b-edit.txt")
	if gone := history(t, x, id, "z-gone.txt"); len(saved) != 1 || saved[0] != "base" || len(gone) != 1 || gone[0] != "base" {
		t.Fatal("replaced or removed file not in history", saved, gone)
	}
}

// A transfer reports rclone's measure of its speed and of the time it has
// left. Both are live only: they fall to 0 when the copying stops and
// never reach the task file.
func TestRateFollowsTransfer(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	slowCloud(t, r, 32<<20)
	write(t, r+"/big.bin", "")
	if err := os.Truncate(r+"/big.bin", 160<<20); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var rates []int64
	var left []time.Duration
	s.OnChange(func() {
		for _, v := range s.Statuses() {
			if v.ID == id && v.Rate > 0 {
				mu.Lock()
				rates, left = append(rates, v.Rate), append(left, v.Left)
				mu.Unlock()
			}
		}
	})
	run(t, s, id, "", "ok")
	mu.Lock()
	defer mu.Unlock()
	if len(rates) == 0 {
		t.Fatal("no speed while copying")
	}
	// rclone averages over its last seconds, so the latest sample is the
	// closest to the throttled 32 MiB/s.
	if got := float64(rates[len(rates)-1]) / (32 << 20); got < .5 || got > 1.5 {
		t.Fatalf("speed %d B/s, want about %d", rates[len(rates)-1], 32<<20)
	}
	if slices.Max(left) <= 0 {
		t.Fatal("no time left while copying", left)
	}
	for _, v := range s.Statuses() {
		if v.ID == id && (v.Rate != 0 || v.Left != 0) {
			t.Fatal("speed stayed after the transfer", v.Rate, v.Left)
		}
	}
	if body := read(t, filepath.Join(s.home, id+".json")); strings.Contains(body, `"Rate"`) || strings.Contains(body, `"Left"`) {
		t.Fatal("saved the live speed")
	}
}

// A save during one of several parallel downloads moves to the run's
// history, and the other downloads land as planned.
func TestSaveDuringParallelDownloadGoesToHistory(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		write(t, r+"/"+name, "cloud "+name)
	}
	slowCloud(t, r, 64<<20)
	write(t, r+"/big.bin", "")
	if err := os.Truncate(r+"/big.bin", 64<<20); err != nil {
		t.Fatal(err)
	}
	// Save big.bin once the run has copied more than the small files, so
	// it is mid-download.
	saved := saveMidway(t, s, x, id, "big.bin", "saved during download", 1<<20)
	run(t, s, id, "", "ok")
	if !saved() {
		t.Fatal("no save during the download")
	}
	if st, err := os.Stat(x.Local + "/big.bin"); err != nil || st.Size() != 64<<20 {
		t.Fatal("planned version not in place", err)
	}
	if got := history(t, x, id, "big.bin"); len(got) != 1 || got[0] != "saved during download" {
		t.Fatal("saved version not in history", got)
	}
	both(t, x, r, map[string]string{"a.txt": "cloud a.txt", "b.txt": "cloud b.txt", "c.txt": "cloud c.txt"})
}

// An edit preview counts its scan in a stats group of its own. A run's
// group outlives any number of previews of other folders, so the run's
// progress never starts over.
func TestRunProgressSurvivesPreviews(t *testing.T) {
	s, x, r := fixture(t)
	id := synced(t, s, x, "seed.txt")
	o := x
	o.Local, o.Remote = filepath.Join(filepath.Dir(x.Local), "other"), "other"
	if err := os.Mkdir(o.Local, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, o.Local+"/a.txt", "a")
	other := add(t, s, o, "")
	slowCloud(t, r, 32<<20)
	write(t, r+"/big.bin", "")
	if err := os.Truncate(r+"/big.bin", 128<<20); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var done []int64
	copying := make(chan struct{})
	var once sync.Once
	s.OnChange(func() {
		for _, v := range s.Statuses() {
			if v.ID == id && v.State == "run" {
				mu.Lock()
				done = append(done, v.Done)
				mu.Unlock()
				if v.Done > 0 {
					once.Do(func() { close(copying) })
				}
			}
		}
	})
	previewed := make(chan error, 1)
	go func() {
		select {
		case <-copying:
		case <-time.After(30 * time.Second):
			previewed <- fmt.Errorf("never copied")
			return
		}
		for range 5 {
			if _, err := s.PreviewEdit(context.Background(), other, o, ""); err != nil {
				previewed <- err
				return
			}
		}
		previewed <- nil
	}()
	run(t, s, id, "", "ok")
	if err := <-previewed; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.IsSorted(done) || done[len(done)-1] != 128<<20 {
		t.Fatal("progress started over", done)
	}
}

// slowCloud serves the content of files under root at about rate bytes
// per second, as a distant cloud would.
func slowCloud(t *testing.T, root string, rate int64) {
	t.Helper()
	ri, err := fs.Find("local")
	if err != nil {
		t.Fatal(err)
	}
	open := ri.NewFs
	ri.NewFs = func(ctx context.Context, name, dir string, m configmap.Mapper) (fs.Fs, error) {
		f, err := open(ctx, name, dir, m)
		if err != nil || !strings.HasPrefix(filepath.FromSlash(dir), root) {
			return f, err
		}
		return slowFs{f, rate}, nil
	}
	t.Cleanup(func() { ri.NewFs = open })
}

type slowFs struct {
	fs.Fs
	rate int64
}

func (f slowFs) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := f.Fs.List(ctx, dir)
	for i, e := range entries {
		if o, ok := e.(fs.Object); ok {
			entries[i] = slowObject{o, f.rate}
		}
	}
	return entries, err
}

func (f slowFs) NewObject(ctx context.Context, remote string) (fs.Object, error) {
	o, err := f.Fs.NewObject(ctx, remote)
	if err != nil {
		return o, err
	}
	return slowObject{o, f.rate}, nil
}

type slowObject struct {
	fs.Object
	rate int64
}

func (o slowObject) Open(ctx context.Context, options ...fs.OpenOption) (io.ReadCloser, error) {
	r, err := o.Object.Open(ctx, options...)
	if err != nil {
		return r, err
	}
	return &slowReader{r, o.rate}, nil
}

type slowReader struct {
	io.ReadCloser
	rate int64
}

func (r *slowReader) Read(b []byte) (int, error) {
	n, err := r.ReadCloser.Read(b[:min(len(b), 64<<10)])
	time.Sleep(time.Duration(int64(n) * int64(time.Second) / r.rate))
	return n, err
}
