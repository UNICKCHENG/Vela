package app

import (
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
)

var selectionMotion = ui.Animate(&ui.Transition{Colors: true, Position: true, Animation: ui.Animation{Duration: 170 * time.Millisecond}})

func (a *app) label(key string) func() string {
	return func() string { a.lang.Get(); return a.tr(key) }
}

func (a *app) settings() {
	ui.Text(a.label("settings")).Style(s.FontSize(21), s.FontWeight(s.Bold))
	ui.Text(a.label("language")).Style(strong)
	a.languageSetting()
	ui.Text(a.label("appearance")).Style(strong, s.Padding(4, 0, 0, 0))
	a.themeSetting()
	ui.Column().Style(s.Padding(14, 16), s.Radius(13), s.Background(s.LightDark(s.Hex("#f3f6fa"), s.Hex("#2a303a")))).Children(func() {
		ui.Row().Style(row).Children(func() {
			ui.Text("rclone").Style(strong)
			ui.Text(engine.Version).Style(muted)
			ui.Spacer()
			ui.Show(func() bool { return a.testRoot == "" && !a.configLocked.Get() && len(a.clouds.Get()) > 0 }, func() {
				ui.Button(a.label("exportConfig")).Style(s.TextColor(blue)).OnClick(func() { a.dialog.Set("export") })
			})
		})
		ui.Text(a.label("embedded")).Style(muted, s.Padding(6, 0, 0, 0))
	})
	ui.Row().Style(row, s.Gap(18)).Children(func() {
		ui.Text(a.label("scheduleNote")).Style(grow, muted)
		ui.PrimaryButton(a.label("done")).Style(s.MinWidth(74), s.Height(32), s.Radius(9), s.NoShrink(true)).OnClick(a.close)
	})
}

func (a *app) languageSetting() {
	selected := ui.NewSignal(slices.Index(languages, a.lang.Peek()))
	slidingPicker(selected, a.label("language"), languageNames...)
	ui.Watch(selected.Get, func(i, _ int) {
		if i >= 0 && i < len(languages) {
			a.chooseLanguage(languages[i])
		}
	})
}

func slidingPicker(selected *ui.Signal[int], label func() string, names ...string) ui.Element {
	width := 100 / float32(len(names))
	slide := ui.Animate(&ui.Transition{Position: true, Animation: ui.Animation{Duration: 170 * time.Millisecond}})
	segment := s.Of(grow, s.Basis(0), s.Height(32), s.Justify(s.Center), s.Align(s.Center), s.Radius(8),
		s.Hover(s.Background(s.RGBA(100, 135, 180, .11))),
		s.Checked(s.Background(s.Transparent), s.TextColor(blue), s.FontWeight(s.Bold)))
	return ui.Box().Style(s.Padding(4), s.Radius(11), s.Background(s.LightDark(s.Hex("#edf0f5"), s.Hex("#16191f")))).Children(func() {
		ui.Box().Style(s.Height(32)).Children(func() {
			// Animate only the selection indicator. Each segment owns its entire hit area.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Width(s.Percent(width)), s.Height(32), s.Radius(8),
				s.Background(s.LightDark(s.Hex("#ffffff"), s.Hex("#394250"))), s.BorderWidth(1), s.BorderColor(s.RGBA(120, 133, 153, .18)), slide,
				s.Dynamic(func() s.Attr { return s.Left(s.Percent(float32(selected.Get()) * width)) }))
			parts := ui.SegmentedBase(selected)
			parts.Group.Label(label).Style(s.Width(s.Fill)).Children(func() {
				for _, name := range names {
					parts.Segment().Label(name).Style(segment).Children(func() {
						ui.Text(name).PassThrough(true).Style(s.FontSize(13))
					})
				}
			})
		})
	})
}

func (a *app) themeSetting() {
	source := mygo.ThemeSystem
	if a.win != nil {
		source = mygo.Theme.Source()
	}
	sources := []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark}
	selected := ui.NewSignal(slices.Index(sources, source))
	parts := ui.SegmentedBase(selected)
	parts.Group.Style(s.Gap(12)).Label(a.label("appearance")).Children(func() {
		for i, key := range []string{"system", "light", "dark"} {
			parts.Segment().Label(a.label(key)).Style(s.Direction(s.Vertical), s.Align(s.Stretch), grow, s.Basis(0), s.Gap(6), s.Padding(4, 4, 7, 4), s.Radius(12), s.BorderWidth(2), s.BorderColor(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Checked(s.BorderColor(blue), s.TextColor(blue), s.Background(s.RGBA(65, 146, 249, .07))), selectionMotion).Children(func() {
				ui.Box().Style(s.Height(62), s.Radius(7), s.Overflow(s.Clip), s.Background(s.Hex("#e8f5ff"))).Children(func() {
					if i != 2 {
						themeScene(false)
					}
					if i == 0 {
						ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Height(62), s.Width(s.Percent(50)), s.Overflow(s.Clip)).Children(func() { themeScene(true) })
					} else if i == 2 {
						themeScene(true)
					}
				})
				ui.Text(a.label(key)).Style(s.AlignSelf(s.Center), s.FontSize(13))
			})
		}
	})
	ui.Watch(selected.Get, func(i, _ int) {
		if a.win != nil && i >= 0 && i < len(sources) && mygo.Theme.Source() != sources[i] {
			mygo.Theme.SetSource(sources[i])
		}
	})
}

func themeScene(dark bool) {
	if dark {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(62), s.Width(194), s.Background(s.Hex("#192e48")))
	}
	ui.Image(lakes[dark]).Fit(ui.FillBox).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(62), s.Width(194))
}
