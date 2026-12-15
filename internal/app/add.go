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
	"vela/internal/l10n"
	"vela/internal/syncer"
)

type location struct{ Cloud, Dir string }
type inspection struct {
	location
	Mode  string
	Error l10n.Message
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
		a.syncForm(c, names, ui.NewSignal(edit.Local), ui.NewSignal(edit.Cloud), ui.NewSignal(edit.Remote), ui.NewSignal(edit.Frequency), edit)
		return
	}
	defaultCloud := names[0]
	if key := a.page.Peek(); strings.HasPrefix(key, "cloud:") {
		defaultCloud = strings.TrimPrefix(key, "cloud:")
	}
	local, cloud, remote := ui.NewSignal(""), ui.NewSignal(defaultCloud), ui.NewSignal("")
	initialFreq := syncer.Auto
	if syncer.Mobile {
		initialFreq = syncer.Manual
	}
	if a.testRoot != "" {
		local.Set(filepath.Join(a.testRoot, "Local"))
		remote.Set("Demo")
		initialFreq = syncer.Manual
	}
	a.syncForm(c, names, local, cloud, remote, ui.NewSignal(initialFreq), nil)
}

// directions lists the sync modes in the order the form offers them.
var directions = []string{"both", "up", "down"}

// The password fields follow the inspected cloud folder, so one form both
// creates a new sync and links an existing folder.
func (a *app) syncForm(c *ui.Context, names []string, local, cloud, remote, freq *ui.Signal[string], edit *syncer.Status) {
	busy := ui.NewSignal(false)
	mismatch := func(dir int, mode string) string {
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
			r.Error = l10n.Of(e)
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
	if syncer.Mobile && edit == nil {
		// A phone syncs one way: down from a cloud folder with files, otherwise up.
		ui.Watch(func() string { return info.Get().Mode }, func(mode, _ string) {
			direction.Set(map[bool]int{false: 1, true: 2}[mode != "" && mode != "new"])
		})
	}
	ui.Watch(func() string { return directions[direction.Get()] }, func(_, prev string) {
		if prev != "" {
			mirror.Set(false)
			errMsg.Set("")
		}
	})
	ui.Watch(local.Get, func(_, _ string) { errMsg.Set("") })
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
			}, back)
			return
		}
		if edit != nil {
			ui.Text(a.tr("editSync")).Style(title)
		}
		// Fit the fields and scroll only when the window is too short for them.
		ui.ScrollView().Disabled(busy).Style(s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Gap(7), s.Padding(3, 16, 4, 3), s.NoShrink(true)).Children(func() {
				if edit != nil {
					field(a.tr("name"), func() { ui.TextInput(localName).Style(grow); noHint() })
				}
				localField := func() {
					field(a.tr("local"), func() {
						if syncer.Mobile {
							a.phoneLocal(local, localName, errMsg)
							return
						}
						if a.testRoot != "" {
							ui.SelectNamed(local, []string{filepath.Join(a.testRoot, "Local"), filepath.Join(a.testRoot, "Restore")}, filepath.Base).Style(grow)
							a.hint("infoLocal")
							return
						}
						ui.TextInput(local).Placeholder(a.tr("localHint")).Style(grow)
						ui.Button(a.tr("choose")).OnClick(func() {
							folders, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Directory: true, CreateDirectories: true, Title: a.tr("chooseLocal")})
							if err != nil {
								errMsg.Set(a.tr("chooseFailed"))
								return
							}
							if len(folders) > 0 {
								p := folders[0]
								if edit == nil && (remote.Peek() == "" || remote.Peek() == filepath.Base(local.Peek())) {
									remote.Set(filepath.Base(p))
								}
								local.Set(p)
							}
						})
						a.hint("infoLocal")
					})
				}
				localField()
				field(a.tr("clouds"), func() { ui.Select(cloud, names).Style(grow); noHint() })
				field(a.tr("remote"), func() {
					ui.TextInput(remote).Placeholder(a.tr("remoteHint")).Style(grow)
					ui.Button(a.tr("choose")).OnClick(func() { browse.Set(!browse.Peek()) })
					a.hint("infoRemote")
				})
				a.folderBrowser(cloud, remote, folder, browse)
				if syncer.Mobile {
					ui.Text(func() string { return a.tr(directions[direction.Get()]) + " · " + a.tr("manual") }).Style(muted)
				} else {
					field(a.tr("direction"), func() {
						labels := make([]string, len(directions))
						for i, key := range directions {
							labels[i] = a.tr(key)
						}
						modes := ui.Segmented(direction, labels...).FillEqually()
						modes.Style(grow, s.Basis(0))
						for i, key := range directions {
							modes.Choice(i).Style(s.Padding(3, 3)).Tooltip(a.tr(modeInfo(key, false)))
						}
						a.hint("infoDirection")
					})
					ui.Show(func() bool { return direction.Get() != 0 }, func() {
						ui.Checkbox(mirror, a.tr("mirror")).Tooltip(func() string { return a.tr(modeInfo(directions[direction.Get()], true)) })
					})
					a.frequencyField(freq)
				}
				ui.Loading(func() { ui.Text(a.tr("inspect")).Style(muted) }, func() {
					ui.Dynamic(func() {
						r := info.Get()
						if r.location != current() {
							ui.Text(a.tr("inspect")).Style(muted)
							return
						}
						if r.Error.Key != "" {
							a.retryRow(r.Error, func() { ui.Refresh(info) })
							return
						}
						if hint := mismatch(direction.Get(), r.Mode); hint != "" {
							ui.Text(a.tr(hint)).Style(s.FontSize(12), s.TextColor(orange))
							return
						}
						if a.isCrypt(r.Cloud) && r.Mode != "" {
							field(a.tr("encryption"), func() { icon("lock", 15, blue); ui.Text(a.tr("cryptRemote")).Style(muted) })
							if edit == nil && r.Mode != "new" && direction.Get() == 0 {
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
									field(a.tr("original"), func() {
										ui.TextInput(secret).Password(true).Placeholder(a.tr("passwordOriginal")).Style(grow)
										a.hint("infoFolderPassword")
									})
								}
								a.rememberField(remember)
							}
							ui.Text(a.tr("changeEncryption")).Style(muted)
						case "full", "files", "content":
							field(a.tr("encryption"), func() { ui.Text(a.tr(r.Mode)).Style(grow); a.hint("infoCrypt") })
							field(a.tr("original"), func() {
								ui.TextInput(secret).Password(true).Placeholder(a.tr("detected")).Style(grow)
								a.hint("infoFolderPassword")
							})
							a.rememberField(remember)
							if edit == nil {
								ui.Text(a.tr("decrypt")).Style(muted)
							}
						case "plain":
							if direction.Get() == 0 {
								ui.Text(a.tr("plain")).Style(muted)
							}
						default:
							ui.Text(a.tr("emptyCloud")).Style(muted)
							field(a.tr("encryption"), func() {
								ui.Switch(encrypted, "").Label(a.tr("enableCrypt"))
								ui.Text(a.tr("plainLocal")).Style(muted, grow)
								a.hint("infoCrypt")
							})
							ui.Show(encrypted, func() {
								field(a.tr("encryptWhat"), func() {
									ui.SelectNamed(crypt, []string{"full", "files", "content"}, a.tr).Style(grow, s.Basis(0))
									noHint()
								})
								field(a.tr("password"), func() {
									ui.TextInput(secret).Password(true).Placeholder(a.tr("minimum")).Style(grow)
									a.hint("infoFolderPassword")
								})
								field(a.tr("repeat"), func() { ui.TextInput(repeat).Password(true).Placeholder(a.tr("repeatHint")).Style(grow); noHint() })
								a.rememberField(remember)
								ui.Text(a.tr("keepSecret")).Style(muted)
							})
						}
					})
				})

				ui.Row().Style(row).Children(func() {
					ui.Checkbox(advanced, a.tr("exclude"))
					a.hint("infoExclude")
					ui.Spacer()
					ui.Text(a.tr("ignoredAuto")).Style(muted, s.MaxLines(1)).Tooltip(a.tr("ignoredList"))
				})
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
				return l != r.location || r.Error.Key != "" || mismatch(direction.Get(), r.Mode) != ""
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
				x := syncer.Spec{Local: local.Peek(), Cloud: l.Cloud, Remote: l.Dir, Direction: directions[direction.Peek()], Mirror: mirror.Peek(), Frequency: freq.Peek()}
				if syncer.Mobile {
					x.Name = localName.Peek()
				}
				if edit != nil {
					x.Name = strings.TrimSpace(localName.Peek())
					if x.Name == "" {
						x.Name = edit.Name
					}
				}
				if advanced.Peek() {
					x.Exclude = exclude.Peek()
				}
				if r.Mode == "new" && encrypted.Peek() && !a.isCrypt(l.Cloud) {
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
							errMsg.Set(a.explain(err))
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
