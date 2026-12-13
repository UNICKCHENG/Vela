package app

import (
	"context"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

func (a *app) phoneLanguages() {
	ui.Text(a.label("selectLanguage")).Style(title)
	for i, name := range languageNames {
		tag := languages[i]
		ui.Button(name).Style(s.Height(44), s.Radius(11), s.Dynamic(func() s.Attr {
			if a.lang.Get() == tag {
				return s.TextColor(blue)
			}
			return s.Attr{}
		})).OnClick(func() { a.chooseLanguage(tag) })
	}
}

func (a *app) phoneSetup(failure *ui.Signal[string], loaded *ui.Signal[bool], showPicker bool, retry func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() {
		ui.Column().Style(s.Padding(30, 24), s.Gap(12), s.NoShrink(true)).Children(func() {
			ui.Row().Style(row, s.Height(80)).Children(func() { icon("vela", 42, blue); ui.Text("Vela").Style(strong, s.FontSize(32)) })
			if showPicker {
				a.phoneLanguages()
			}
			ui.Show(func() bool { return failure.Get() != "" }, func() {
				ui.Text(func() string { a.lang.Get(); return a.message(failure.Get()) }).Style(muted)
				ui.Button(a.label("retry")).OnClick(retry)
			}, func() {
				ui.Text(func() string {
					a.lang.Get()
					if loaded.Get() {
						return a.tr("ready") + " · " + engine.Version
					}
					return a.tr("preparing")
				}).Style(muted)
			})
		})
	})
}

func (a *app) phoneView() {
	ui.DynamicOn(a.lang.Get, func(_ string) {
		ui.DynamicOn(a.dialog.Get, func(kind string) {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(bg)).Children(func() {
				panel := ui.Column().Style(s.Padding(18), s.Gap(14), s.NoShrink(true))
				panel.Children(func() {
					if kind != "" {
						ui.Row().Style(row).Children(func() {
							ui.Button("‹  "+a.tr("overview")).Style(s.Height(40), s.TextColor(blue)).OnClick(a.close)
						})
						if kind == "settings" {
							a.phoneLanguages()
							ui.Text("rclone " + engine.Version).Style(strong)
							ui.Text(a.tr("embedded")).Style(muted)
							return
						}
						if id, ok := strings.CutPrefix(kind, "detail:"); ok {
							t := a.find(id)
							ui.Text(t.Name).Style(title)
							ui.Text(a.method(t) + " · " + t.Cloud + ":/" + t.Remote)
							ui.Text(a.message(t.Message)).Style(muted)
							ui.Button(a.tr("removeSync")).Style(s.Height(44), s.TextColor(orange)).OnClick(func() { a.dialog.Set("remove:" + id) })
							return
						}
						a.sheet(kind, panel)
						return
					}
					ui.Row().Style(row).Children(func() {
						icon("vela", 30, blue)
						ui.Text("Vela").Style(title, s.FontSize(22))
						ui.Spacer()
						ui.Button(a.tr("settings")).Style(s.Height(42)).OnClick(func() { a.dialog.Set("settings") })
					})
					ui.Show(func() bool { return a.warning.Get() != "" }, func() { ui.Text(func() string { return a.message(a.warning.Get()) }).Style(s.TextColor(orange)) })
					ui.Text(a.tr("mobileNote")).Style(muted)
					ui.PrimaryButton(a.tr("addButton")).Style(s.Height(46), s.Radius(12)).OnClick(a.openAdd)
					ui.For(a.tasks.Get, func(t syncer.Status) string { return t.ID }, func(t syncer.Status) {
						ui.Column().Style(s.Gap(10), s.Padding(14), s.Radius(13), s.Background(s.Palette.Surface)).Children(func() {
							label, _, color := a.status(t)
							ui.Text(t.Name).Style(strong, compact)
							ui.Text(t.Cloud+":/"+t.Remote).Style(muted, compact)
							ui.Text(label).Style(s.TextColor(color))
							if t.State == "run" {
								progress := -1.0
								if t.Total > 0 {
									progress = float64(t.Done) / float64(t.Total)
								}
								ui.ProgressBar(progress).Style(s.Width(s.Fill))
								ui.Button(a.tr("pause")).Style(s.Height(42)).OnClick(func() { a.report(a.core.Pause(t.ID)) })
								return
							}
							if t.State == "error" {
								ui.Text(a.message(t.Message)).Style(muted)
							}
							ui.Row().Style(row).Children(func() {
								ui.Button(a.tr("details")).Style(s.Height(42), grow).OnClick(func() { a.dialog.Set("detail:" + t.ID) })
								action := "runNow"
								if t.Locked || a.configLocked.Peek() {
									action = "unlock"
								} else if t.State == "review" {
									action = "review"
								}
								ui.PrimaryButton(a.tr(action)).Style(s.Height(42), grow).OnClick(func() {
									if a.configLocked.Peek() {
										a.openCloud()
										return
									}
									if t.Locked || t.State == "review" {
										a.action(t)
										return
									}
									a.report(a.core.Start(t.ID, "", ""))
								})
							})
						})
					})
					ui.Divider()
					ui.Button(a.tr("addCloud")).Style(s.Height(44)).OnClick(a.openCloud)
					ui.For(a.clouds.Get, func(d syncer.Cloud) string { return d.Name }, func(d syncer.Cloud) {
						ui.Row().Style(row).Children(func() { icon(provider(d.Type), 18, blue); ui.Text(d.Name).Style(compact, grow) })
					})
				})
			})
		})
	})

}

func (a *app) phoneLocal(local, label, errMsg *ui.Signal[string]) {
	if runtime.GOOS != "android" {
		ui.TextInput(local).Placeholder(a.tr("documentsHint")).Style(grow)
		return
	}
	c := ui.Current()
	ctx, cancel := context.WithCancel(a.lifetime)
	ui.OnCleanup(cancel)
	ui.Button(func() string {
		if label.Get() != "" {
			return label.Get()
		}
		return a.tr("choose")
	}).Style(grow, s.Height(42)).OnClick(func() {
		go func() {
			var chosen struct{ URI, Name string }
			err := mygo.Native("velatree").Call(ctx, "choose", nil, &chosen)
			if ctx.Err() != nil {
				return
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					errMsg.Set(a.tr("permissionDenied"))
					return
				}
				if chosen.URI != "" {
					local.Set(chosen.URI)
					label.Set(chosen.Name)
					errMsg.Set("")
				}
			})
		}()
	})
}
