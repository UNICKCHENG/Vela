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
	ui.Row().Style(row, s.Padding(0, 2, 2, 2)).Children(func() {
		ui.Text(a.label("settings")).Style(s.FontSize(21), s.FontWeight(s.Bold))
		ui.Spacer()
		ui.PrimaryButton(a.label("done")).Style(s.MinWidth(66), s.Height(29), s.Radius(9)).OnClick(a.close)
	})
	// The groups scroll below the title when the window is too short for
	// them, with the scroll bar in the panel's margin.
	ui.ScrollView().Style(grow, s.MinHeight(0), s.Margin(0, -16, 0, 0)).Children(func() {
		ui.Column().Style(s.Gap(16), s.Padding(0, 16, 0, 0)).Children(func() {
			settingsGroup(func() {
				ui.Row().Style(row, s.Padding(14, 0, 12, 0)).Children(func() {
					ui.Text(a.label("appearance")).Style(settingLabel, s.Margin(0, 0, 18, 0))
					a.themeSetting()
				})
				ui.Divider()
				ui.Row().Style(row, s.Height(62)).Children(func() {
					ui.Text(a.label("language")).Style(settingLabel)
					ui.Column().Style(grow, s.Basis(0)).Children(a.languageSetting)
				})
				ui.Divider()
				a.proxySetting()
			})
			if a.testRoot == "" {
				settingsGroup(func() {
					ui.Row().Style(row, s.Height(50)).Children(func() {
						a.settingName("vaultPass", "infoVault")
						ui.Show(a.configLocked, func() {
							preferenceButton(a.label("unlock"), func() { a.dialog.Set("configUnlock") })
						}, func() {
							preferenceButton(a.label("changePassword"), func() { a.dialog.Set("changePassword") })
						})
					})
					if a.keychain != nil {
						ui.Show(func() bool { return !a.configLocked.Get() }, func() {
							ui.Divider()
							a.keychainSetting()
						})
					}
					ui.Show(func() bool { return !a.configLocked.Get() && len(a.clouds.Get()) > 0 }, func() {
						ui.Divider()
						ui.Row().Style(row, s.Height(50)).Children(func() {
							a.settingName("rcloneConfig", "infoExport")
							preferenceButton(a.label("exportConfig"), func() { a.dialog.Set("export") })
						})
					})
				})
			}
			settingsGroup(a.about)
		})
	})
}

var settingLabel = s.Of(s.Width(92), s.NoShrink(true), s.FontSize(14))

// settingName names the setting of a row, with an ⓘ explaining it with the
// text of hint, and pushes the control to the end of the row.
func (a *app) settingName(key, hint string) {
	ui.Row().Style(row, grow, s.Gap(6)).Children(func() {
		ui.Text(a.label(key)).Style(s.FontSize(14), s.MinWidth(0))
		a.hint(hint)
	})
}

func settingsGroup(content func()) {
	ui.Column().Style(s.Radius(14), s.Padding(0, 16),
		s.Background(s.LightDark(s.Hex("#ffffff"), s.Hex("#292c32"))),
		s.BorderWidth(1), s.BorderColor(s.LightDark(s.Hex("#e5e7eb"), s.Hex("#383a41")))).Children(content)
}

func preferenceButton(label func() string, click func()) {
	ui.Button(label).Style(s.FontSize(13), s.Height(28), s.Padding(0, 12), s.NoShrink(true), s.Radius(8),
		s.BorderWidth(0), s.Background(s.LightDark(s.Hex("#eff1f4"), s.Hex("#3d4047"))),
		s.Hover(s.Background(s.LightDark(s.Hex("#e5e8ed"), s.Hex("#4a4d54")))),
		s.Pressed(s.Background(s.LightDark(s.Hex("#dce0e6"), s.Hex("#555861")))), selectionMotion).OnClick(click)
}

func (a *app) about() {
	info := currentBuild()
	ui.Row().Style(row, s.MinHeight(78), s.Padding(9, 0), s.Gap(13)).Children(func() {
		icon("vela", 36, blue)
		ui.Column().Style(grow, s.Gap(2)).Children(func() {
			ui.Row().Style(row, s.Gap(7)).Children(func() {
				ui.Text("Vela").Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text(info.label()).Style(muted, compact).Tooltip(info.label())
				a.copyVersion(info)
			})
			ui.Row().Style(row, s.Gap(7)).Children(func() {
				ui.Text(info.system).Style(muted)
				ui.Text("·").Style(muted)
				ui.Row().Style(row, s.Gap(4)).Tooltip(a.label("embedded")).Children(func() {
					ui.Text("rclone").Style(muted)
					ui.Text(engine.Version).Style(muted)
				})
			})
			if a.canUpdate() {
				ui.Show(func() bool { return a.updates.state.Get().message != "" }, a.updateStatus)
			}
		})
		if a.canUpdate() {
			a.updateAction()
		}
	})
	if a.canUpdate() {
		ui.Divider()
		a.updateSetting()
	}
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
	label := func() string { a.lang.Get(); return a.tr(feedback.Get()) }
	ui.Row().Style(row, s.Height(25), s.MinWidth(25), s.Justify(s.Center), s.Radius(6),
		s.Hover(s.Background(s.Palette.SurfaceHover)), selectionMotion).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).Children(func() {
		ui.Show(func() bool { return feedback.Get() == "copyVersion" }, func() {
			icon("copy", 14, s.Palette.TextMuted)
		}, func() {
			ui.Text(label).Style(muted)
		})
	}).OnClick(func() {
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

func slidingPicker[V ui.StringValue](selected *ui.Signal[int], label func() string, names ...V) ui.Element {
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
	parts.Group.Style(grow, s.Basis(0), s.Gap(12)).Label(a.label("appearance")).Children(func() {
		for i, key := range []string{"system", "light", "dark"} {
			parts.Segment().Label(a.label(key)).Style(
				s.Direction(s.Vertical), s.Align(s.Stretch), grow, s.Basis(0), s.Gap(5),
				s.Radius(11),
				s.Hover(s.TextColor(blue)), s.Checked(s.TextColor(blue)),
				selectionMotion,
			).Children(func() {
				ui.Box().PassThrough(true).Style(s.Padding(3), s.Radius(11), s.BorderWidth(2), selectionMotion,
					s.Dynamic(func() s.Attr {
						if selected.Get() == i {
							return s.BorderColor(blue)
						}
						return s.BorderColor(s.Transparent)
					})).Children(func() { themePreview(sources[i]) })
				ui.Text(a.label(key)).PassThrough(true).Style(s.AlignSelf(s.Center), s.FontSize(12))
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
	const height = 54
	scene := func(dark bool) {
		if dark {
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Height(height), s.Width(s.Fill), s.Background(s.Hex("#192e48")))
		}
		ui.Image(lakes[dark]).Fit(ui.FillBox).PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Right(-34), s.Height(height), s.Width(height*4))
		previewWindow(dark)
	}
	ui.Box().PassThrough(true).Style(s.Height(height), s.Radius(6), s.Overflow(s.Clip), s.Background(s.Hex("#e8f5ff"))).Children(func() {
		scene(source == mygo.ThemeDark)
		if source == mygo.ThemeSystem {
			// The right half shows the same crop as the full dark preview.
			ui.Box().PassThrough(true).Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Height(height), s.Width(s.Percent(50)), s.Overflow(s.Clip)).Children(func() { scene(true) })
		}
	})
}

func previewWindow(dark bool) {
	// Anchor both halves of the system preview to the same window.
	surface, sidebar, ink := s.Hex("#ffffffef"), s.Hex("#e4eaf3"), s.Hex("#96a5bd")
	if dark {
		surface, sidebar, ink = s.Hex("#282d3bf5"), s.Hex("#373d4c"), s.Hex("#77839b")
	}
	ui.Row().PassThrough(true).Style(s.Position(s.Absolute), s.Right(42), s.Top(10), s.Width(60), s.Height(34),
		s.Radius(4), s.Overflow(s.Clip), s.Background(surface),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 5, Color: s.RGBA(13, 32, 54, .26)})).Children(func() {
		ui.Column().PassThrough(true).Style(s.Width(20), s.Height(s.Fill), s.Background(sidebar), s.Padding(4, 3), s.Gap(5)).Children(func() {
			ui.Row().PassThrough(true).Style(s.Gap(2)).Children(func() {
				for _, color := range []string{"#fc675f", "#ffbc40", "#35c759"} {
					ui.Box().PassThrough(true).Style(s.Width(3), s.Height(3), s.Radius(2), s.Background(s.Hex(color)))
				}
			})
			ui.Box().PassThrough(true).Style(s.Height(4), s.Radius(1), s.Background(s.Hex("#579bff")))
		})
		ui.Column().PassThrough(true).Style(grow, s.Gap(4), s.Padding(6, 5)).Children(func() {
			for i, w := range []float32{16, 30, 23} {
				ui.Box().PassThrough(true).Style(s.Width(w), s.Height(2), s.Radius(1), s.Background(ink), s.Opacity([]float32{.85, .42, .42}[i]))
			}
		})
	})
}
