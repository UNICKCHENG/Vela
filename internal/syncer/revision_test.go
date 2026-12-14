package syncer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditPreviewAndRescan(t *testing.T) {
	s, x, old := fixture(t)
	write(t, x.Local+"/one", "original")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	x = s.Statuses()[0].Spec
	before := read(t, s.home+"/"+id+".json")
	x.Crypt = "files"
	if _, err := s.PreviewEdit(t.Context(), id, x, "sample password"); err == nil {
		t.Fatal("changed encryption in place")
	}
	x.Remote = "remote/nested"
	if _, err := s.PreviewEdit(t.Context(), id, x, "sample password"); err == nil {
		t.Fatal("accepted nested target")
	}
	x.Remote = "new"
	target := filepath.Join(filepath.Dir(old), x.Remote)
	preview := func() *Revision {
		r, err := s.PreviewEdit(t.Context(), id, x, "sample password")
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Plan().Changes) != 1 || r.Plan().Changes[0].Action != "up" {
			t.Fatal(r.Plan())
		}
		return r
	}
	stale := preview()
	if read(t, s.home+"/"+id+".json") != before || s.Statuses()[0].Remote != "remote" {
		t.Fatal("preview modified saved task")
	}
	if err := s.Pause(id); err != nil {
		t.Fatal(err)
	}
	if s.ApplyEdit(stale) == nil {
		t.Fatal("ignored pause after preview")
	}
	r := preview()
	write(t, x.Local+"/two", "added later")
	if err := s.ApplyEdit(r); err != nil {
		t.Fatal(err)
	}
	s.jobs.Wait()
	if _, err := os.Stat(target); !os.IsNotExist(err) || s.Statuses()[0].State != "review" {
		t.Fatal("changed plan written without review", err, s.Statuses())
	}
	run(t, s, id, s.Plan(id).Digest, "ok")
	if read(t, old+"/one") != "original" || read(t, old+"/.vela.json") == read(t, target+"/.vela.json") {
		t.Fatal("old target changed or reused identity")
	}
	if mode, err := s.Inspect(t.Context(), x.Cloud, x.Remote); err != nil || mode != "files" {
		t.Fatal(mode, err)
	}
}

func TestEditDirectionAndMirror(t *testing.T) {
	s, x, root := fixture(t)
	x.Direction = "up"
	write(t, x.Local+"/keep", "local")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	write(t, root+"/extra", "cloud")
	run(t, s, id, "", "ok")
	x = s.Statuses()[0].Spec
	x.Mirror = true
	r, err := s.PreviewEdit(t.Context(), id, x, "")
	if err != nil || len(r.Plan().Changes) != 1 || r.Plan().Changes[0].Action != "removeRemote" || !r.Plan().Risk {
		t.Fatal("mirror should only remove extra file", err)
	}
	x.Mirror = false
	x.Direction = "both"
	r, err = s.PreviewEdit(t.Context(), id, x, "")
	if err != nil || len(r.Plan().Changes) != 1 || r.Plan().Changes[0].Action != "down" {
		t.Fatal("two-way should fetch extra file", err)
	}
	if err = s.ApplyEdit(r); err != nil {
		t.Fatal(err)
	}
	s.jobs.Wait()
	if read(t, x.Local+"/extra") != "cloud" || s.Statuses()[0].State != "ok" {
		t.Fatal(s.Statuses())
	}
}

func TestEditDownloadToTwoWay(t *testing.T) {
	s, x, root := fixture(t)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, root+"/one", "original")
	x.Direction = "down"
	x.FromCloud = true
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	x = s.Statuses()[0].Spec
	x.Direction = "both"
	write(t, x.Local+"/two", "local")
	r, err := s.PreviewEdit(t.Context(), id, x, "")
	if err != nil {
		t.Fatal(err)
	}
	if changes := r.Plan().Changes; len(changes) != 1 || changes[0].Action != "up" {
		t.Fatal(changes)
	}
	if err = s.ApplyEdit(r); err != nil {
		t.Fatal(err)
	}
	s.jobs.Wait()
	if s.Statuses()[0].State != "ok" || read(t, root+"/two") != "local" {
		t.Fatal(s.Statuses())
	}
}
