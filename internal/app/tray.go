package app

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

const (
	trayHeader = 154
	trayRow    = 54
)

func (a *app) trayLabels() (string, string) { return a.tr("showVela"), a.tr("quitVela") }

func (a *app) trayHeight() int {
	if a.configLocked.Get() || a.loading.Get() || len(a.tasks.Get()) == 0 {
		return trayHeader
	}
	return trayHeader + 8 + min(4, len(a.tasks.Get()))*trayRow
}

func (a *app) trayPanel(open func()) {
	c := ui.Current()
	glass := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if glass.Get() {
			return s.Background(s.Transparent)
		}
		return s.Of(s.Radius(21), s.Background(s.LightDark(s.Hex("#f6f7fa"), s.Hex("#212329"))))
	}))
	show := func() {
		locked := a.configLocked.Peek()
		open()
		if locked && a.dialog.Peek() == "" {
			a.openCloud()
		}
	}
	ui.DynamicOn(a.lang.Get, func(string) {
		ui.Column().Style(s.Height(s.Fill), s.Padding(11, 12, 12, 12)).Children(func() {
			ui.Row().Style(s.Height(32), s.Padding(0, 3, 0, 6), s.Align(s.Center), s.Gap(7)).Children(func() {
				icon("vela", 20, blue)
				ui.Text("Vela").Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Spacer()
				ui.Show(func() bool { return !a.loading.Get() && !a.configLocked.Get() && a.dialog.Get() == "" }, func() {
					trayButton("settings", a.tr("settings"), func() { open(); a.dialog.Set("settings") })
				})
				trayButton("arrow-up-right", a.tr("showVela"), show)
			})
			ui.Box().Style(s.Height(9))
			a.traySummary(show)
			ui.Show(func() bool { return !a.loading.Get() && !a.configLocked.Get() && len(a.tasks.Get()) > 0 }, func() {
				ui.Box().Style(s.Height(8))
				ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
					ui.For(a.trayTasks, func(t syncer.Status) string { return t.ID }, func(t syncer.Status) {
						a.trayFolder(t, open)
					})
				})
			})
		})
	})
}

func trayButton(key, label string, click func()) {
	ui.Box().Style(s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.LightDark(s.RGBA(30, 47, 72, .055), s.RGBA(255, 255, 255, .08))),
		s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(click).Children(func() {
		icon(key, 16, s.Palette.Text)
	})
}

func (a *app) traySummary(show func()) {
	ui.Column().Style(s.Height(90), s.NoShrink(true), s.Radius(15), s.Overflow(s.Clip), s.Justify(s.Center), s.Padding(0, 16), s.Gap(5),
		s.Background(s.LightDark(s.Hex("#deedff"), s.Hex("#172f4d")))).Role(ui.RoleButton).Focusable().Label(a.tr("overview")).OnClick(show).Children(func() {
		ui.Dynamic(func() {
			ui.Image(lakes[ui.Current().Theme().Dark]).Fit(ui.FillBox).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Width(283), s.Height(s.Fill))
		})
		ui.Dynamic(func() {
			tasks := a.tasks.Get()
			heading, detail, glyph, done, total := a.summary(tasks)
			switch {
			case a.loading.Get():
				heading, detail, glyph = a.tr("loadingClouds"), "", ""
			case a.configLocked.Get():
				heading, detail, glyph = a.tr("unlockConfig"), a.tr("unlock")+"  ↗", ""
			case len(tasks) == 0:
				heading, detail, glyph = a.tr("empty"), a.tr("showVela")+"  ↗", ""
			case glyph == "circle-check":
				var latest int64
				for _, t := range tasks {
					latest = max(latest, t.Updated)
				}
				if latest > 0 {
					detail = a.msg("lastSync", map[string]any{"time": a.timestamp(time.Unix(latest, 0))})
				}
			}
			ui.Text(heading).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(s.LightDark(s.Hex("#143356"), s.Hex("#f8fbff"))), s.MaxWidth(208), s.MaxLines(2))
			if detail != "" {
				ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.LightDark(s.Hex("#364f70"), s.Hex("#d3e4fc"))), s.MaxWidth(198), s.MaxLines(2))
			}
			if glyph == "refresh-cw" {
				progress := -1.0
				if total > 0 {
					progress = min(1, float64(done)/float64(total))
				}
				ui.Box().Style(s.Height(2))
				ui.ProgressBar(progress).Style(s.Width(158), s.Height(4))
			}
		})
	})
}

// Keep the overview order within each group, surfacing active tasks first.
func (a *app) trayTasks() []syncer.Status {
	tasks := slices.Clone(a.tasks.Get())
	rank := func(t syncer.Status) int {
		switch {
		case t.State == "run":
			return 0
		case t.Locked || t.State == "error" || t.State == "review":
			return 1
		case t.State == "pause":
			return 2
		default:
			return 3
		}
	}
	slices.SortStableFunc(tasks, func(x, y syncer.Status) int { return rank(x) - rank(y) })
	return tasks
}

func (a *app) trayFolder(t syncer.Status, open func()) {
	label, _, color := a.status(t)
	ui.Row().Style(row, s.Height(trayRow), s.NoShrink(true), s.Radius(12), s.Padding(0, 12), s.Gap(12), s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(t.Name).OnClick(func() {
		open()
		if a.dialog.Peek() == "" {
			a.dialog.Set("detail:" + t.ID)
		}
	}).Children(func() {
		ui.Dynamic(func() {
			glyph := "cloud"
			for _, c := range a.clouds.Get() {
				if c.Name == t.Cloud {
					glyph = provider(c.Type)
					break
				}
			}
			ui.Box().Style(s.Width(34), s.Height(34), s.Radius(11), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Background(s.LightDark(s.RGBA(255, 255, 255, .9), s.RGBA(255, 255, 255, .08)))).Children(func() {
				icon(glyph, 20, blue)
			})
		})
		ui.Column().Style(grow, s.Gap(3)).Children(func() {
			ui.Text(t.Name).Style(s.FontWeight(s.Semibold), s.FontSize(14), compact).Tooltip(t.Name)
			ui.Text(t.Cloud).Style(muted, compact)
		})
		if t.State == "run" && t.Total > 0 {
			label = a.percent(min(1, float64(t.Done)/float64(t.Total)))
		}
		if t.State == "run" && t.Rate > 0 {
			label += " · " + a.size(t.Rate) + "/s"
		}
		if t.State == "ok" && !t.Locked {
			ui.Box().Label(label).Tooltip(label).Children(func() { icon("circle-check", 17, green) })
		} else {
			ui.Text(label).Style(s.TextColor(color), s.FontSize(12), s.NoShrink(true))
		}
	})
}
