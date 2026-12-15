package app

import (
	"context"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/l10n"
)

type directory struct {
	location
	Names []string
	Error l10n.Message
}

func (a *app) folderBrowser(cloud, remote, folder *ui.Signal[string], browse *ui.Signal[bool]) {
	ui.Show(browse, func() {
		dirs := ui.NewAsync(func() location { return location{cloud.Get(), folder.Get()} }, func(ctx context.Context, l location) (directory, error) {
			rows, e := a.core.Folders(ctx, l.Cloud, l.Dir)
			d := directory{location: l, Names: rows}
			if e != nil {
				d.Error = l10n.Of(e)
			}
			return d, nil
		})
		ui.Loading(func() { ui.Text(a.tr("reading")).Style(muted) }, func() {
			ui.Dynamic(func() {
				d := dirs.Get()
				if d.Dir != folder.Get() {
					ui.Text(a.tr("reading")).Style(muted)
					return
				}
				if d.Error.Key != "" {
					a.retryRow(d.Error, func() { ui.Refresh(dirs) })
					return
				}
				if d.Dir != "" {
					ui.Row().Style(row).Children(func() {
						ui.Button(a.tr("parent")).OnClick(func() {
							p := filepath.Dir(d.Dir)
							if p == "." {
								p = ""
							}
							folder.Set(p)
						})
						ui.Text("/"+d.Dir).Style(grow, compact)
						ui.Button(a.tr("useFolder")).OnClick(func() { remote.Set(d.Dir); browse.Set(false) })
					})
				}
				if len(d.Names) == 0 {
					ui.Text(a.tr("noFolders")).Style(muted)
					return
				}
				ui.List(d.Names, func(v string) string { return v }, func(name string, _ ui.ListRow) {
					p := filepath.Join(d.Dir, name)
					ui.Row().Style(row, s.Height(32)).Children(func() {
						icon("folder-open", 16, blue)
						ui.Text(name).Style(grow, compact).Tooltip(name).OnClick(func() { folder.Set(p) })
						ui.Button(a.tr("use")).OnClick(func() { remote.Set(p); browse.Set(false) })
						ib("chevron-right", a.tr("enter"), func() { folder.Set(p) })
					})
				}).RowHeight(36).Style(s.Height(min(152, 10+36*len(d.Names))))
			})
		})
	})
}
