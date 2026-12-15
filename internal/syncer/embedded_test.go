package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vela/internal/engine"
)

// A journal left by a stopped run does not need a new review. The next run
// plans from the files it finds and clears the journal when it succeeds.
func TestInterruptedRunConverges(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/one", "first")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	write(t, x.Local+"/one", "next")
	op := Operation{Run: "fixture", Path: "one", Action: "up", Phase: "backup", History: "fixture/one"}
	if err := s.journal(id, op); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if read(t, r+"/one") != "next" || s.interrupted(id) {
		t.Fatal("did not finish the interrupted change")
	}
}

func TestBackupFailureKeepsBaseline(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/one", "first")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	before := digest(s.tasks[id].Base)
	write(t, r+"/one", "cloud rewrite")
	write(t, filepath.Join(filepath.Dir(x.Local), ".vela-history"), "occupied")
	run(t, s, id, "", "error")
	if read(t, x.Local+"/one") != "first" || digest(s.tasks[id].Base) != before {
		t.Fatal("unverified baseline")
	}
}

func TestNoExternalBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("RCLONE_CONFIG", filepath.Join(t.TempDir(), "unavailable"))
	s, x, r := fixture(t)
	write(t, x.Local+"/note", "content")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, r+"/note") != "content" {
		t.Fatal("did not sync")
	}
}

func TestEmbeddedScale(t *testing.T) {
	if os.Getenv("VELA_SCALE") != "1" {
		t.Skip("explicit large fixture")
	}
	for _, tt := range []struct {
		name  string
		files int
		size  int64
	}{{"small", 10000, 128}, {"large", 1, 1 << 30}} {
		t.Run(tt.name, func(t *testing.T) {
			s, x, r := fixture(t)
			for i := range tt.files {
				f, e := os.Create(filepath.Join(x.Local, fmt.Sprintf("%05d", i)))
				if e != nil {
					t.Fatal(e)
				}
				if e = f.Truncate(tt.size); e != nil {
					t.Fatal(e)
				}
				if e = f.Close(); e != nil {
					t.Fatal(e)
				}
			}
			id := add(t, s, x, "")
			start := time.Now()
			run(t, s, id, "", "review")
			p := s.Plan(id)
			if len(p.Changes) != tt.files {
				t.Fatal("plan")
			}
			t.Log("preview", time.Since(start))
			start = time.Now()
			run(t, s, id, p.Digest, "ok")
			t.Log("sync with verification", time.Since(start))
			files, e := os.ReadDir(r)
			if e != nil || len(files) != tt.files+1 {
				t.Fatal("incomplete transfer")
			}
		})
	}
}

func TestImportSourceProtectedAfterRestart(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "state")
	file := filepath.Join(home, "accounts.conf")
	source := filepath.Join(root, "config", "rclone.conf")
	if err := os.Mkdir(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	const text = "[s3]\ntype = s3\naccess_key_id = test\nsecret_access_key = fixture\n"
	write(t, source, text)
	p, err := engine.ReadProfiles(source, "", false)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(file, home)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetConfigPassword("", "local-test-only"); err != nil {
		t.Fatal(err)
	}
	err = s.AddAccounts(p, source)
	s.Close()
	if err != nil || read(t, source) != text {
		t.Fatal("import", err)
	}
	s, err = New(file, home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.checkRoots(Spec{Local: filepath.Dir(source)}, ""); err != errPrivateRoot {
		t.Fatal("config source exposed", err)
	}
}

func TestUnavailableAccountPausesBeforeScheduling(t *testing.T) {
	s, x, _ := fixture(t)
	x.Frequency = "1m"
	write(t, x.Local+"/note", "content")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	write(t, s.c.File, "[test]\ntype = unsupported\n")
	if _, err := s.Clouds(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := s.Statuses()[0]; st.State != "pause" || st.Message != engine.ErrUnsupported {
		t.Fatal(st)
	}
	if !s.runDue(time.Now().Add(time.Hour)).IsZero() {
		t.Fatal("scheduled missing account")
	}
}

func TestRestartDuringVerification(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/note", "old")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	base := digest(s.tasks[id].Base)
	write(t, x.Local+"/note", "new")
	write(t, r+"/note", "incomplete")
	if err := s.journal(id, Operation{Run: "run", Phase: "verify", History: "run"}); err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(filepath.Dir(s.home), "restarted")
	if err := os.Mkdir(restored, 0700); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".json", ".pending"} {
		write(t, filepath.Join(restored, id+suffix), read(t, filepath.Join(s.home, id+suffix)))
	}
	fresh, err := New(s.c.File, restored)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	fresh.c.Test = true
	if fresh.Statuses()[0].State != "pause" {
		t.Fatal("unexpected restart")
	}
	// Both sides changed since the last verified run, so both versions stay.
	run(t, fresh, id, "", "ok")
	if digest(fresh.tasks[id].Base) == base || read(t, x.Local+"/note") != "incomplete" || read(t, r+"/note") != "incomplete" {
		t.Fatal("cloud version not kept")
	}
	for _, dir := range []string{x.Local, r} {
		kept, _ := filepath.Glob(dir + "/note (conflict *)")
		if len(kept) != 1 || read(t, kept[0]) != "new" {
			t.Fatal("local version not kept in", dir)
		}
	}
}

func TestEncryptedCloudHistory(t *testing.T) {
	s, x, _ := fixture(t)
	x.Crypt = "full"
	const pass = "fixture password"
	write(t, x.Local+"/file", "first")
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	write(t, x.Local+"/file", "second")
	run(t, s, id, "", "ok")
	ctx := t.Context()
	ep, err := s.c.open(ctx, x, pass, s.tasks[id].Marker)
	if err != nil {
		t.Fatal(err)
	}
	defer ep.close()
	top, err := ep.history(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := top.List(ctx, "")
	if err != nil || len(runs) != 1 {
		t.Fatal("history", err)
	}
	h, err := ep.history(ctx, runs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := h.Read(ctx, "file", 128)
	if err != nil || string(before) != "first" {
		t.Fatal("encrypted backup", err)
	}
	after, err := ep.data.Read(ctx, "file", 128)
	if err != nil || string(after) != "second" {
		t.Fatal("encrypted replacement", err)
	}
}
