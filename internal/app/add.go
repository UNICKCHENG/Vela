package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

type location struct{ Cloud, Dir string }
type inspection struct {
	location
	Mode, Error string
}

type directory struct {
	location
	Names []string
	Error string
}

func (a *app) add(c *ui.Context) {
	var names []string
	for _, v := range a.clouds.Peek() {
		names = append(names, v.Name)
	}
	if len(names) == 0 {
		return
	}
	defaultCloud := names[0]
	if key := a.page.Peek(); strings.HasPrefix(key, "cloud:") {
		defaultCloud = strings.TrimPrefix(key, "cloud:")
	}
	mode := ui.NewSignal(0)
	busy := ui.NewSignal(false)
	cloud, remote := ui.NewSignal(defaultCloud), ui.NewSignal("")
	locals := [2]*ui.Signal[string]{ui.NewSignal(""), ui.NewSignal("")}
	initialFreq := "自动"
	if syncer.Mobile {
		initialFreq = "手动"
	}
	if a.testRoot != "" {
		locals[0].Set(filepath.Join(a.testRoot, "Local"))
		locals[1].Set(filepath.Join(a.testRoot, "Restore"))
		remote.Set("Demo")
		initialFreq = "手动"
	}
	freq := ui.NewSignal(initialFreq)
	slidingPicker(mode, a.label("add"), a.tr("createSync"), a.tr("linkFolder")).Disabled(busy)
	ui.DynamicOn(mode.Get, func(i int) {
		a.syncForm(c, names, locals[i], cloud, remote, freq, busy, i == 1)
	})
}

// Each mode owns its password fields, direction and pending folder inspection.
func (a *app) syncForm(c *ui.Context, names []string, local, cloud, remote, freq *ui.Signal[string], busy *ui.Signal[bool], link bool) {
	oneWay := "up"
	remoteHint := "remoteHint"
	if link {
		oneWay = "down"
		remoteHint = "existingHint"
	}
	direction, mirror := ui.NewSignal(0), ui.NewSignal(false)
	localName := ui.NewSignal("")
	if syncer.Mobile {
		direction.Set(1)
		if strings.HasPrefix(local.Peek(), "content://") {
			local.Set("")
		}
	}
	secret, repeat, encrypted, content := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal(false)
	errMsg, advanced, exclude := ui.NewSignal(""), ui.NewSignal(false), ui.NewSignal("")
	browse, folder := ui.NewSignal(false), ui.NewSignal("")
	current := func() location { return location{cloud.Get(), strings.Trim(remote.Get(), "/")} }
	info := ui.NewAsync(current, func(ctx context.Context, l location) (inspection, error) {
		r := inspection{location: l}
		if l.Dir == "" {
			return r, nil
		}
		select {
		case <-ctx.Done():
			return r, nil
		case <-time.After(350 * time.Millisecond):
		}
		mode, e := a.core.Inspect(ctx, l.Cloud, l.Dir)
		if e != nil {
			r.Error = e.Error()
		} else {
			r.Mode = mode
		}
		return r, nil
	})
	ui.Watch(cloud.Get, func(_, prev string) {
		if prev == "" {
			return
		}
		remote.Set("")
		folder.Set("")
		browse.Set(false)
	})
	ui.Watch(direction.Get, func(_, _ int) {
		mirror.Set(false)
		errMsg.Set("")
	})
	ui.Watch(remote.Get, func(_, _ string) { secret.Set(""); repeat.Set(""); encrypted.Set(false); errMsg.Set("") })
	ui.ScrollView().Disabled(busy).Style(s.Dynamic(func() s.Attr {
		if syncer.Mobile {
			return s.Height(410)
		}
		if browse.Get() || encrypted.Get() {
			return s.Height(384)
		}
		if direction.Get() != 0 || advanced.Get() {
			return s.Height(336)
		}
		return s.Height(284)
	}), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Gap(7), s.Padding(3, 16, 4, 3), s.NoShrink(true)).Children(func() {
			localField := func() {
				field(a.tr("local"), func() {
					if syncer.Mobile {
						a.phoneLocal(local, localName, errMsg)
						return
					}
					if a.testRoot != "" {
						ui.SelectNamed(local, []string{filepath.Join(a.testRoot, "Local"), filepath.Join(a.testRoot, "Restore")}, filepath.Base).Style(grow)
						return
					}
					ui.TextInput(local).Placeholder(func() string {
						if link && direction.Get() == 0 {
							return a.tr("emptyLocal")
						}
						return a.tr("localHint")
					}).Style(grow)
					ui.Button(a.tr("choose")).OnClick(func() {
						folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true, CreateDirectories: true, Title: a.tr("chooseLocal")})
						if err != nil {
							errMsg.Set(a.tr("chooseFailed"))
							return
						}
						if len(folders) > 0 {
							p := folders[0]
							if !link && (remote.Peek() == "" || remote.Peek() == filepath.Base(local.Peek())) {
								remote.Set(filepath.Base(p))
							}
							local.Set(p)
						}
					})
				})
			}
			if !link {
				localField()
			}
			field(a.tr("clouds"), func() { ui.Select(cloud, names).Style(grow) })
			field(a.tr("remote"), func() {
				ui.TextInput(remote).Placeholder(a.tr(remoteHint)).Style(grow)
				ui.Button(a.tr("choose")).OnClick(func() { browse.Set(!browse.Peek()) })
			})
			ui.Show(browse, func() {
				dirs := ui.NewAsync(func() location { return location{cloud.Get(), folder.Get()} }, func(ctx context.Context, l location) (directory, error) {
					rows, e := a.core.Folders(ctx, l.Cloud, l.Dir)
					d := directory{location: l, Names: rows}
					if e != nil {
						d.Error = e.Error()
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
						if d.Error != "" {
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
			if link {
				localField()
			}
			if syncer.Mobile {
				ui.Text(a.tr(oneWay) + " · " + a.tr("manual")).Style(muted)
			} else {
				field(a.tr("direction"), func() {
					modes := ui.Segmented(direction, a.tr("both"), a.tr(oneWay)).FillEqually()
					modes.Style(grow, s.Basis(0))
					for i := range 2 {
						modes.Choice(i).Style(s.Padding(3, 3))
					}
				})
				ui.Show(func() bool { return direction.Get() != 0 }, func() { ui.Checkbox(mirror, a.tr("mirror")) })
				a.frequencyField(freq)
			}
			ui.Loading(func() { ui.Text(a.tr("inspect")).Style(muted) }, func() {
				ui.Dynamic(func() {
					r := info.Get()
					if r.location != current() {
						ui.Text(a.tr("inspect")).Style(muted)
						return
					}
					if r.Error != "" {
						a.retryRow(r.Error, func() { ui.Refresh(info) })
						return
					}
					if hint := modeMismatch(link, direction.Get(), r.Mode); hint != "" {
						ui.Text(a.tr(hint)).Style(s.FontSize(12), s.TextColor(orange))
						return
					}
					if a.isCrypt(r.Cloud) && r.Mode != "" {
						field(a.tr("encryption"), func() { icon("lock", 15, blue); ui.Text(a.tr("cryptRemote")).Style(muted) })
						if link && direction.Get() == 0 {
							ui.Text(a.tr("plain")).Style(muted)
						}
						return
					}
					switch r.Mode {
					case "":
						return
					case "full", "content":
						field(a.tr("original"), func() { ui.TextInput(secret).Password(true).Placeholder(a.tr("detected")).Style(grow) })
						if link {
							ui.Text(a.tr("decrypt")).Style(muted)
						}
					case "plain":
						if direction.Get() == 0 {
							ui.Text(a.tr("plain")).Style(muted)
						}
					default:
						field(a.tr("encryption"), func() {
							ui.Switch(encrypted, "").Label(a.tr("enableCrypt"))
							ui.Text(a.tr("plainLocal")).Style(muted)
						})
						ui.Show(encrypted, func() {
							ui.Checkbox(content, a.tr("contentsOnly"))
							field(a.tr("password"), func() { ui.TextInput(secret).Password(true).Placeholder(a.tr("minimum")).Style(grow) })
							field(a.tr("repeat"), func() { ui.TextInput(repeat).Password(true).Placeholder(a.tr("repeatHint")).Style(grow) })
							ui.Text(a.tr("keepSecret")).Style(muted)
						})
					}
				})
			})

			ui.Checkbox(advanced, a.tr("exclude"))
			ui.Show(advanced, func() { ui.TextInput(exclude).Placeholder(".git, node_modules, *.tmp") })
		})
	})
	ui.Show(func() bool { return errMsg.Get() != "" }, func() { ui.Text(errMsg).Style(s.TextColor(orange), s.FontSize(12), s.MaxLines(2)).Tooltip(errMsg) })

	ctx, cancelAdd := context.WithCancel(a.lifetime)
	ui.OnCleanup(cancelAdd)
	ui.Row().Style(row).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(a.close)
		ui.PrimaryButton(func() string {
			if busy.Get() {
				return a.tr("checkUpdate")
			}
			return a.tr("check")
		}).Disabled(func() bool {
			if busy.Get() || freq.Get() == "" {
				return true
			}
			l := current()
			if l.Dir == "" {
				return false
			}
			r := info.Get()
			return l != r.location || r.Error != "" || modeMismatch(link, direction.Get(), r.Mode) != ""
		}).OnClick(func() {
			l := location{cloud.Peek(), strings.Trim(remote.Peek(), "/")}
			r := info.Peek()
			if local.Peek() == "" || l.Dir == "" {
				errMsg.Set(a.tr("needPaths"))
				return
			}
			if r.location != l || r.Mode == "" {
				errMsg.Set(a.tr("wait"))
				return
			}
			if hint := modeMismatch(link, direction.Peek(), r.Mode); hint != "" {
				errMsg.Set(a.tr(hint))
				return
			}
			x := syncer.Spec{FromCloud: link, Local: local.Peek(), Cloud: l.Cloud, Remote: l.Dir, Direction: []string{"both", oneWay}[direction.Peek()], Mirror: mirror.Peek(), Frequency: freq.Peek()}
			if syncer.Mobile {
				x.Name = localName.Peek()
			}
			if advanced.Peek() {
				x.Exclude = exclude.Peek()
			}
			if !link && r.Mode == "new" && encrypted.Peek() && !a.isCrypt(l.Cloud) {
				x.Crypt = "full"
				if content.Peek() {
					x.Crypt = "content"
				}
				if len([]rune(secret.Peek())) < 12 || secret.Peek() != repeat.Peek() {
					errMsg.Set(a.tr("mismatch"))
					return
				}
			} else if r.Mode == "content" || r.Mode == "full" {
				x.Crypt = r.Mode
			}
			pass := secret.Peek()
			if x.Crypt != "" && pass == "" {
				errMsg.Set(a.tr("needPassword"))
				return
			}
			errMsg.Set("")
			busy.Set(true)
			a.jobs.Add(1)
			go func() {
				defer a.jobs.Done()
				addCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
				defer cancel()
				id, err := a.core.Add(addCtx, x, pass)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						busy.Set(false)
						errMsg.Set(a.message(err.Error()))
						return
					}
					if a.dialog.Peek() == "add" {
						a.close()
					}
					if a.page.Peek() != "cloud:"+x.Cloud {
						a.navigate("home")
					} else {
						a.filter.Set(0)
					}
					a.report(a.core.Start(id, "", ""))
				})
			}()
		})
	})
}

func modeMismatch(link bool, direction int, mode string) string {
	if link && mode == "new" {
		return "noCloudFiles"
	}
	if !link && direction == 0 && mode != "" && mode != "new" {
		return "linkInstead"
	}
	return ""
}
