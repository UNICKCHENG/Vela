package syncer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCustomFrequencyAndActivity(t *testing.T) {
	for _, bad := range []string{"0m", "1.5m", "-3m", "2h", "m", "9999999999999999m", ""} {
		if validFrequency(bad) {
			t.Fatal("accepted", bad)
		}
	}
	if interval("1m") != time.Minute || interval("23m") != 23*time.Minute {
		t.Fatal("custom minutes")
	}
	s, x, _ := fixture(t)
	x.Frequency = "23m"
	write(t, x.Local+"/notes.txt", "first")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	if s.Statuses()[0].Activity != nil {
		t.Fatal("preview counted")
	}
	run(t, s, id, s.Plan(id).Digest, "ok")
	status := s.Statuses()[0]
	first := time.Unix(status.Updated, 0)
	if status.Activity.Days[first.Format(time.DateOnly)] != 1 {
		t.Fatal("missing transfer")
	}
	if next := s.runDue(first.Add(time.Minute)); !next.Equal(first.Add(23 * time.Minute)) {
		t.Fatal("deadline", next)
	}
	if err := s.Edit(id, "", "0m"); err == nil {
		t.Fatal("accepted zero")
	}
	if err := s.Edit(id, "", "7m"); err != nil {
		t.Fatal(err)
	}
	if next := s.runDue(first.Add(6 * time.Minute)); !next.Equal(first.Add(7 * time.Minute)) {
		t.Fatal("edited deadline", next)
	}
	s.runDue(first.Add(7 * time.Minute))
	s.jobs.Wait()
	if s.Statuses()[0].State != "ok" || len(s.History()) != 2 || s.Statuses()[0].Activity.Days[first.Format(time.DateOnly)] != 1 {
		t.Fatal("empty check counted or failed to run")
	}
	saved := filepath.Join(filepath.Dir(s.home), "saved")
	if err := os.Mkdir(saved, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(saved, id+".json"), read(t, filepath.Join(s.home, id+".json")))
	fresh, err := New(s.c.File, saved)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	state := fresh.Statuses()[0]
	if state.Frequency != "7m" || state.Activity.Days[first.Format(time.DateOnly)] != 1 {
		t.Fatal("did not persist")
	}
	if err := s.Pause(id); err != nil {
		t.Fatal(err)
	}
	if next := s.runDue(first.Add(time.Hour)); !next.IsZero() {
		t.Fatal("paused task scheduled")
	}
}

func TestActivityRetention(t *testing.T) {
	now := time.Now()
	var task Task
	task.recordChanges(now.AddDate(0, 0, -150), 5)
	task.recordChanges(now, 2)
	task.recordChanges(now, 3)
	if len(task.Activity.Days) != 1 || task.Activity.Days[now.Format(time.DateOnly)] != 5 {
		t.Fatal(task.Activity)
	}
	prev := task.Activity
	task.recordChanges(now.AddDate(0, 0, 130), 1)
	if len(task.Activity.Days) != 1 || prev.Days[now.Format(time.DateOnly)] != 5 {
		t.Fatal("retention or snapshot")
	}
}

func TestLinkExistingEncryptedFolder(t *testing.T) {
	s, x, _ := fixture(t)
	const password = "sample password"
	x.Crypt = "full"
	write(t, x.Local+"/doc.txt", "source")
	id := add(t, s, x, password)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	x.FromCloud = true
	if _, err := s.Add(t.Context(), x, password); err == nil {
		t.Fatal("accepted non-empty local folder")
	}
	x.Local = filepath.Join(filepath.Dir(x.Local), "new-mac")
	if err := os.Mkdir(x.Local, 0700); err != nil {
		t.Fatal(err)
	}
	id = add(t, s, x, password)
	run(t, s, id, "", "review")
	p := s.Plan(id)
	if len(p.Changes) != 1 || p.Changes[0].Action != "down" {
		t.Fatal("unsafe first sync", p)
	}
	run(t, s, id, p.Digest, "ok")
	if read(t, x.Local+"/doc.txt") != "source" {
		t.Fatal("not restored")
	}
	write(t, x.Local+"/doc.txt", "new version")
	run(t, s, id, "", "ok")
	if s.Statuses()[0].Activity.Days[time.Now().Format(time.DateOnly)] != 2 {
		t.Fatal("missing activity")
	}
}
