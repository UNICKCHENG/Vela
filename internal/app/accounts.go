package app

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

type cloudOption struct{ kind, label, icon string }

func (a *app) connectCloud(c *ui.Context) {
	var options []cloudOption
	if !syncer.Mobile {
		options = []cloudOption{
			{"drive", "Google Drive", provider("drive")},
			{"onedrive", "OneDrive", provider("onedrive")},
			{"dropbox", "Dropbox", provider("dropbox")},
		}
	}
	options = append(options,
		cloudOption{"s3", "Amazon S3", "database"},
		cloudOption{"other", a.tr("compatibleS3"), "cloud"},
		cloudOption{"import", a.tr("importConfig"), "folder-open"},
	)
	selected := ui.NewSignal(cloudOption{})
	ui.DynamicOn(selected.Get, func(o cloudOption) {
		if o.kind == "" {
			ui.Column().Style(s.Gap(5)).Children(func() {
				for _, item := range options {
					ui.Row().Style(row, selectionMotion, s.Height(46), s.Padding(0, 14), s.Radius(10), s.Background(s.Palette.Surface), s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(item.label).OnClick(func() { selected.Set(item) }).Children(func() {
						icon(item.icon, 21, blue)
						ui.Text(item.label).Style(strong)
						ui.Spacer()
						icon("chevron-right", 14, s.Palette.TextMuted)
					})
				}
			})
			ui.Row().Children(func() { ui.Spacer(); ui.Button(a.tr("cancel")).OnClick(a.close) })
			return
		}
		ui.Row().Style(row).Children(func() {
			icon(o.icon, 22, blue)
			ui.Text(o.label).Style(strong)
			ui.Spacer()
			ui.Button(a.tr("changeProvider")).OnClick(func() { selected.Set(cloudOption{}) })
		})
		if o.kind == "import" {
			a.importAccounts(c)
			return
		}
		a.newAccount(c, o)
	})
}

func (a *app) vaultFields(pass, repeat *ui.Signal[string]) {
	if len(a.clouds.Peek()) != 0 {
		return
	}
	ui.Text(a.tr("vaultHelp")).Style(muted)
	field(a.tr("vaultPass"), func() { ui.TextInput(pass).Password(true).Placeholder(a.tr("minimum")).Style(grow) })
	field(a.tr("repeat"), func() { ui.TextInput(repeat).Password(true).Style(grow) })
}

func (a *app) validVault(pass, repeat string) bool {
	return len(a.clouds.Peek()) != 0 || len([]rune(pass)) >= 12 && pass == repeat
}

func (a *app) saveAccounts(c *ui.Context, entries engine.Profiles, pass, source string, notice *ui.Signal[string]) {
	if err := a.core.AddAccounts(entries, pass, source); err != nil {
		notice.Set(a.message(err.Error()))
		return
	}
	a.dialog.Set("")
	a.load(c)
}

func connectionError(notice *ui.Signal[string]) {
	ui.Show(func() bool { return notice.Get() != "" }, func() { ui.Text(notice).Style(s.TextColor(orange), s.FontSize(12), s.MaxLines(2)).Tooltip(notice) })
}

func (a *app) importAccounts(c *ui.Context) {
	path, sourcePass := ui.NewSignal(""), ui.NewSignal("")
	pass, repeat := ui.NewSignal(""), ui.NewSignal("")
	notice := ui.NewSignal("")
	locked := ui.NewSignal(false)
	preview := ui.NewSignal[*engine.Profiles](nil)
	ui.Text(a.tr("importHint")).Style(muted)
	field("rclone.conf", func() {
		ui.TextInput(path).Placeholder(a.tr("configFile")).Style(grow)
		ui.Button(a.tr("choose")).OnClick(func() {
			paths, e := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: a.tr("configFile")})
			if e == nil && len(paths) > 0 {
				path.Set(paths[0])
			}
		})
	})
	ui.Watch(path.Get, func(_, _ string) { locked.Set(false); sourcePass.Set(""); preview.Set(nil); notice.Set("") })
	ui.Show(func() bool { return locked.Get() && preview.Get() == nil }, func() {
		field(a.tr("sourcePassword"), func() { ui.TextInput(sourcePass).Password(true).AutoFocus().Style(grow) })
	})
	ui.Dynamic(func() {
		p := preview.Get()
		if p == nil {
			return
		}
		var names []string
		for _, cloud := range p.Clouds() {
			label := cloud.Name + " (" + cloud.Type + ")"
			if cloud.Type == "crypt" {
				base, _, _ := strings.Cut((*p)[cloud.Name]["remote"], ":")
				label += " → " + base
			}
			names = append(names, label)
		}
		ui.Text(a.tr("reviewAccounts")).Style(strong)
		ui.ScrollView().Style(s.Height(72)).Children(func() { ui.Text(strings.Join(names, "\n")) })
	})
	ui.Show(func() bool { return preview.Get() != nil }, func() { a.vaultFields(pass, repeat) })
	connectionError(notice)
	ui.Row().Style(row).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(a.close)
		ui.PrimaryButton(func() string {
			if preview.Get() == nil {
				return a.tr("previewAccounts")
			}
			return a.tr("addCloud")
		}).OnClick(func() {
			notice.Set("")
			if preview.Peek() == nil {
				file := strings.TrimSpace(path.Peek())
				if !filepath.IsAbs(file) {
					notice.Set(a.tr("configFile"))
					return
				}
				profiles, e := engine.ReadProfiles(file, sourcePass.Peek(), false)
				if errors.Is(e, engine.ErrLocked) && !locked.Peek() {
					locked.Set(true)
					return
				}
				if e != nil {
					notice.Set(a.message(e.Error()))
					return
				}
				if len(profiles) == 0 {
					notice.Set(a.tr("noAccounts"))
					return
				}
				sourcePass.Set("")
				preview.Set(&profiles)
				return
			}

			if !a.validVault(pass.Peek(), repeat.Peek()) {
				notice.Set(a.tr("mismatch"))
				return
			}
			a.saveAccounts(c, *preview.Peek(), pass.Peek(), strings.TrimSpace(path.Peek()), notice)
		})
	})
}

func (a *app) hasCloud(name string) bool {
	for _, cloud := range a.clouds.Peek() {
		if strings.EqualFold(cloud.Name, name) {
			return true
		}
	}
	return false
}

func (a *app) exportConfig() {
	include := ui.NewSignal(false)
	notice := ui.NewSignal("")
	ui.Text(a.tr("exportTitle")).Style(title)
	ui.Text(a.tr("exportHelp")).Style(muted)
	for _, t := range a.tasks.Peek() {
		if t.Crypt == "" {
			continue
		}
		ui.Checkbox(include, a.tr("exportKeys"))
		ui.Show(include, func() { ui.Text(a.tr("exportKeyHelp")).Style(muted) })
		break
	}
	ui.Show(func() bool { return notice.Get() != "" }, func() {
		ui.Text(notice).Style(s.TextColor(orange))
	})
	ui.Row().Style(row, s.Padding(8, 0, 0, 0)).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(func() { a.dialog.Set("settings") })
		ui.PrimaryButton(a.tr("save")).OnClick(func() {
			notice.Set("")
			data, err := a.core.ExportConfig(include.Peek())
			if err != nil {
				notice.Set(a.message(err.Error()))
				return
			}
			file, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: a.win, Title: a.tr("exportTitle"), DefaultPath: "Vela-rclone.conf", CreateDirectories: true})
			if err != nil {
				notice.Set(a.tr("exportWrite"))
				return
			}
			if file == "" {
				return
			}
			if err = a.core.SaveExport(file, data); err != nil {
				notice.Set(a.message(err.Error()))
				return
			}
			a.close()
		})
	})
}
