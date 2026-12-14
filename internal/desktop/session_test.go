package desktop

import (
	"os"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"github.com/egoist/mygo/ui"
)

func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }

func TestCloseKeepsSession(t *testing.T) {
	w := mygo.NewWindow(mygo.WindowOptions{Title: "Vela", Content: ui.View(func() { ui.Text("Vela") })})
	tray := Attach(w, []byte("png"), func() (string, string) { return "Show Vela", "Quit Vela" }, func(func()) { ui.Text("Syncing") }, func() int { return 208 })
	w.Close()
	if w.IsDestroyed() {
		t.Fatal("closing the main window destroyed the session")
	}
	if w.IsVisible() || tray == nil {
		t.Fatal("expected a hidden window and a menu bar icon")
	}
	tray.Toggle()
	if !tray.panel.IsFlyout() || !tray.panel.IsVisible() || w.IsVisible() {
		t.Fatal("tray should show the panel alone")
	}
	tray.panel.Close()
	if tray.panel != nil || w.IsDestroyed() {
		t.Fatal("closing panel must release just the flyout")
	}
	tray.Toggle()
	tray.Toggle()
	if tray.panel != nil {
		t.Fatal("second click should hide panel")
	}
	tray.Toggle()
	tray.Open()
	if tray.panel != nil {
		t.Fatal("panel remained visible")
	}
	if !w.IsVisible() {
		t.Fatal("could not reopen the same window")
	}
	w.Close()
	if w.IsDestroyed() || w.IsVisible() {
		t.Fatal("repeat close did not hide window")
	}
}
