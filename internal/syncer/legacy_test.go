package syncer

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"vela/internal/engine"
	"vela/internal/l10n"
)

// legacyTask is a task file as Vela saved it before 2026-12, with its
// schedule, status and history in Chinese. %q is the local folder.
const legacyTask = `{"History":[{"At":1765000300,"Name":"Photos","Message":"已校验 3 项变更"},{"At":1765000200,"Name":"Photos","Message":"云端目录不存在"},{"At":1765000100,"Name":"Photos","Message":"open /Users/me/Photos: no space left on device"}],` +
	`"Name":"Photos","Local":%q,"Cloud":"test","Remote":"remote","Direction":"both","Mirror":false,"Exclude":"","Frequency":"每小时","FromCloud":false,"Crypt":"","Remember":false,` +
	`"ID":"0123456789abcdef0123456789abcdef","State":"error","Message":"本地目录已替换或无法访问","Done":0,"Total":0,"Updated":1765000300,"Locked":false,` +
	`"Marker":{"Version":1,"ID":"","Mode":""},"LocalID":"","Base":null}`

// loadLegacy opens a service whose only task was saved before 2026-12.
func loadLegacy(t *testing.T) (*Service, string) {
	t.Helper()
	s, x, _ := fixture(t)
	home := filepath.Join(filepath.Dir(s.home), "saved")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(home, "0123456789abcdef0123456789abcdef.json"), fmt.Sprintf(legacyTask, x.Local))
	return s, home
}

func eventMessages(events []Event) []l10n.Message {
	var out []l10n.Message
	for _, e := range events {
		out = append(out, e.Message)
	}
	return out
}

func TestLegacyMessages(t *testing.T) {
	for text, want := range legacyMessages {
		if !want.Known() {
			t.Errorf("%s reads as unknown %q", text, want.Key)
		}
		if got := upgradeMessage(l10n.Message{Key: text}); got != want || upgradeMessage(got) != want {
			t.Errorf("%s read as %v", text, got)
		}
	}
	for text, want := range map[string]l10n.Message{
		"":                       {},
		"已校验 12 项变更":             verifiedChanges.Count(12),
		"已校验 1 项变更 ":             l10n.Failed,
		"read: connection reset": l10n.Failed,
		"busy":                   busy,
	} {
		if got := upgradeMessage(l10n.Message{Key: text}); got != want {
			t.Errorf("%q read as %v, want %v", text, got, want)
		}
	}
}

func TestLegacySchedules(t *testing.T) {
	for label, want := range legacySchedules {
		task := Task{Status: Status{Spec: Spec{Frequency: label}}}
		task.upgrade()
		if task.Frequency != want || !validFrequency(want) {
			t.Errorf("%s became %q", label, task.Frequency)
		}
		task.upgrade()
		if task.Frequency != want {
			t.Errorf("%s upgraded twice became %q", label, task.Frequency)
		}
	}
}

// Loading a task saved before 2026-12 reads its schedule, status and
// history, and loading it again, before or after it is saved in the
// current format, gives the same task.
func TestLoadLegacyTask(t *testing.T) {
	s, home := loadLegacy(t)
	var first Status
	var history []Event
	for i := range 3 {
		fresh, err := New(s.c.File, home)
		if err != nil {
			t.Fatal(err)
		}
		st := fresh.Statuses()[0]
		if i == 0 {
			first, history = st, fresh.History()
			want := []l10n.Message{verifiedChanges.Count(3), engine.ErrMissing, l10n.Failed}
			if st.Frequency != "60m" || st.State != "error" || st.Message != errReplaced || !slices.Equal(eventMessages(history), want) {
				t.Fatalf("loaded %+v %v", st, history)
			}
		} else if st != first || !slices.Equal(fresh.History(), history) {
			t.Fatalf("load %d gave %+v %v, want %+v %v", i, st, fresh.History(), first, history)
		}
		if i == 1 {
			// Save the task in the current format.
			if err = fresh.Edit(st.ID, "", st.Frequency); err != nil {
				t.Fatal(err)
			}
		}
		fresh.Close()
	}
}
