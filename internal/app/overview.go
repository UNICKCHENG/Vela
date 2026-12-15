package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

func (a *app) view() {
	c := ui.Current()
	if syncer.Mobile {
		c.Root().Style(s.Background(bg))
	} else {
		c.Root().Style(s.Background(s.Transparent))
	}
	if a.core != nil {
		ui.Watch(func() string { a.lang.Get(); return a.tr("conflictCopy") }, func(label, _ string) { a.core.SetConflictLabel(label) })
		a.core.OnChange(func() { c.Post(a.refresh) })
		ui.OnCleanup(func() { a.core.OnChange(nil) })
		c.After(time.Millisecond, func() { a.refresh(); a.load(c) })
	}
	if syncer.Mobile {
		a.phoneView()
		return
	}
	if a.win != nil && a.canUpdate() {
		a.scheduleUpdates(c)
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if a.dialog.Peek() == "" {
			a.dialog.Set("search")
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if a.dialog.Peek() == "" {
			a.openAdd()
		}
	})
	ui.DynamicOn(a.lang.Get, func(_ string) { a.layout() })
	ui.DialogFor(a.dialog, a.sheet)
}

// Match the native title bar without moving the content below the toolbar.
func toolbar(height float32) s.Attr {
	bar := ui.Current().TitleBar()
	return s.Of(row, s.Height(height), s.NoShrink(true), s.Dynamic(func() s.Attr {
		b := bar.Get()
		if b.Left == 0 || b.Bottom == 0 {
			return s.Attr{}
		}
		// The macOS title bar can extend below the 14 pt traffic lights.
		const lightRadius = 7
		center := b.Bottom - lightRadius
		return s.Padding(0, 0, max(0, height-max(32, 2*center)), 0)
	}))
}

func (a *app) layout() {
	const inset = 30
	bar := ui.Current().TitleBar()
	tasks := ui.NewMemoFunc(func() []syncer.Status {
		page := a.page.Get()
		all := a.tasks.Get()
		if page == "home" {
			return all
		}
		var visible []syncer.Status
		for _, t := range all {
			if page == "cloud:"+t.Cloud {
				visible = append(visible, t)
			}
		}
		return visible
	}, slices.Equal[[]syncer.Status])
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
		ui.Show(func() bool { return !a.collapsed.Get() }, a.sidebar)
		ui.Column().Style(grow, s.Background(bg), s.Padding(0, inset)).Children(func() {
			// The window buttons of Windows sit at the right end of the toolbar.
			ui.Row().Style(toolbar(66), s.Dynamic(func() s.Attr { return s.Margin(0, max(0, bar.Get().Right+8-inset), 0, 0) })).DragWindow().Children(func() {
				ui.Show(a.collapsed, func() {
					ui.Box().Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
						return s.Padding(0, 0, 0, max(0, bar.Get().Left+10-inset))
					})).Children(func() {
						ib("panel-left", a.tr("sidebarExpand"), func() { a.collapsed.Set(false) })
					})
				})
				ui.Row().Style(row, grow, s.Gap(8)).Children(func() {
					ui.Text(func() string {
						switch a.page.Get() {
						case "home":
							return a.tr("overview")
						case "history":
							return a.tr("history")
						}
						return strings.TrimPrefix(a.page.Get(), "cloud:")
					}).Style(title, compact)
					ui.Show(func() bool { return a.page.Get() == "history" }, func() { a.hint("infoActivity") })
				})
				if a.testRoot != "" {
					ui.Button(a.tr("testMode")).Label(a.tr("openTest")).Tooltip(a.tr("testHint")).Style(s.Height(31), s.NoShrink(true), s.Radius(8), s.TextColor(blue), s.Background(s.RGBA(65, 146, 249, .10))).OnClick(a.showTestRoot)
				}
				ui.Row().Style(row, s.Padding(7, 10), s.Radius(8), s.Width(178), s.NoShrink(true), s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(a.tr("search")).OnClick(func() { a.dialog.Set("search") }).Children(func() {
					icon("search", 15, s.Palette.TextMuted)
					ui.Text(a.tr("search")).Style(muted)
					ui.Spacer()
					ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyK)).Style(muted, s.NoShrink(true))
				})
				ui.Show(func() bool { return len(tasks.Get()) > 0 || a.page.Get() == "history" }, func() {
					ui.PrimaryButton(a.tr("addButton")).Style(s.Height(32), s.MinWidth(100), s.NoShrink(true), s.Radius(8)).Label(a.tr("add")).OnClick(a.openAdd)
				})
			})
			ui.Show(func() bool { return a.warning.Get() != (banner{}) && a.dialog.Get() != "configUnlock" }, func() {
				ui.Text(a.warningText).Style(s.TextColor(orange), s.Padding(8), s.MaxLines(2)).Tooltip(a.warningText)
			})
			ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
				ui.Show(func() bool { return a.page.Get() == "history" }, func() {
					ui.Dynamic(func() { a.tasks.Get(); a.history() })
				}, func() {
					ui.Show(func() bool { return len(tasks.Get()) > 0 }, func() { a.folders(tasks) }, a.welcome)
				})
			})
		})
	})
}

func (a *app) welcome() {
	ui.Column().Style(s.Gap(12), s.Padding(30, 32), s.Radius(16), s.Overflow(s.Clip), s.Background(s.LightDark(s.Hex("#edf6ff"), s.Hex("#192e48")))).Children(func() {
		ui.Dynamic(func() {
			ui.Image(lakes[ui.Current().Theme().Dark]).Fit(ui.FillBox).Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Width(s.Percent(75)), s.Height(s.Fill))
		})
		ui.Text(a.tr("empty")).Style(s.FontSize(21), s.FontWeight(s.Bold))
		ui.Dynamic(func() {
			hint, label, click := a.tr("guideIntro"), a.tr("addButton"), a.openAdd
			switch {
			case a.loading.Get():
				hint = a.tr("loadingClouds")
			case a.configLocked.Get():
				hint, label, click = a.tr("configHint"), a.tr("unlockConfig"), a.openCloud
			case len(a.clouds.Get()) == 0:
				label, click = a.tr("config"), a.openCloud
			}
			ui.Text(hint).Style(s.FontSize(13), s.Width(s.Percent(60)), s.MinHeight(22))
			accessible := label
			if label == a.tr("addButton") {
				accessible = a.tr("add")
			}
			ui.PrimaryButton(label).Label(accessible).Style(s.AlignSelf(s.Start), s.Height(33), s.Radius(9)).OnClick(click)
		})
	})
	ui.Dynamic(func() { a.guide(len(a.clouds.Get()) > 0 || a.configLocked.Get()) })
}

// guide shows the three steps to a first sync below the welcome, the first
// ticked once a cloud drive is connected, locked or not.
func (a *app) guide(connected bool) {
	ui.Row().Style(s.Gap(12), s.Padding(14, 0, 0, 0), s.Align(s.Stretch)).Children(func() {
		for i, key := range []string{"guideConnect", "guideAdd", "guideKeep"} {
			current := i == 0 && !connected || i == 1 && connected
			ui.Column().Style(grow, s.Basis(0), s.Gap(6), s.Padding(14, 16), s.Radius(12), s.Background(s.Palette.Surface)).Children(func() {
				ui.Row().Style(row, s.Gap(8)).Children(func() {
					if i == 0 && connected {
						icon("circle-check", 22, green)
					} else {
						fill, ink := s.Palette.SurfaceHover, s.Palette.TextMuted
						if current {
							fill, ink = blue, s.LightDark(s.Hex("#ffffff"), s.Hex("#0d2440"))
						}
						ui.Box().Style(s.Width(22), s.Height(22), s.Radius(11), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Background(fill)).Children(func() {
							ui.Text(fmt.Sprint(i+1)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(ink))
						})
					}
					ui.Text(a.tr(key)).Style(strong, s.MinWidth(0))
				})
				ui.Text(a.tr(key + "Hint")).Style(muted)
			})
		}
	})
}

func filterIndex(t syncer.Status) int {
	if t.State == "run" {
		return 1
	}
	if t.Locked || t.State == "error" || t.State == "review" {
		return 4
	}
	if t.State == "pause" {
		return 3
	}
	return 2
}

func (a *app) folders(tasks *ui.Memo[[]syncer.Status]) {
	ui.Row().Style(row, s.Gap(18), s.Height(152), s.NoShrink(true), s.Padding(0, 24), s.Radius(15), s.Background(s.LightDark(s.Hex("#f0f6ff"), s.Hex("#1d2a3c")))).Children(func() {
		ui.Dynamic(func() { a.banner(tasks.Get()) })
		ui.Dynamic(func() { a.safety(tasks.Get()) })
	})
	ui.Row().Style(row, s.Height(62), s.NoShrink(true)).Children(func() {
		ui.Text(a.tr("folders")).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(func() string { return fmt.Sprint(len(tasks.Get())) }).Style(muted)
		ui.Spacer()
		ui.Segmented(a.filter, a.tr("all"), a.tr("running"), a.tr("synced"), a.tr("paused"), a.tr("attention"))
	})
	filtered := ui.NewMemoFunc(func() []syncer.Status {
		n := a.filter.Get()
		if n == 0 {
			return tasks.Get()
		}
		var out []syncer.Status
		for _, t := range tasks.Get() {
			if n == filterIndex(t) {
				out = append(out, t)
			}
		}
		return out
	}, slices.Equal[[]syncer.Status])
	ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
		ui.Text(a.tr("noTasks")).Style(muted, s.AlignSelf(s.Center), s.Padding(42, 0))
	})
	ui.For(filtered.Get, func(t syncer.Status) string { return t.ID }, a.pair)
}

func provider(typ string) string {
	switch typ {
	case "crypt":
		return "lock"
	case "drive":
		return "google-drive"
	case "s3":
		return "database"
	case "webdav":
		return "server"
	case "onedrive", "dropbox":
		return typ
	}
	return "cloud"
}

func (a *app) sidebar() {
	ui.Column().Style(s.Width(210), s.NoShrink(true), s.Padding(0, 12, 18, 12), s.Background(s.LightDark(s.RGBA(220, 235, 253, .62), s.RGBA(18, 32, 49, .64)))).Children(func() {
		ui.Row().Style(toolbar(54)).DragWindow().Children(func() { ui.Spacer(); ib("panel-left", a.tr("sidebarHide"), func() { a.collapsed.Set(true) }) })
		ui.Row().Style(row, s.Padding(0, 10), s.Height(68)).DragWindow().Children(func() { icon("vela", 28, blue); ui.Text("Vela").Style(s.FontSize(22), s.FontWeight(s.Bold)) })
		nav := func(key, label, svg string) {
			ui.Row().Style(selectionMotion).Role(ui.RoleButton).Focusable().Label(label).OnClick(func() {
				if key == "configUnlock" {
					a.openCloud()
					return
				}
				a.navigate(key)
			}).Style(row, s.Height(39), s.Padding(0, 12), s.Radius(8), s.Hover(s.Background(s.RGBA(100, 135, 180, .12))), s.Dynamic(func() s.Attr {
				if a.page.Get() == key {
					return s.Background(s.RGBA(90, 110, 141, .12))
				}
				return s.Attr{}
			})).Children(func() { icon(svg, 17, blue); ui.Text(label).Style(s.FontSize(14), compact, grow).Tooltip(label) })
		}
		nav("home", a.tr("overview"), "folder-sync")
		nav("history", a.tr("history"), "history")
		ui.Row().Style(row, s.Padding(26, 8, 6, 12)).Children(func() {
			ui.Text(a.tr("clouds")).Style(muted)
			ui.Spacer()
			ib("plus", a.tr("addCloud"), a.openCloud)
		})
		ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if a.configLocked.Get() {
					nav("configUnlock", a.tr("unlockConfig"), "lock")
					return
				}
				for _, d := range a.clouds.Get() {
					nav("cloud:"+d.Name, d.Name, provider(d.Type))
				}
			})
		})
		ui.Divider()
		ui.Row().Style(row, s.Padding(12, 6, 0, 12)).Children(func() {
			ui.Show(func() bool { return a.canUpdate() && a.updates.state.Get().release != nil }, func() {
				settingsAction(func() string {
					if r := a.updates.state.Get().release; r != nil {
						return "↑ Vela " + r.Version
					}
					return ""
				}, func() { a.dialog.Set("settings") })
			}, func() {
				icon("monitor", 15, s.Palette.TextMuted)
				ui.Text(a.label("device")).Style(muted)
			})
			ui.Spacer()
			ib("settings", a.tr("settings"), func() { a.dialog.Set("settings") })
		})
	})
}

func (a *app) summary(tasks []syncer.Status) (heading, detail, glyph string, done, total int64) {
	active, paused, attention := 0, 0, 0
	for _, v := range tasks {
		switch {
		case v.State == "run":
			active++
			done += v.Done
			total += v.Total
		case v.Locked || v.State == "review" || v.State == "error":
			attention++
		case v.State == "pause":
			paused++
		}
	}
	heading, detail, glyph = a.tr("complete"), a.tr("allDone"), "circle-check"
	switch {
	case active > 0:
		heading = a.msg("activeCount", map[string]any{"count": active})
		detail = a.tr("checkingFiles")
		glyph = "refresh-cw"
		if total > 0 {
			detail = a.size(done) + " / " + a.size(total)
		}
	case attention > 0:
		heading = a.msg("attentionCount", map[string]any{"count": attention})
		detail = a.tr("reviewHint")
		glyph = "circle-alert"
	case paused > 0:
		heading = a.msg("pausedCount", map[string]any{"count": paused})
		detail = a.tr("resumeHint")
		glyph = "pause"
	}
	return
}

func (a *app) banner(tasks []syncer.Status) {
	heading, detail, glyph, done, total := a.summary(tasks)
	ui.Row().Style(row, grow, s.Gap(18)).Children(func() {
		ui.Box().Style(s.Width(84), s.Height(84), s.NoShrink(true), s.Radius(42), s.Align(s.Center), s.Justify(s.Center), s.BorderWidth(6), s.BorderColor(s.RGBA(65, 146, 249, .18))).Children(func() {
			if total == 0 {
				icon(glyph, 36, blue)
				return
			}
			pc := min(1, float64(done)/float64(total))
			angle := pc * 2 * math.Pi
			large := 0
			if pc > .5 {
				large = 1
			}
			if pc > 0 {
				svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><path d="M50 3 A47 47 0 %d 1 %.4f %.4f" fill="none" stroke="currentColor" stroke-width="6" stroke-linecap="round"/></svg>`, large, 50+47*math.Sin(min(angle, 6.283)), 50-47*math.Cos(angle))
				ui.Icon(ui.MustParseSVG([]byte(svg))).Style(s.Position(s.Absolute), s.Left(-6), s.Top(-6), s.Width(84), s.Height(84), s.TextColor(blue))
			}
			ui.Text(a.percent(pc)).Style(s.TextColor(blue), s.FontSize(21), s.FontWeight(s.Bold))
		})
		ui.Column().Style(grow, s.Gap(8)).Children(func() {
			ui.Text(heading).Style(title)
			ui.Text(detail).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		})
	})
}

// safety tells whether the files are safe: when a sync last finished without
// error, and how many folders wait for the user, as the Review filter counts.
func (a *app) safety(tasks []syncer.Status) {
	var latest int64
	attention := 0
	for _, t := range tasks {
		latest = max(latest, t.Updated)
		if filterIndex(t) == 4 {
			attention++
		}
	}
	last := a.tr("notYet")
	if latest > 0 {
		last = a.timestamp(time.Unix(latest, 0))
	}
	color := s.Palette.Text
	if attention > 0 {
		color = orange
	}
	stat := func(label, value string, color s.Color) {
		ui.Column().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Text(label).Style(muted, compact)
			ui.Text(value).Style(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(color), compact).Tooltip(value)
		})
	}
	ui.Row().Style(row, s.NoShrink(true), s.Gap(20)).Children(func() {
		stat(a.tr("lastGood"), last, s.Palette.Text)
		ui.Box().Style(s.Width(1), s.Height(42), s.Background(s.Palette.Border))
		stat(a.tr("needsReview"), a.msg("folderTotal", map[string]any{"count": attention}), color)
	})
}

func (a *app) status(t syncer.Status) (string, string, s.Color) {
	switch {
	case t.State == "run":
		return a.tr("running"), "pause", blue
	case t.Locked:
		return a.tr("locked"), "lock", orange
	case t.State == "review":
		return a.tr("review"), "circle-alert", orange
	case t.State == "error":
		return a.tr("failed"), "circle-alert", orange
	case t.State == "pause":
		return a.tr("paused"), "play", s.Palette.TextMuted
	}
	return a.tr("synced"), "refresh-cw", green
}

func (a *app) pair(t syncer.Status) {
	label, key, color := a.status(t)
	link := func() { a.dialog.Set("detail:" + t.ID) }
	ui.Row().Style(row, s.Height(74), s.NoShrink(true), s.Radius(9), s.Hover(s.Background(s.RGBA(105, 141, 190, .055)))).Children(func() {
		ui.Row().Style(row, grow, s.Basis(0)).Role(ui.RoleButton).Focusable().Label(t.Name).OnClick(link).Children(func() {
			ui.Dynamic(func() { a.folderIcon(t) })
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text(t.Name).Style(strong, compact).Tooltip(t.Name)
				ui.Text(t.Local).Style(muted, compact).Tooltip(t.Local)
			})

		})
		ui.Text(map[string]string{"both": "⇄", "up": "→", "down": "←"}[t.Direction]).Style(s.FontSize(19), s.TextColor(s.Palette.TextMuted), s.Width(30), s.NoShrink(true)).Tooltip(a.method(t))
		ui.Row().Style(row, grow, s.Basis(0)).OnClick(link).Children(func() {
			ui.Dynamic(func() {
				typ := "cloud"
				for _, d := range a.clouds.Get() {
					if d.Name == t.Cloud {
						typ = provider(d.Type)
					}
				}
				icon(typ, 20, blue)
			})
			ui.Column().Style(grow, s.Gap(4)).Children(func() {
				ui.Text(t.Cloud).Style(compact).Tooltip(t.Cloud)
				ui.Text("/"+t.Remote).Style(muted, compact).Tooltip("/" + t.Remote)
			})
		})
		// The status only reports; the buttons beside it pause and sync.
		ui.Column().Style(s.Width(100), s.NoShrink(true), s.Gap(5)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.TextColor(color), compact).Tooltip(label)
			if t.State == "run" {
				fraction := -1.0
				if t.Total > 0 {
					fraction = float64(t.Done) / float64(t.Total)
				}
				ui.ProgressBar(fraction).Style(s.Width(98))
				if t.Rate > 0 {
					speed, tip := a.size(t.Rate)+"/s", ""
					if t.Left > 0 {
						tip = a.timeLeft(t.Left)
					}
					ui.Text(speed).Style(muted, s.FontSize(11), compact).Tooltip(cmp.Or(tip, speed))
				}
			} else if t.Updated > 0 {
				when := a.timestamp(time.Unix(t.Updated, 0))
				ui.Text(when).Style(muted, s.FontSize(11), compact).Tooltip(when)
			}
			if t.State != "run" && t.Skipped != nil {
				count := a.msg("skippedCount", map[string]any{"count": len(t.Skipped.Paths)})
				ui.Text(count).Style(s.FontSize(11), s.TextColor(orange), compact).Tooltip(count)
			}
		})
		ib(key, map[string]string{"pause": a.tr("pauseSync"), "play": a.tr("resumeSync"), "refresh-cw": a.tr("runNow"), "lock": a.tr("unlock"), "circle-alert": a.tr("detailsHint")}[key], func() { a.action(t) })
		ib("ellipsis", a.tr("details"), link)
	})
	ui.Divider()
}

func (a *app) history() {
	entries := a.core.History()
	slices.SortFunc(entries, func(x, y syncer.Event) int { return int(y.At - x.At) })
	if len(entries) == 0 {
		ui.Text(a.tr("noActivity")).Style(muted, s.Padding(20))
	}
	for _, v := range entries {
		ui.Row().Style(row, s.Height(54)).Children(func() {
			icon("history", 16, blue)
			ui.Text(v.Name).Style(strong, compact, grow).TooltipTruncated()
			ui.Text(a.say(v.Message)).Style(compact, grow).TooltipTruncated()
			ui.Text(a.timestamp(time.Unix(v.At, 0))).Style(muted, s.NoShrink(true))
		})
		ui.Divider()
	}
}

func (a *app) folderIcon(t syncer.Status) {
	shade := map[string]string{"google-drive": "#428bff", "onedrive": "#ffab45", "dropbox": "#25bd9f", "database": "#7390bf"}
	color := "#448fff"
	for _, c := range a.clouds.Get() {
		if c.Name == t.Cloud {
			if value := shade[provider(c.Type)]; value != "" {
				color = value
			}
		}
	}
	glyph := "folder-sync"
	box := ui.Box().Style(s.Width(40), s.Height(33), s.NoShrink(true))
	if t.Crypt != "" || a.isCrypt(t.Cloud) {
		glyph = "lock"
		box.Role(ui.RoleImage).Label(a.encryption(t)).Tooltip(a.encryption(t))
	}
	box.Children(func() {
		ui.Box().Style(s.Width(20), s.Height(12), s.Radius(4), s.Background(s.Hex(color)))
		ui.Box().Style(s.Position(s.Absolute), s.Top(5), s.Left(0), s.Width(40), s.Height(28), s.Background(s.Hex(color)), s.Radius(4), s.BorderColor(s.RGBA(255, 255, 255, .68)), s.BorderWidth(1, 0, 0, 0), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon(glyph, 16, s.Hex("#ffffff")) })
	})
}
