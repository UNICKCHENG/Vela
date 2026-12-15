package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCustomFrequency(t *testing.T) {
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
	run(t, s, id, s.Plan(id).Digest, "ok")
	first := time.Unix(s.Statuses()[0].Updated, 0)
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
	if s.Statuses()[0].State != "ok" || len(s.History()) != 2 {
		t.Fatal("scheduled check failed to run")
	}
	saved := filepath.Join(filepath.Dir(s.home), "saved")
	if err := os.Mkdir(saved, 0700); err != nil {
		t.Fatal(err)
	}
	// Versions before 2026-12 also stored per-day counts for a heatmap.
	old := strings.Replace(read(t, filepath.Join(s.home, id+".json")), `"Locked"`, `"Activity":{"Days":{"2026-12-01":3}},"Locked"`, 1)
	if !strings.Contains(old, "Activity") {
		t.Fatal("fixture")
	}
	write(t, filepath.Join(saved, id+".json"), old)
	fresh, err := New(s.c.File, saved)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if state := fresh.Statuses()[0]; state.Frequency != "7m" {
		t.Fatal("did not persist")
	}
	if err := fresh.Edit(id, "", "7m"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(t, filepath.Join(saved, id+".json")), "Activity") {
		t.Fatal("kept heatmap data")
	}
	if err := s.Pause(id); err != nil {
		t.Fatal(err)
	}
	if next := s.runDue(first.Add(time.Hour)); !next.IsZero() {
		t.Fatal("paused task scheduled")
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
	if s.History()[0].Message != verifiedChanges.Count(1) {
		t.Fatal("missing upload", s.History()[0])
	}
}

// A scheduled folder retries after an error by itself. The wait starts at a
// minute and doubles up to the folder's interval, measured from the attempt.
func TestErrorRetriesWithBackoff(t *testing.T) {
	s, x, r := fixture(t)
	x.Frequency = "3m"
	write(t, x.Local+"/a", "one")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if err := os.Rename(r, r+"-offline"); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "error")
	attempts := len(s.History())
	wait := func(want time.Duration) time.Time {
		t.Helper()
		now := time.Now()
		next := s.runDue(now)
		// Attempt times are kept in whole seconds.
		if d := next.Sub(now); d <= want-2*time.Second || d > want {
			t.Fatalf("retry in %v, want %v", d, want)
		}
		if len(s.History()) != attempts {
			t.Fatal("retried before the wait")
		}
		return next
	}
	retry := func(at time.Time, want string) {
		t.Helper()
		s.runDue(at)
		s.jobs.Wait()
		attempts++
		if st := s.Statuses()[0]; len(s.History()) != attempts || st.State != want {
			t.Fatalf("want %s after retry, got %s %s", want, st.State, st.Message)
		}
	}
	retry(wait(time.Minute), "error")
	retry(wait(2*time.Minute), "error")
	retry(wait(3*time.Minute), "error")
	next := wait(3 * time.Minute)
	if err := os.Rename(r+"-offline", r); err != nil {
		t.Fatal(err)
	}
	retry(next, "ok")
	if err := os.Rename(r, r+"-offline"); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "error")
	attempts++
	wait(time.Minute)
	if err := s.Pause(id); err != nil {
		t.Fatal(err)
	}
	if !s.runDue(time.Now().Add(time.Hour)).IsZero() {
		t.Fatal("paused folder retried")
	}
}
