package app

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

func (a *app) method(t syncer.Status) string {
	if t.Mirror {
		if t.Direction == "up" {
			return a.tr("mirrorUp")
		}
		return a.tr("mirrorDown")
	}
	return map[string]string{"both": a.tr("both"), "up": a.tr("up"), "down": a.tr("down")}[t.Direction]
}

func (a *app) find(id string) syncer.Status {
	for _, t := range a.tasks.Peek() {
		if t.ID == id {
			return t
		}
	}
	return syncer.Status{}
}

func (a *app) action(t syncer.Status) {
	if a.configLocked.Peek() && t.State != "run" {
		a.openCloud()
		return
	}
	switch {
	case t.State == "run":
		a.report(a.core.Pause(t.ID))
	case t.Locked:
		a.dialog.Set("unlock:" + t.ID)
	case t.State == "review":
		a.dialog.Set("review:" + t.ID)
	case t.State == "error":
		a.dialog.Set("detail:" + t.ID)
	default:
		a.report(a.core.Start(t.ID, "", ""))
	}
}

func (a *app) buttons(label string, run func()) {
	ui.Row().Style(row, s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(a.close)
		ui.PrimaryButton(label).OnClick(run)
	})
}

// dangerButtons ends a dialog confirming a removal as macOS alerts do: the
// action shows in the danger color and is never the default, so the focus
// and Enter stay on Cancel.
func (a *app) dangerButtons(label string, run func()) {
	ui.Row().Style(row, s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(a.close).AutoFocus()
		ui.Button(label).Style(danger).OnClick(run)
	})
}

func field(label string, child func()) {
	ui.Row().Style(row, s.MinHeight(31), s.NoShrink(true)).Children(func() {
		ui.Text(label).Style(s.Width(108), s.NoShrink(true), s.FontSize(13))
		child()
	})
}

func (a *app) sheet(kind string, panel ui.Element) {
	if !syncer.Mobile {
		// Cap the height so a tall form scrolls its fields and keeps its buttons in view.
		panel.Style(s.Width(536), s.MaxWidth(560), s.MaxHeight(s.Percent(94)), s.Padding(24), s.Gap(12), s.Radius(18))
	}
	action, id, _ := strings.Cut(kind, ":")
	if action == "settings" {
		panel.Style(s.Width(584), s.MaxWidth(584), s.Padding(22, 24, 24, 24), s.Gap(16), s.Radius(20),
			s.Background(s.LightDark(s.Hex("#f5f6f8"), s.Hex("#1c1e23"))))
		a.settings()
		return
	}
	if action == "changePassword" {
		a.passwordForm(false, func() { a.dialog.Set("settings") })
		return
	}
	if action == "export" {
		a.exportConfig()
		return
	}
	if action == "configUnlock" {
		a.configUnlock()
		return
	}
	if action == "rememberVault" {
		a.rememberVaultForm()
		return
	}
	t := a.find(id)
	if action == "edit" {
		a.syncDialog(ui.Current(), &t)
		return
	}
	headline := map[string]string{"cloud": a.tr("connect"), "add": a.tr("add"), "review": a.tr("review"), "detail": a.tr("details"), "search": a.tr("search"), "unlock": a.tr("unlockCloud"), "remove": a.tr("removeSync")}[action]
	ui.Text(headline).Style(title)
	c := ui.Current()
	switch action {
	case "cloud":
		if a.testRoot != "" {
			ui.Text(a.tr("sandbox"))
			a.buttons(a.tr("openTest"), func() { a.showTestRoot(); a.close() })
			return
		}
		a.connectCloud(c)
	case "search":
		q := ui.NewSignal("")
		ui.TextInput(q).Placeholder(a.tr("searchHint")).AutoFocus()
		selected := strings.TrimPrefix(a.page.Peek(), "cloud:")
		if !strings.HasPrefix(a.page.Peek(), "cloud:") {
			selected = ""
		}
		results := ui.NewAsync(q.Get, func(ctx context.Context, query string) ([]syncer.Match, error) {
			return a.core.Search(ctx, query, selected), nil
		})
		ui.Dynamic(func() {
			items := results.Get()
			if len(items) == 0 {
				ui.Text(a.tr("noResults")).Style(muted, s.Height(295), s.Padding(28, 0), s.AlignSelf(s.Center))
				return
			}
			ui.List(items, func(v syncer.Match) string { return v.ID + "/" + v.Path }, func(v syncer.Match, _ ui.ListRow) {
				target := a.find(v.ID)
				path := filepath.Join(target.Local, v.Path)
				ui.Row().Style(row, s.Height(51), s.Padding(6, 10), s.Radius(8), s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(v.Path).Tooltip(path).OnClick(func() {
					mygo.Shell.ShowItemInFolder(path)
				}).Children(func() {
					icon("file-text", 18, blue)
					ui.Column().Style(grow, s.Gap(3)).Children(func() {
						ui.Text(v.Path).Style(compact)
						ui.Text(target.Name+"  ·  "+target.Cloud).Style(muted, compact)
					})
					ui.Text(a.size(v.Size)).Style(muted)
				})
			}).RowHeight(52).Style(s.Height(295))
		})
	case "detail":
		// Follow the task while the dialog is open: a sync that starts shows
		// its progress and is not offered again, and one that ends shows how.
		ui.DynamicOn(func() detailKey { a.tasks.Get(); return keyOf(a.find(id)) }, func(k detailKey) {
			if k.State != "run" {
				a.taskDetails(a.find(id))
				return
			}
			name := a.find(id).Name
			ui.Text(name).Style(strong, compact).Tooltip(name)
			ui.Dynamic(func() {
				a.tasks.Get()
				current := a.find(id)
				ui.Text(a.message(current.Message)).Style(muted)
				fraction := -1.0
				if current.Total > 0 {
					fraction = float64(current.Done) / float64(current.Total)
				}
				ui.ProgressBar(fraction).Style(s.Width(s.Fill))
			})
			ui.Row().Style(row).Children(func() {
				ui.Button(a.tr("pause")).OnClick(func() { a.close(); a.report(a.core.Pause(id)) })
				ui.Spacer()
				ui.PrimaryButton(a.tr("done")).OnClick(a.close)
			})
		})
	case "remove":
		ui.Text(a.msg("removePrompt", map[string]any{"name": t.Name})).Style(s.MaxLines(5))
		if t.KeyRef != "" {
			ui.Text(a.tr("retireKey")).Style(muted)
		}
		a.dangerButtons(a.tr("remove"), func() { a.close(); a.report(a.core.Remove(id)) })
	case "unlock":
		remember := ui.NewSignal(t.Remember)
		password := ui.NewSignal("")
		ui.Text(t.Cloud + ":/" + t.Remote).Style(muted)
		submit := func() {
			if password.Peek() == "" {
				return
			}
			a.close()
			a.report(a.core.Unlock(id, password.Peek(), remember.Peek()))
		}
		ui.TextInput(password).Password(true).Placeholder(a.tr("passwordOriginal")).OnSubmit(submit).AutoFocus()
		a.rememberField(remember)
		if t.State == "error" {
			ui.Text(a.message(t.Message)).Style(muted)
		}
		ui.Row().Style(row).Children(func() {
			ui.Spacer()
			ui.Button(a.tr("cancel")).OnClick(a.close)
			ui.PrimaryButton(a.tr("unlockCheck")).Disabled(func() bool { return password.Get() == "" }).OnClick(submit)
		})
	case "review":
		a.review(t)
	case "add":
		a.syncDialog(c, nil)
	}
}

func (a *app) review(t syncer.Status) {
	plan := a.core.Plan(t.ID)
	start := func(digest string) { a.close(); a.report(a.core.Start(t.ID, "", digest)) }
	a.reviewPlan(t, plan, func() { start(plan.Digest) }, a.close)
}

func (a *app) reviewPlan(t syncer.Status, plan syncer.Plan, confirm, cancel func()) {
	encryption := a.tr("plainCloud")
	if a.isCrypt(t.Cloud) {
		encryption = a.tr("cryptRemote")
	} else if t.Crypt == "full" {
		encryption = a.tr("encryptedCloud")
	} else if t.Crypt == "files" {
		encryption = a.tr("files")
	} else if t.Crypt == "content" {
		encryption = a.tr("contentCloud")
	}
	ui.Row().Style(row).Children(func() {
		ui.Text(t.Name).Style(strong, grow, compact).Tooltip(t.Name)
		ui.Text(a.method(t)+"  ·  "+encryption).Style(muted, compact)
	})
	ui.Column().Style(s.Gap(5)).Children(func() {
		local := t.Local
		if syncer.Mobile {
			local = t.Name
		}
		for _, v := range []string{local, t.Cloud + ":/" + t.Remote} {
			ui.Text(v).Style(muted, s.MaxLines(2)).Tooltip(v)
		}
	})
	ui.Text(a.msg("changes", map[string]any{"count": len(plan.Changes), "size": a.size(plan.Total)}))
	if plan.Risk {
		ui.Text(a.tr("risk")).Style(s.TextColor(orange))
	}
	listHeight := min(196, max(52, 12+len(plan.Changes)*32))
	ui.List(plan.Changes, func(x syncer.Change) string { return x.Path }, func(x syncer.Change, _ ui.ListRow) {
		label := map[string]string{"up": a.tr("upload"), "down": a.tr("download"), "removeLocal": a.tr("moveLocal"), "removeRemote": a.tr("moveRemote"), "conflict": a.tr("keepBoth")}[x.Action]
		if x.Replace {
			label = map[string]string{"up": a.tr("replaceRemote"), "down": a.tr("replaceLocal")}[x.Action]
		}
		ui.Row().Style(row, s.Height(30)).Children(func() {
			color := s.Palette.TextMuted
			if x.Replace || x.Action != "up" && x.Action != "down" {
				color = orange
			}
			ui.Text(label).Style(s.FontSize(12), s.TextColor(color), s.Width(126), compact).Tooltip(label)
			ui.Text(x.Path).Style(grow, compact).Tooltip(x.Path)
			ui.Text(a.size(x.Size)).Style(muted)
		})
	}).RowHeight(32).Style(s.Height(listHeight))
	ui.Row().Style(row, s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(cancel)
		ui.PrimaryButton(a.tr("confirm")).OnClick(confirm)
	})
}

func (a *app) showTestRoot() {
	if a.testRoot != "" {
		if mygo.Shell.OpenPath(a.testRoot) != nil {
			a.warning.Set(a.testRoot)
		}
	}
}

func (a *app) isCrypt(name string) bool {
	for _, cloud := range a.clouds.Peek() {
		if cloud.Name == name {
			return cloud.Type == "crypt"
		}
	}
	return false
}

func (a *app) openCloud() {
	if a.configLocked.Peek() {
		a.dialog.Set("configUnlock")
		return
	}
	a.dialog.Set("cloud")
}

func (a *app) configUnlock() {
	c := ui.Current()
	password, remember := ui.NewSignal(""), ui.NewSignal(true)
	ui.Row().Style(row).Children(func() {
		icon("lock", 19, blue)
		ui.Text(a.tr("unlockConfig")).Style(title)
	})
	ui.Text(a.tr("configHint"))

	submit := func() {
		if a.loading.Peek() || password.Peek() == "" {
			return
		}
		a.warning.Set("")
		a.loadConfig(c, password.Peek(), remember.Peek())
		password.Set("")
	}
	ui.TextInput(password).Password(true).Placeholder(a.tr("configPass")).OnSubmit(submit).AutoFocus()
	a.vaultKeychainField(remember)
	ui.Show(func() bool { return a.warning.Get() != "" }, func() {
		ui.Text(func() string { return a.message(a.warning.Get()) }).Style(s.TextColor(orange))
	})
	ui.Row().Style(row).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(func() { a.pendingAdd = false; a.warning.Set(""); a.close() })
		ui.PrimaryButton(a.tr("unlock")).Disabled(func() bool { return a.loading.Get() || password.Get() == "" }).OnClick(submit)
	})
}

func (a *app) retryRow(message string, retry func()) {
	ui.Row().Style(row).Children(func() {
		ui.Text(a.message(message)).Style(grow, s.FontSize(12), s.TextColor(orange))
		ui.Button(a.tr("retry")).OnClick(retry)
	})
}

// detailKey holds what the details dialog shows of a task. A running task
// keys on its state alone, so progress updates the bar without remaking the
// buttons.
type detailKey struct {
	syncer.Spec
	State, Message string
	Locked         bool
}

func keyOf(t syncer.Status) detailKey {
	if t.State == "run" {
		return detailKey{State: t.State}
	}
	return detailKey{t.Spec, t.State, t.Message, t.Locked}
}

func (a *app) taskDetails(t syncer.Status) {
	id := t.ID

	name := ui.NewSignal(t.Name)
	field(a.tr("name"), func() {
		if syncer.Mobile {
			ui.TextInput(name).Style(grow)
			return
		}
		ui.Text(t.Name).Style(grow, compact).Tooltip(t.Name)
	})
	field(a.tr("local"), func() {
		ui.Text(t.Local).Style(grow, compact).Tooltip(t.Local)
		ib("folder-open", a.tr("finder"), func() { mygo.Shell.ShowItemInFolder(t.Local) })
	})
	field(a.tr("remote"), func() { ui.Text(t.Cloud+":/"+t.Remote).Style(grow, compact).Tooltip(t.Cloud + ":/" + t.Remote) })
	field(a.tr("direction"), func() { ui.Text(a.method(t)) })
	field(a.tr("encryption"), func() {
		if a.isCrypt(t.Cloud) {
			ui.Text(a.tr("cryptRemote"))
			return
		}
		ui.Text(map[string]string{"": a.tr("off"), "full": a.tr("full"), "files": a.tr("files"), "content": a.tr("content")}[t.Crypt])
	})
	field(a.tr("frequency"), func() {
		if n := syncer.CustomMinutes(t.Frequency); n > 0 {
			ui.Text(strings.TrimSuffix(t.Frequency, "m") + " " + a.tr("minutes"))
		} else if t.Frequency == "自动" {
			ui.Text(a.tr("autoInterval"))
		} else {
			ui.Text(a.message(t.Frequency))
		}
	})
	if t.Message != "" {
		color := s.Palette.TextMuted
		if t.State == "error" || t.State == "review" {
			color = orange
		}
		ui.Text(a.message(t.Message)).Style(s.FontSize(13), s.TextColor(color))
	}
	if t.Skipped != nil {
		skipped := t.Skipped.Paths
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(a.msg("skippedCount", map[string]any{"count": len(skipped)})).Style(s.FontSize(13), s.TextColor(orange))
			ui.Text(a.tr("skippedHint")).Style(muted, s.FontSize(12), s.MaxLines(2))
		})
		ui.List(skipped, func(p string) string { return p }, func(p string, _ ui.ListRow) {
			ui.Text(p).Style(s.FontSize(12), compact).Tooltip(p)
		}).RowHeight(24).Style(s.Height(min(4, len(skipped))*24+4), s.NoShrink(true))
	}
	ui.Row().Style(row).Children(func() {
		ui.Button(a.tr("removeSync")).Style(danger).OnClick(func() { a.dialog.Set("remove:" + id) })
		ui.Spacer()
		if t.State == "ok" {
			ui.Button(a.tr("pause")).OnClick(func() { a.close(); a.report(a.core.Pause(id)) })
		}

		if syncer.Mobile {
			ui.Button(a.tr("save")).OnClick(func() { a.close(); a.report(a.core.Edit(id, name.Peek(), t.Frequency)) })
		} else {
			ui.Button(a.tr("editSync")).OnClick(func() {
				if a.configLocked.Peek() {
					a.openCloud()
					return
				}
				a.dialog.Set("edit:" + id)
			})
		}
		action := "runNow"
		switch {
		case t.Locked:
			action = "unlock"
		case t.State == "error":
			action = "retry"
		case t.State == "pause":
			action = "continue"
		case t.State == "review":
			action = "review"
		}
		ui.PrimaryButton(a.tr(action)).OnClick(func() {
			a.close()
			if syncer.Mobile && t.Name != name.Peek() {
				if err := a.core.Edit(id, name.Peek(), t.Frequency); err != nil {
					a.report(err)
					return
				}
			}
			if a.configLocked.Peek() {
				a.openCloud()
				return
			}
			if t.State == "error" && !t.Locked {
				a.report(a.core.Start(t.ID, "", ""))
				return
			}
			a.action(t)
		})
	})
}
