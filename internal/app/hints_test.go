package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

var shades = map[bool]string{false: "-light", true: "-dark"}

// hints returns the tips of the ⓘ hints on screen, after checking that
// each shows whole inside the window.
func hints(t *testing.T, a *app, tt *ui.Tester) []string {
	t.Helper()
	var tips []string
	for _, n := range tt.AccessAll() {
		if n.Name != a.tr("moreInfo") {
			continue
		}
		if b := n.Bounds; b.W < 18 || b.H < 18 || b.X < 0 || b.Y < 0 || b.X+b.W > 930 || b.Y+b.H > 620 {
			t.Errorf("%q cut or off-screen: %+v", n.Description, b)
		}
		tips = append(tips, n.Description)
	}
	return tips
}

func wantHints(t *testing.T, a *app, tt *ui.Tester, keys ...string) {
	t.Helper()
	tips := hints(t, a, tt)
	for _, key := range keys {
		if !slices.Contains(tips, a.tr(key)) {
			t.Errorf("%s: no hint %s in %q", a.lang.Peek(), key, tips)
		}
	}
}

// hover rests the pointer on the hint whose tip is the text of key until the tip shows.
func hover(t *testing.T, a *app, tt *ui.Tester, key string) {
	t.Helper()
	for _, n := range tt.AccessAll() {
		if n.Name == a.tr("moreInfo") && n.Description == a.tr(key) {
			tt.MoveTo(n.Bounds.Center())
			tt.Advance(time.Second)
			if !tt.HasExactText(a.tr(key)) {
				t.Fatalf("tip %s did not show: %q", key, tt.Texts())
			}
			return
		}
	}
	t.Fatalf("no hint %s", key)
}

// The empty overview walks through the three steps to a first sync, the
// first ticked once a cloud is connected, and leaves once a sync exists.
func TestWelcomeGuide(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans", "ja"} {
		for _, dark := range []bool{false, true} {
			a := newApp(nil)
			a.chooseLanguage(lang)
			tt := ui.NewTester(a.view, 930, 620)
			tt.SetDark(dark)
			tt.Advance(350 * time.Millisecond)
			for _, key := range []string{"guideIntro", "guideConnect", "guideConnectHint", "guideAdd", "guideAddHint", "guideKeep", "guideKeepHint", "config"} {
				r, ok := tt.Find(a.tr(key))
				if !ok || r.W <= 0 || r.X+r.W > 930 || r.Y+r.H > 620 {
					t.Errorf("%s %s: %+v", lang, key, r)
				}
			}
			capture(t, "guide-"+lang+shades[dark], tt.Image)
			preview := preview()
			a.clouds.Set(preview.clouds.Peek())
			tt.Advance(350 * time.Millisecond)
			if !tt.HasExactText(a.tr("add")) || tt.HasExactText(a.tr("config")) {
				t.Fatal(lang, "connected guide", tt.Texts())
			}
			capture(t, "guide-connected-"+lang+shades[dark], tt.Image)
			a.tasks.Set(preview.tasks.Peek())
			tt.Advance(350 * time.Millisecond)
			if tt.HasExactText(a.tr("guideConnect")) || !tt.HasExactText(a.tasks.Peek()[0].Name) {
				t.Fatal(lang, "guide stayed with a sync", tt.Texts())
			}
			tt.Close()
		}
	}
}

// Settings explain the master password, the Keychain, the proxy and the
// export with a hint each, in every language.
func TestSettingsHints(t *testing.T) {
	for _, lang := range languages {
		a := preview()
		a.chooseLanguage(lang)
		a.keychain = &memoryKeychain{}
		a.dialog.Set("settings")
		tt := ui.NewTester(a.view, 930, 620)
		tt.Advance(350 * time.Millisecond)
		wantHints(t, a, tt, "infoProxy", "infoVault", "infoKeychain", "infoExport")
		if lang == "en" || lang == "zh-Hans" {
			hover(t, a, tt, "infoVault")
			capture(t, "settings-hint-"+lang, tt.Image)
		}
		tt.Close()
	}
}

// The details explain the sync mode, the schedule, what is left out and
// skipped items, and the review explains a conflict copy.
func TestDetailsHints(t *testing.T) {
	for _, lang := range languages {
		a := preview()
		a.chooseLanguage(lang)
		tasks := slices.Clone(a.tasks.Peek())
		tasks[1].Direction, tasks[1].Mirror = "up", true
		tasks[1].Frequency = "60m"
		tasks[1].Skipped = &syncer.Skips{Paths: []string{"link", "CON"}}
		a.tasks.Set(tasks)
		a.dialog.Set("detail:" + tasks[1].ID)
		tt := ui.NewTester(a.view, 930, 620)
		tt.Advance(350 * time.Millisecond)
		wantHints(t, a, tt, "infoMirrorUp", "infoFrequency", "infoIgnored", "skippedHint")
		if tt.HasExactText(a.tr("skippedHint")) {
			t.Error(lang, "skipped explanation still shown inline")
		}
		if lang == "en" || lang == "zh-Hans" {
			hover(t, a, tt, "infoMirrorUp")
			capture(t, "detail-hint-"+lang, tt.Image)
		}
		tt.Close()
	}
	a := preview()
	for _, m := range []struct {
		direction string
		mirror    bool
	}{{"both", false}, {"up", false}, {"down", false}, {"up", true}, {"down", true}} {
		if key := modeInfo(m.direction, m.mirror); a.tr(key) == key {
			t.Errorf("%v has no hint", m)
		}
	}
}

// Every button in a folder's row names what it does on hover, and an
// encrypted folder says how.
func TestRowTooltips(t *testing.T) {
	a := preview()
	a.chooseLanguage("en")
	tasks := slices.Clone(a.tasks.Peek())
	tasks[1].Crypt = "full"
	a.tasks.Set(tasks)
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	tt.Advance(350 * time.Millisecond)
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleButton && n.Name == "" {
			t.Errorf("unnamed button at %+v", n.Bounds)
		}
	}
	for _, label := range []string{a.tr("pauseSync"), a.tr("runNow"), a.tr("resumeSync"), a.tr("details"), a.tr("sidebarHide"), a.tr("addCloud"), a.tr("settings")} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal(label, tt.Texts())
		}
		tt.MoveTo(r.Center())
		tt.Advance(time.Second)
		if !tt.HasExactText(label) {
			t.Errorf("no tooltip on %q", label)
		}
		if label == a.tr("details") {
			capture(t, "row-tooltip-en", tt.Image)
		}
		tt.MoveTo(ui.Point{X: 600, Y: 610})
		tt.Advance(time.Second)
	}
	lock, ok := tt.Find(a.tr("encryptedCloud"))
	if !ok {
		t.Fatal("encrypted folder has no tooltip")
	}
	tt.MoveTo(lock.Center())
	tt.Advance(time.Second)
	if !tt.HasExactText(a.tr("encryptedCloud")) {
		t.Fatal("lock tooltip did not show", tt.Texts())
	}
	capture(t, "row-lock-tooltip-en", tt.Image)
}
