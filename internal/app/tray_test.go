package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/desktop"
	"vela/internal/syncer"
)

func TestTrayPanel(t *testing.T) {
	for _, lang := range languages {
		a := preview()
		a.chooseLanguage(lang)
		opened := false
		tt := ui.NewTester(func() { a.trayPanel(func() { opened = true }) }, desktop.PanelWidth, float32(a.trayHeight()))
		tt.Advance(350 * time.Millisecond)
		capture(t, "tray-light-"+lang, tt.Image)
		tt.SetDark(true)
		tt.Advance(350 * time.Millisecond)
		capture(t, "tray-"+lang, tt.Image)
		for _, key := range []string{"showVela", "settings"} {
			bounds, ok := tt.Find(a.tr(key))
			if !ok || bounds.X < 0 || bounds.X+bounds.W > desktop.PanelWidth || bounds.Y+bounds.H > float32(a.trayHeight()) {
				t.Error(lang, key, bounds)
			}
		}
		name := a.tasks.Peek()[0].Name
		if err := tt.Click(name); err != nil || !opened || a.dialog.Peek() != "detail:"+a.tasks.Peek()[0].ID {
			t.Fatal(lang, err, tt.Texts())
		}
		done := a.tasks.Peek()[0]
		done.State = "ok"
		done.Updated = time.Now().Unix()
		a.tasks.Set([]syncer.Status{done})
		tt.Resize(desktop.PanelWidth, float32(a.trayHeight()))
		tt.Advance(350 * time.Millisecond)
		if !tt.HasExactText(a.tr("complete")) || !tt.HasExactText(a.msg("lastSync", map[string]any{"time": a.timestamp(time.Unix(done.Updated, 0))})) {
			t.Fatal(tt.Texts())
		}
		capture(t, "tray-done-"+lang, tt.Image)
		a.configLocked.Set(true)
		tt.Resize(desktop.PanelWidth, float32(a.trayHeight()))
		tt.Advance(350 * time.Millisecond)
		if tt.HasExactText(name) || !tt.HasExactText(a.tr("unlockConfig")) {
			t.Fatal("locked panel disclosed files", tt.Texts())
		}
		tt.Close()
	}
}
