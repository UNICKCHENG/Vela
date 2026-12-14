package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

func (a *app) startup(ctx context.Context, home string, localTest bool) {
	a.lifetime = ctx
	c := ui.Current()
	ready, loaded := ui.NewSignal(false), ui.NewSignal(false)
	createVault := ui.NewSignal(false)
	failure := ui.NewSignal("")
	showPicker := a.lang.Peek() == ""
	ui.Watch(func() bool { return loaded.Get() && a.lang.Get() != "" }, func(ok, _ bool) {
		if ok && ctx.Err() == nil {
			a.loading.Set(true)
			ready.Set(true)
		}
	})
	launch := func() {
		failure.Set("")
		a.jobs.Add(1)
		go func() {
			defer a.jobs.Done()
			var service *syncer.Service
			var err error
			var root string
			var firstRun bool
			state := filepath.Join(home, "Vela", "embedded")
			if localTest {
				service, root, err = syncer.NewLocalTest()
			} else {
				file := filepath.Join(state, "accounts.conf")
				service, err = syncer.New(file, state)
				if err == nil && !syncer.Mobile {
					service.UseFolderKeys(mygo.Secrets.Service("local.vela.sync.folders"))
				}
				_, statErr := os.Lstat(file)
				firstRun = os.IsNotExist(statErr)
			}
			if err != nil {
				if ctx.Err() == nil {
					c.Post(func() { failure.Set(err.Error()) })
				}
				return
			}
			taken := make(chan struct{})
			if ctx.Err() == nil {
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					a.core, a.testRoot = service, root
					createVault.Set(firstRun)
					close(taken)
					loaded.Set(true)
				})
			}
			select {
			case <-taken:
			case <-ctx.Done():
				select {
				case <-taken:
				default:
					service.Close()
				}
			}
		}()
	}
	ui.Show(ready, func() {
		ui.Show(createVault, func() {
			a.setupFrame(func() { a.passwordForm(true, func() { createVault.Set(false) }) })
		}, a.view)
	}, func() {
		if syncer.Mobile {
			a.phoneSetup(failure, loaded, showPicker, launch)
			return
		}
		a.setupPanel(failure, loaded, showPicker, launch)
	})
	c.After(0, launch)
}

func (a *app) setupFrame(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(bg), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}})).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Width(s.Fill), s.Height(56)).DragWindow()
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(620), s.Gap(28)).Children(func() {
			ui.Row().Style(row, s.Gap(14), s.Height(154), s.Padding(0, 34), s.Radius(19), s.Overflow(s.Clip), s.Background(s.LightDark(s.Hex("#edf6ff"), s.Hex("#192e48")))).DragWindow().Children(func() {
				ui.Dynamic(func() {
					ui.Image(lakes[ui.Current().Theme().Dark]).Fit(ui.FillBox).Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Width(s.Percent(75)), s.Height(154))
				})
				icon("vela", 48, blue)
				ui.Text("Vela").Style(s.FontSize(34), s.FontWeight(s.Bold))
			})
			content()
		})
	})
}

func (a *app) setupPanel(failure *ui.Signal[string], loaded *ui.Signal[bool], showPicker bool, retry func()) {
	a.setupFrame(func() {
		if showPicker {
			ui.Column().Style(s.Gap(14)).Children(func() {
				ui.Row().Style(row).Children(func() {
					ui.Text(a.label("selectLanguage")).Style(title)
					ui.Show(func() bool { return a.lang.Get() == "" && a.fallback != "en" }, func() { ui.Text(catalog.Format("en", "selectLanguage", nil)).Style(muted) })
				})
				ui.Row().Style(s.Gap(12)).Children(func() {
					for i, label := range languageNames {
						tag := languages[i]
						ui.Button(label).Style(grow, s.Basis(0), s.Height(48), s.FontSize(15), s.Radius(11),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.RGBA(124, 143, 166, .20)),
							s.Hover(s.Background(s.RGBA(65, 146, 249, .12))), s.Dynamic(func() s.Attr {
								if a.lang.Get() == tag {
									return s.Of(s.TextColor(blue), s.BorderColor(blue), s.Background(s.RGBA(65, 146, 249, .10)))
								}
								return s.Attr{}
							})).OnClick(func() { a.chooseLanguage(tag) })
					}
				})
			})
			ui.Divider()
		}
		ui.Column().Style(s.Height(84), s.Gap(10)).Children(func() {
			ui.DynamicOn(a.lang.Get, func(_ string) {
				ui.Show(func() bool { return failure.Get() != "" }, func() {
					ui.Row().Style(row).Children(func() {
						icon("circle-alert", 18, orange)
						ui.Text(a.tr("setupFailed")).Style(strong, grow)
						ui.Button(a.tr("retry")).OnClick(retry)
					})
					ui.Text(func() string { return a.message(failure.Get()) }).Style(muted, s.MaxLines(3))
				}, func() {
					ui.Show(loaded, func() {
						ui.Row().Style(row, s.Height(22)).Children(func() {
							icon("circle-check", 19, green)
							ui.Text(a.tr("ready")).Style(strong, grow)
							ui.Text(engine.Version).Style(muted)
						})
					}, func() {
						ui.Text(a.tr("preparing")).Style(muted)
						ui.ProgressBar(-1.0).Style(s.Width(s.Fill))
					})
				})

			})
		})
	})
}
