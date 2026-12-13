package syncer

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"vela/internal/engine"
)

const fixturePass = "temporary account password"

func portableFixture(t *testing.T, mode string) (*Service, Spec, string) {
	t.Helper()
	s, x, _ := fixture(t)
	p, err := engine.ReadProfiles(s.c.File, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Write(s.c.File, fixturePass); err != nil {
		t.Fatal(err)
	}
	if _, err = s.c.List(t.Context(), fixturePass); err != nil {
		t.Fatal(err)
	}
	x.Name = "Photos"
	x.Crypt = mode
	write(t, filepath.Join(x.Local, "旅行.txt"), "original")
	id := add(t, s, x, "temporary folder password")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	return s, x, id
}

func TestPortableConfig(t *testing.T) {
	s, x, id := portableFixture(t, "full")
	before := read(t, s.c.File)
	file := filepath.Join(t.TempDir(), "rclone.conf")
	data, err := s.ExportConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveExport(file, data); err != nil {
		t.Fatal(err)
	}
	if p, err := engine.ReadProfiles(file, fixturePass, true); err != nil || len(p) != 1 || p[x.Cloud] == nil {
		t.Fatal("unexpected keys", err)
	}
	if err = s.SaveExport(file, []byte("replace")); !errors.Is(err, ErrExportPath) || read(t, file) != string(data) {
		t.Fatal("replaced existing file")
	}
	if err = s.SaveExport(filepath.Join(x.Local, "secret.conf"), data); !errors.Is(err, ErrExportPath) {
		t.Fatal("exported into synced folder")
	}
	data, err = s.ExportConfig(true)
	if err != nil || bytes.Contains(data, []byte("password")) || bytes.Contains(data, []byte("Photos")) {
		t.Fatal("unprotected export", err)
	}
	file = filepath.Join(t.TempDir(), "portable.conf")
	if err = s.SaveExport(file, data); err != nil {
		t.Fatal(err)
	}
	p, err := engine.ReadProfiles(file, fixturePass, true)
	if err != nil || len(p) != 2 || p["Vela-Photos"]["remote"] != "test:remote" || read(t, s.c.File) != before {
		t.Fatal("bad crypt export", err)
	}
	if _, err = engine.ReadProfiles(file, "wrong", true); !errors.Is(err, engine.ErrLocked) {
		t.Fatal("wrong password accepted")
	}
	s.tasks[id].Locked = true
	if _, err = s.ExportConfig(true); err != ErrExportLocked {
		t.Fatal("silently omitted a key")
	}
	s.c.Clear()
	if _, err = s.ExportConfig(false); err != engine.ErrLocked {
		t.Fatal("exported locked vault")
	}
}
