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
	ui.Row().Style(row).Children(func() {
		ui.Text(a.label("settings")).Style(s.FontSize(21), s.FontWeight(s.Bold))
		ui.Spacer()
		ui.PrimaryButton(a.label("done")).Style(s.MinWidth(72), s.Height(30), s.Radius(9)).OnClick(a.close)
	})
	ui.Column().Style(s.Gap(22), s.Padding(6, 0, 0, 0)).Children(func() {
		ui.Column().Style(s.Gap(9)).Children(func() {
			ui.Text(a.label("appearance")).Style(strong)
			a.themeSetting()
		})
		ui.Column().Style(s.Gap(9)).Children(func() {
			ui.Text(a.label("language")).Style(strong)
			a.languageSetting()
		})
		a.about()
	})
}

func (a *app) about() {
	info := currentBuild()
	panel := s.LightDark(s.Hex("#f5f6f8"), s.Hex("#24262c"))
	ui.Column().Style(s.Radius(14), s.Padding(0, 14), s.Background(panel)).Children(func() {
		aboutRow("vela", "Vela", info.label(), func() string { return info.system }, func() { a.copyVersion(info) })
		ui.Divider().Style(s.Margin(0, 0, 0, 40))
		aboutRow("cloud", "rclone", engine.Version, a.label("embedded"), func() {
			ui.Show(func() bool { return a.testRoot == "" && !a.configLocked.Get() && len(a.clouds.Get()) > 0 }, func() {
				settingsAction(a.label("exportConfig"), func() { a.dialog.Set("export") })
			})
		})
		if a.testRoot == "" {
			ui.Divider().Style(s.Margin(0, 0, 0, 40))
			ui.Row().Style(row, s.Height(48), s.Gap(12)).Children(func() {
				ui.Box().Style(s.Width(28), s.Align(s.Center)).Children(func() { icon("lock", 19, blue) })
				ui.Text(a.label("vaultPass")).Style(strong, grow)
				ui.Show(a.configLocked, func() {
					settingsAction(a.label("unlock"), func() { a.dialog.Set("configUnlock") })
				}, func() {
					settingsAction(a.label("changePassword"), func() { a.dialog.Set("changePassword") })
				})
			})
		}
	})
}

func aboutRow(symbol, name, version string, detail func() string, action func()) {
	ui.Row().Style(row, s.MinHeight(65), s.Gap(12), s.Padding(10, 0)).Children(func() {
		ui.Box().Style(s.Width(28), s.Align(s.Center), s.NoShrink(true)).Children(func() { icon(symbol, 24, blue) })
		ui.Column().Style(grow, s.Gap(4)).Children(func() {
			ui.Row().Style(row, s.Gap(8)).Children(func() {
				ui.Text(name).Style(strong, s.NoShrink(true))
				ui.Text(version).Style(muted, compact, grow).Tooltip(version)
			})
			ui.Text(detail).Style(muted)
		})
		action()
	})
}

func settingsAction(label func() string, click func()) {
	ui.Button(label).Style(s.FontSize(13), s.TextColor(blue), s.Height(30), s.Padding(0, 9), s.NoShrink(true), s.Radius(8),
		s.Background(s.Transparent), s.BorderWidth(0),
		s.Hover(s.Background(s.RGBA(65, 146, 249, .10))),
		s.Pressed(s.Background(s.RGBA(65, 146, 249, .18))), selectionMotion).OnClick(click)
}

func (a *app) copyVersion(info buildDetails) {
	feedback := ui.NewSignal("copyVersion")
	ctx := ui.Current()
	var reset func()
	ui.OnCleanup(func() {
		if reset != nil {
			reset()
		}
	})
	settingsAction(func() string { a.lang.Get(); return a.tr(feedback.Get()) }, func() {
		ctx.WriteClipboardThen(info.report(), func(err error) {
			if err != nil {
				feedback.Set("copyFailed")
			} else {
				feedback.Set("copied")
			}
			if reset != nil {
				reset()
			}
			reset = ctx.After(2*time.Second, func() { feedback.Set("copyVersion") })
		})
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
	return ui.Box().Style(s.Padding(4), s.Radius(11), s.Background(s.LightDark(s.Hex("#edf0f5"), s.Hex("#26282e")))).Children(func() {
		ui.Box().Style(s.Height(32)).Children(func() {
			// Animate only the selection indicator. Each segment owns its entire hit area.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Width(s.Percent(width)), s.Height(32), s.Radius(8),
				s.Background(s.LightDark(s.Hex("#ffffff"), s.Hex("#41454f"))), s.BorderWidth(1), s.BorderColor(s.RGBA(120, 133, 153, .18)), slide,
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
			parts.Segment().Label(a.label(key)).Style(
				s.Direction(s.Vertical), s.Align(s.Stretch), grow, s.Basis(0), s.Gap(7),
				s.Padding(3, 3, 7, 3), s.Radius(14), s.BorderWidth(2), s.BorderColor(s.Transparent),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Checked(s.BorderColor(blue), s.TextColor(blue), s.Background(s.RGBA(65, 146, 249, .055))),
				selectionMotion,
			).Children(func() {
				themePreview(sources[i])
				ui.Text(a.label(key)).PassThrough(true).Style(s.AlignSelf(s.Center), s.FontSize(13))
			})
		}
	})
	ui.Watch(selected.Get, func(i, _ int) {
		if a.win != nil && i >= 0 && i < len(sources) && mygo.Theme.Source() != sources[i] {
			mygo.Theme.SetSource(sources[i])
		}
	})
}

func themePreview(source mygo.ThemeSource) {
	const height = 72
	scene := func(dark bool) {
		if dark {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(height), s.Width(s.Fill), s.Background(s.Hex("#192e48")))
		}
		ui.Image(lakes[dark]).Fit(ui.FillBox).PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(-45), s.Height(height), s.Width(height*4))
	}
	ui.Box().PassThrough(true).Style(s.Height(height), s.Radius(9), s.Overflow(s.Clip), s.Background(s.Hex("#e8f5ff"))).Children(func() {
		scene(source == mygo.ThemeDark)
		if source == mygo.ThemeSystem {
			// The right half shows the same crop as the full dark preview.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Height(height), s.Width(s.Percent(50)), s.Overflow(s.Clip)).Children(func() { scene(true) })
		}
	})
}
