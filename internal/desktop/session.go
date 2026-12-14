// Package desktop connects the main window to MyGo's desktop lifecycle.
package desktop

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const PanelWidth = 368

type Session struct {
	main, panel *mygo.Window
	tray        *mygo.Tray
	quitting    bool
	view        func(open func())
	height      func() int
}

// Attach keeps the main window and its sync session alive until explicit quit.
// The lightweight panel is allocated on the first click.
func Attach(w *mygo.Window, icon []byte, labels func() (string, string), view func(func()), height func() int) *Session {
	tray, err := mygo.NewTray(mygo.TrayOptions{ID: "vela", Icon: icon, IconIsTemplate: true, ToolTip: "Vela"})
	if err != nil {
		return nil
	}
	s := &Session{main: w, tray: tray, view: view, height: height}
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { s.quitting = true })
	mygo.App.OnQuitCanceled(func() { s.quitting = false })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	mygo.App.OnActivate(func(visible bool) {
		if !s.quitting && !visible {
			s.Open()
		}
	})
	w.OnClose(s.hideOnClose(w))
	tray.OnClick(s.Toggle)
	tray.OnRightClick(func() {
		if s.panel != nil {
			s.panel.Close()
		}
		open, quit := labels()
		// AppKit consumes primary clicks while a menu is installed.
		tray.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{ID: "open", Label: open, Click: func(*mygo.MenuItem, *mygo.Window) { s.Open() }},
			mygo.Separator(), {Role: mygo.RoleQuit, Label: quit},
		}))
		defer tray.SetMenu(nil)
		tray.PopUpMenu()
	})
	return s
}

func (s *Session) hideOnClose(w *mygo.Window) func(*mygo.CloseEvent) {
	return func(e *mygo.CloseEvent) {
		if !s.quitting {
			e.PreventDefault()
			w.Hide()
		}
	}
}

func (s *Session) Open() {
	if s.panel != nil {
		s.panel.Close()
	}
	if s.main.IsMinimized() {
		s.main.Restore()
	}
	s.main.Show()
	s.main.Focus()
}

func (s *Session) Toggle() {
	if s.panel != nil {
		s.panel.Close()
		return
	}
	s.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: s.tray, Placement: mygo.PlacementBottom, Gap: 5,
		Width: PanelWidth, Height: s.height(), Focusable: true, Shadow: true, Popover: true,
		Content: ui.View(func() {
			ui.Watch(s.height, func(h, prev int) {
				if prev != 0 && s.panel != nil {
					s.panel.SetSize(PanelWidth, h)
				}
			})
			s.view(s.Open)
		}),
	})
	s.panel.OnClosed(func() { s.panel = nil })
}
