package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testKeys struct {
	values map[string]string
	reads  int
}

func (k *testKeys) Get(ref string) ([]byte, error)     { k.reads++; return []byte(k.values[ref]), nil }
func (k *testKeys) Set(ref string, value []byte) error { k.values[ref] = string(value); return nil }
func (k *testKeys) Delete(ref string) error            { delete(k.values, ref); return nil }

func restartWithKeys(t *testing.T, s *Service, keys *testKeys, id string) *Service {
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
	fresh.UseFolderKeys(keys)
	return fresh
}

func TestFolderKeySession(t *testing.T) {
	s, x, id := portableFixture(t, "files")
	keys := &testKeys{values: map[string]string{}}
	if s.Statuses()[0].KeyRef != "" {
		t.Fatal("remember must be opt-in")
	}
	fresh := restartWithKeys(t, s, keys, id)
	if _, err := fresh.loadClouds(t.Context(), fixturePass); err != nil {
		t.Fatal(err)
	}
	if err := fresh.Unlock(id, "wrong password", true); err != nil {
		t.Fatal(err)
	}
	fresh.jobs.Wait()
	if !fresh.Statuses()[0].Locked || len(keys.values) != 0 {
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
	if state.Locked || state.KeyRef == "" || keys.values[state.KeyRef] != pass || strings.Contains(read(t, fresh.home+"/"+id+".json"), pass) {
		t.Fatal("invalid credential storage", state)
	}
	next := restartWithKeys(t, fresh, keys, id)
	if _, err := next.loadClouds(t.Context(), "wrong master"); err == nil || keys.reads != 0 || !next.Statuses()[0].Locked {
		t.Fatal("tried to unlock before authentication")
	}
	if _, err := next.loadClouds(t.Context(), fixturePass); err != nil || keys.reads != 1 || next.Statuses()[0].Locked {
		t.Fatal("did not restore", err)
	}
	if err := os.Mkdir(x.Local+"/Album", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/Album/photo.jpg", "test photo")
	next.runDue(time.Now().Add(time.Hour))
	next.jobs.Wait()
	files, err := os.ReadDir(filepath.Join(filepath.Dir(x.Local), "cloud", x.Remote, "data", "Album"))
	if err != nil || len(files) != 1 || strings.Contains(files[0].Name(), "photo") {
		t.Fatal("expected clear folder with encrypted filename", err, files, next.Statuses())
	}
	if err = next.Pause(id); err != nil {
		t.Fatal(err)
	}
	paused := restartWithKeys(t, next, keys, id)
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
	if len(keys.values) != 0 {
		t.Fatal("retained key after removal")
	}
}
