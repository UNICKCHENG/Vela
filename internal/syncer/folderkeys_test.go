package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// restart opens the same account vault and task in a new session.
func restart(t *testing.T, s *Service, id string) *Service {
	t.Helper()
	dir, err := os.MkdirTemp(filepath.Dir(s.home), "new-session-")
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, id+".json"), read(t, filepath.Join(s.home, id+".json")))
	fresh, err := New(s.c.File, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fresh.Close)
	fresh.c.Test = true
	return fresh
}

func TestFolderKeySession(t *testing.T) {
	s, x, id := portableFixture(t, "files")
	if s.Statuses()[0].KeyRef != "" {
		t.Fatal("remember must be opt-in")
	}
	fresh := restart(t, s, id)
	if _, err := fresh.loadClouds(t.Context(), fixturePass); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Unlock(id, "wrong password", true); err != nil {
		t.Fatal(err)
	}
	fresh.jobs.Wait()
	if v := fresh.Statuses()[0]; !v.Locked || v.KeyRef != "" {
		t.Fatal("remembered invalid password")
	}
	const pass = "temporary folder password"
	if err := fresh.Unlock(id, pass, true); err != nil {
		t.Fatal(err)
	}
	fresh.jobs.Wait()
	if err := fresh.Edit(id, "", "1m"); err != nil {
		t.Fatal(err)
	}
	state := fresh.Statuses()[0]
	if key, err := fresh.c.FolderKey(state.KeyRef); err != nil || key != pass || state.Locked || state.KeyRef == "" {
		t.Fatal("invalid credential storage", state, err)
	}
	for _, file := range []string{fresh.home + "/" + id + ".json", s.c.File} {
		if strings.Contains(read(t, file), pass) {
			t.Fatal("folder password stored in the clear in", file)
		}
	}
	next := restart(t, fresh, id)
	if _, err := next.loadClouds(t.Context(), "wrong master"); err == nil || !next.Statuses()[0].Locked {
		t.Fatal("tried to unlock before authentication")
	}
	if _, err := next.loadClouds(t.Context(), fixturePass); err != nil || next.Statuses()[0].Locked {
		t.Fatal("did not restore", err)
	}
	if err := os.Mkdir(x.Local+"/Album", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/Album/photo.jpg", "test photo")
	next.runDue(time.Now().Add(time.Hour))
	next.jobs.Wait()
	files, err := os.ReadDir(filepath.Join(filepath.Dir(x.Local), "cloud", x.Remote, "Album"))
	if err != nil || len(files) != 1 || strings.Contains(files[0].Name(), "photo") {
		t.Fatal("expected clear folder with encrypted filename", err, files, next.Statuses())
	}
	if err = next.Pause(id); err != nil {
		t.Fatal(err)
	}
	paused := restart(t, next, id)
	if _, err = paused.loadClouds(t.Context(), fixturePass); err != nil {
		t.Fatal(err)
	}
	paused.runDue(time.Now().Add(time.Hour))
	paused.jobs.Wait()
	if v := paused.Statuses()[0]; v.State != "pause" || v.Locked {
		t.Fatal("lost manual pause", v)
	}
	if err = paused.Remove(id); err != nil {
		t.Fatal(err)
	}
	paused.jobs.Wait()
	if key, err := paused.c.FolderKey(state.KeyRef); err != nil || key != "" {
		t.Fatal("retained key after removal", err)
	}
}
