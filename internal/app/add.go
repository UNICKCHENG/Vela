package app

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

type location struct{ Cloud, Dir string }
type inspection struct {
	location
	Mode, Error string
}

func (a *app) rememberField(remember *ui.Signal[bool]) {
	if runtime.GOOS == "darwin" && !syncer.Mobile && a.testRoot == "" {
		ui.Checkbox(remember, a.tr("rememberFolder"))
	}
}

func (a *app) syncDialog(c *ui.Context, edit *syncer.Status) {
	var names []string
	for _, v := range a.clouds.Peek() {
		names = append(names, v.Name)
	}
	if len(names) == 0 {
		return
	}
	if edit != nil {
		a.syncForm(c, names, ui.NewSignal(edit.Local), ui.NewSignal(edit.Cloud), ui.NewSignal(edit.Remote), ui.NewSignal(edit.Frequency), ui.NewSignal(false), false, edit)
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
		a.syncForm(c, names, locals[i], cloud, remote, freq, busy, i == 1, nil)
	})
}

// Each mode owns its password fields, direction and pending folder inspection.
func (a *app) syncForm(c *ui.Context, names []string, local, cloud, remote, freq *ui.Signal[string], busy *ui.Signal[bool], link bool, edit *syncer.Status) {
	oneWay := "up"
	remoteHint := "remoteHint"
	if link {
		oneWay = "down"
		remoteHint = "existingHint"
	}
	directions := []string{"both", oneWay}
	if edit != nil {
		directions = []string{"both", "up", "down"}
	}
	mismatch := func(dir int, mode string) string {
		if edit == nil {
			return modeMismatch(link, dir, mode)
		}
		if directions[dir] == "down" && mode == "new" {
			return "noCloudFiles"
		}
		return ""
	}
	initial := syncer.Spec{Crypt: "full"}
	index := 0
	if edit != nil {
		initial = edit.Spec
		index = slices.Index(directions, initial.Direction)
		if initial.Crypt == "" {
			initial.Crypt = "full"
		}
	} else if syncer.Mobile {
		index = 1
		if strings.HasPrefix(local.Peek(), "content://") {
			local.Set("")
		}
	}
	direction, mirror := ui.NewSignal(index), ui.NewSignal(initial.Mirror)
	localName := ui.NewSignal(initial.Name)
	secret, repeat, encrypted := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false)
	crypt, remember := ui.NewSignal(initial.Crypt), ui.NewSignal(initial.Remember)
	errMsg, advanced, exclude := ui.NewSignal(""), ui.NewSignal(initial.Exclude != ""), ui.NewSignal(initial.Exclude)
	browse, folder := ui.NewSignal(false), ui.NewSignal("")
	current := func() location { return location{cloud.Get(), strings.Trim(remote.Get(), "/")} }
	info := ui.NewAsync(current, func(ctx context.Context, l location) (inspection, error) {
		r := inspection{location: l}
		if edit != nil && l.Cloud == edit.Cloud && l.Dir == edit.Remote {
			r.Mode = "current"
			return r, nil
		}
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
	ui.Watch(func() string { return directions[direction.Get()] }, func(_, prev string) {
		if prev != "" {
			mirror.Set(false)
			errMsg.Set("")
		}
	})
	ui.Watch(current, func(v, prev location) {
		secret.Set("")
		repeat.Set("")
		errMsg.Set("")
		encrypted.Set(edit != nil && edit.Crypt != "")
		if prev.Cloud != "" {
			remember.Set(edit != nil && edit.Remember && v.Cloud == edit.Cloud && v.Dir == edit.Remote)
		}
	})
	preview := ui.NewSignal[*syncer.Revision](nil)
	ui.DynamicOn(preview.Get, func(r *syncer.Revision) {
		if r != nil {
			ui.Text(a.tr("review")).Style(title)
			if edit.KeyRef != "" && r.Status().KeyRef != edit.KeyRef {
				ui.Text(a.tr("retireKey")).Style(muted)
			}
			back := func() { preview.Set(nil) }
			a.reviewPlan(r.Status(), r.Plan(), func() {
				a.close()
				err := a.core.ApplyEdit(r)
				if err == nil && edit.Cloud != r.Status().Cloud {
					a.navigate("home")
				}
				a.report(err)
			}, back, back)
			return
		}
		if edit != nil {
			ui.Text(a.tr("editSync")).Style(title)
		}
		ui.ScrollView().Disabled(busy).Style(s.Dynamic(func() s.Attr {
			if syncer.Mobile {
				return s.Height(410)
			}
			if browse.Get() || encrypted.Get() {
				return s.Height(384)
			}
			if edit != nil || direction.Get() != 0 || advanced.Get() {
				return s.Height(336)
			}
			return s.Height(284)
		}), s.NoShrink(true)).Children(func() {
			ui.Column().Style(s.Gap(7), s.Padding(3, 16, 4, 3), s.NoShrink(true)).Children(func() {
				if edit != nil {
					field(a.tr("name"), func() { ui.TextInput(localName).Style(grow) })
				}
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
								if edit == nil && !link && (remote.Peek() == "" || remote.Peek() == filepath.Base(local.Peek())) {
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
				a.folderBrowser(cloud, remote, folder, browse)
				if link {
					localField()
				}
				if syncer.Mobile {
					ui.Text(a.tr(oneWay) + " · " + a.tr("manual")).Style(muted)
				} else {
					field(a.tr("direction"), func() {
						labels := make([]string, len(directions))
						for i, key := range directions {
							labels[i] = a.tr(key)
						}
						modes := ui.Segmented(direction, labels...).FillEqually()
						modes.Style(grow, s.Basis(0))
						for i := range directions {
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
						if hint := mismatch(direction.Get(), r.Mode); hint != "" {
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
						case "current":
							field(a.tr("encryption"), func() {
								if edit.Crypt == "" {
									ui.Text(a.tr("off"))
								} else {
									ui.Text(a.tr(edit.Crypt)).Style(grow)
								}
							})
							if edit.Crypt != "" {
								if edit.Locked {
									field(a.tr("original"), func() { ui.TextInput(secret).Password(true).Placeholder(a.tr("passwordOriginal")).Style(grow) })
								}
								a.rememberField(remember)
							}
							ui.Text(a.tr("changeEncryption")).Style(muted)
						case "full", "files", "content":
							field(a.tr("encryption"), func() { ui.Text(a.tr(r.Mode)).Style(grow) })
							field(a.tr("original"), func() { ui.TextInput(secret).Password(true).Placeholder(a.tr("detected")).Style(grow) })
							a.rememberField(remember)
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
								field(a.tr("encryptWhat"), func() { ui.SelectNamed(crypt, []string{"full", "files", "content"}, a.tr).Style(grow, s.Basis(0)) })
								field(a.tr("password"), func() { ui.TextInput(secret).Password(true).Placeholder(a.tr("minimum")).Style(grow) })
								field(a.tr("repeat"), func() { ui.TextInput(repeat).Password(true).Placeholder(a.tr("repeatHint")).Style(grow) })
								a.rememberField(remember)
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

		// Renaming and rescheduling never require a cloud scan or resume a paused task.
		quickEdit := func() bool {
			if edit == nil {
				return false
			}
			rules := ""
			if advanced.Get() {
				rules = exclude.Get()
			}
			return local.Get() == edit.Local && current() == (location{edit.Cloud, edit.Remote}) &&
				directions[direction.Get()] == edit.Direction && mirror.Get() == edit.Mirror &&
				remember.Get() == edit.Remember && rules == edit.Exclude && secret.Get() == ""
		}
		ctx, cancelAdd := context.WithCancel(a.lifetime)
		ui.OnCleanup(cancelAdd)
		ui.Row().Style(row).Children(func() {
			ui.Spacer()
			ui.Button(a.tr("cancel")).OnClick(a.close)
			ui.PrimaryButton(func() string {
				if busy.Get() {
					return a.tr("checkUpdate")
				}
				if quickEdit() {
					return a.tr("save")
				}
				return a.tr("check")
			}).Disabled(func() bool {
				if busy.Get() || freq.Get() == "" {
					return true
				}
				if quickEdit() {
					return false
				}
				l := current()
				if l.Dir == "" {
					return false
				}
				r := info.Get()
				return l != r.location || r.Error != "" || mismatch(direction.Get(), r.Mode) != ""
			}).OnClick(func() {
				if quickEdit() {
					a.close()
					a.report(a.core.Edit(edit.ID, strings.TrimSpace(localName.Peek()), freq.Peek()))
					return
				}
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
				if hint := mismatch(direction.Peek(), r.Mode); hint != "" {
					errMsg.Set(a.tr(hint))
					return
				}
				x := syncer.Spec{FromCloud: link, Local: local.Peek(), Cloud: l.Cloud, Remote: l.Dir, Direction: directions[direction.Peek()], Mirror: mirror.Peek(), Frequency: freq.Peek()}
				if syncer.Mobile {
					x.Name = localName.Peek()
				}
				if edit != nil {
					x.Name = strings.TrimSpace(localName.Peek())
					if x.Name == "" {
						x.Name = edit.Name
					}
					switch x.Direction {
					case "down":
						x.FromCloud = true
					case "both":
						x.FromCloud = r.Mode != "new"
						if r.Mode == "current" && x.Local == edit.Local {
							x.FromCloud = edit.FromCloud
						}
					}
				}
				if advanced.Peek() {
					x.Exclude = exclude.Peek()
				}
				if !link && r.Mode == "new" && encrypted.Peek() && !a.isCrypt(l.Cloud) {
					x.Crypt = crypt.Peek()
					if len([]rune(secret.Peek())) < 12 || secret.Peek() != repeat.Peek() {
						errMsg.Set(a.tr("mismatch"))
						return
					}
				} else if r.Mode == "current" {
					x.Crypt = edit.Crypt
				} else if engine.ValidCryptMode(r.Mode) {
					x.Crypt = r.Mode
				}
				x.Remember = x.Crypt != "" && remember.Peek()
				pass := secret.Peek()
				if x.Crypt != "" && pass == "" && (r.Mode != "current" || edit.Locked) {
					errMsg.Set(a.tr("needPassword"))
					return
				}
				errMsg.Set("")
				busy.Set(true)
				a.jobs.Add(1)
				go func() {
					defer a.jobs.Done()
					timeout := 20 * time.Second
					if edit != nil {
						timeout = 5 * time.Minute
					}
					addCtx, cancel := context.WithTimeout(ctx, timeout)
					defer cancel()
					var id string
					var rev *syncer.Revision
					var err error
					if edit != nil {
						rev, err = a.core.PreviewEdit(addCtx, edit.ID, x, pass)
					} else {
						id, err = a.core.Add(addCtx, x, pass)
					}
					c.Post(func() {
						if ctx.Err() != nil {
							return
						}
						if err != nil {
							busy.Set(false)
							errMsg.Set(a.message(err.Error()))
							return
						}
						if rev != nil {
							busy.Set(false)
							preview.Set(rev)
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
