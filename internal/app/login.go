package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
)

type drivePrompt struct {
	choices []engine.DriveChoice
	picked  chan string
}

type loginForm struct {
	busy   *ui.Signal[bool]
	notice *ui.Signal[string]
	drives *ui.Signal[*drivePrompt]
}

func (a *app) newAccount(c *ui.Context, o cloudOption) {
	ctx, cancel := context.WithCancel(a.lifetime)
	ui.OnCleanup(cancel)
	base := o.label
	if o.kind == "other" {
		base = "S3"
	}
	initial := base
	for i := 2; a.hasCloud(initial); i++ {
		initial = base + " " + strconv.Itoa(i)
	}
	name, region, endpoint := ui.NewSignal(initial), ui.NewSignal("us-east-1"), ui.NewSignal("")
	key, secret := ui.NewSignal(""), ui.NewSignal("")
	access := ui.NewSignal(0)
	form := loginForm{busy: ui.NewSignal(false), notice: ui.NewSignal(""), drives: ui.NewSignal[*drivePrompt](nil)}
	s3 := o.kind == "s3" || o.kind == "other"
	submit := a.tr("signIn")
	if s3 {
		submit = a.tr("addCloud")
	}
	ui.Column().Style(s.Gap(9)).Disabled(form.busy).Children(func() {
		field(a.tr("accountName"), func() { ui.TextInput(name).Style(grow) })
		if s3 {
			if o.kind == "other" {
				field(a.tr("endpoint"), func() { ui.TextInput(endpoint).Placeholder("https://s3.example.com").Style(grow) })
			}
			field(a.tr("region"), func() { ui.TextInput(region).Style(grow) })
			field("Access Key ID", func() { ui.TextInput(key).Style(grow) })
			field("Secret Key", func() { ui.TextInput(secret).Password(true).Style(grow) })
		} else if o.kind == "drive" {
			field(a.tr("driveAccess"), func() {
				slidingPicker(access, a.label("driveAccess"), a.tr("driveFiles"), a.tr("driveFull")).Style(grow, s.Basis(0))
			})
			ui.Text(func() string {
				if access.Get() == 1 {
					return a.tr("driveFullHint")
				}
				return a.tr("driveFilesHint")
			}).Style(muted, s.MinHeight(32))
			ui.Divider()
			ui.Text(a.tr("googleHint")).Style(muted)
			field("Client ID", func() { ui.TextInput(key).Style(grow) })
			field("Client Secret", func() { ui.TextInput(secret).Password(true).Style(grow) })
			ui.Button(a.tr("googleHelp")).Style(s.AlignSelf(s.Start)).OnClick(func() { _ = mygo.Shell.OpenExternal("https://rclone.org/drive/#making-your-own-client-id") })
		}
	})
	connectionError(form.notice)
	a.loginProgress(form)
	ui.Row().Style(row).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(a.close)
		ui.Show(func() bool { return !form.busy.Get() }, func() {
			ui.PrimaryButton(submit).OnClick(func() {
				form.notice.Set("")
				n, k, sec := strings.TrimSpace(name.Peek()), strings.TrimSpace(key.Peek()), secret.Peek()
				if !engine.ValidName(n) {
					form.notice.Set(a.tr("invalidAccount"))
					return
				}
				if a.hasCloud(n) {
					form.notice.Set(a.tr("duplicateAccount"))
					return
				}
				var profiles engine.Profiles
				if s3 {
					var err error
					profiles, err = engine.S3Profile(n, region.Peek(), k, sec, endpoint.Peek(), o.kind == "other")
					if err != nil {
						form.notice.Set(a.message(err.Error()))
						return
					}
				} else if (k == "") != (sec == "") {
					form.notice.Set(a.tr("clientPair"))
					return
				}
				if s3 {
					a.saveAccounts(c, profiles, "", form.notice)
					return
				}
				opts := engine.LoginOptions{ClientID: k, ClientSecret: sec, FullDriveAccess: access.Peek() == 1}
				a.browserLogin(ctx, c, o.kind, n, opts, form)
			})
		})
	})
}

func (a *app) loginProgress(form loginForm) {
	ui.Show(form.busy, func() {
		ui.Dynamic(func() {
			prompt := form.drives.Get()
			if prompt == nil {
				ui.Text(a.tr("waitingBrowser")).Style(muted)
				return
			}
			ids := make([]string, len(prompt.choices))
			labels := make(map[string]string, len(ids))
			for i, d := range prompt.choices {
				ids[i] = d.ID
				labels[d.ID] = d.Label
			}
			selected := ui.NewSignal(ids[0])
			ui.Row().Style(row).Children(func() {
				ui.Text(a.tr("chooseDrive"))
				ui.SelectNamed(selected, ids, func(id string) string { return labels[id] }).Style(grow)
				ui.PrimaryButton(a.tr("continue")).OnClick(func() {
					select {
					case prompt.picked <- selected.Peek():
					default:
					}
					form.drives.Set(nil)
				})
			})
		})
	})

}

func (a *app) browserLogin(ctx context.Context, c *ui.Context, kind, name string, opts engine.LoginOptions, form loginForm) {
	form.busy.Set(true)
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		flow, stop := context.WithTimeout(ctx, 5*time.Minute)
		defer stop()
		choose := func(auth context.Context, options []engine.DriveChoice) (string, error) {
			result := make(chan string, 1)
			c.Post(func() {
				if auth.Err() == nil {
					form.drives.Set(&drivePrompt{options, result})
				}
			})
			select {
			case id := <-result:
				return id, nil
			case <-auth.Done():
				return "", auth.Err()
			}
		}
		entries, err := engine.Authorize(flow, kind, name, opts, choose)
		if ctx.Err() != nil {
			return
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			form.busy.Set(false)
			form.drives.Set(nil)
			if err != nil {
				form.notice.Set(a.message(err.Error()))
				return
			}
			a.saveAccounts(c, entries, "", form.notice)
		})
	}()
}
