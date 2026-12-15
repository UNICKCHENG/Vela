package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/l10n"
	"vela/internal/update"
)

type updateState struct {
	message string
	release *update.Release
	path    string
	percent int
}

type updates struct {
	automatic *ui.Signal[bool]
	state     *ui.Signal[updateState]
	cancel    context.CancelFunc
	latest    func(context.Context, string) (*update.Release, error)
}

func newUpdates() *updates {
	return &updates{automatic: ui.NewSignal(true), state: ui.NewSignal(updateState{}), latest: update.Latest}
}

func (a *app) canUpdate() bool {
	return update.Supported() && a.testRoot == "" && appVersion != "dev"
}

const checkInterval = 24 * time.Hour

func (a *app) scheduleUpdates(c *ui.Context) {
	u := a.updates
	var automatic bool
	if preferences.Get("automaticChecks", &automatic) {
		u.automatic.Set(automatic)
	}
	var last time.Time
	preferences.Get("lastUpdateCheck", &last)
	first := true
	ui.Watch(u.automatic.Get, func(enabled, _ bool) {
		delay := time.Duration(0)
		if first {
			first = false
			delay = min(checkInterval, max(5*time.Second, time.Until(last.Add(checkInterval))))
		} else if err := preferences.Set("automaticChecks", enabled); err != nil {
			a.warning.Set(banner{msg: l10n.Message{Key: "updateSaveFailed"}})
		}
		if !enabled {
			return
		}
		var stop func()
		var check func()
		check = func() {
			a.checkUpdates(c)
			stop = c.After(checkInterval, check)
		}
		stop = c.After(delay, check)
		ui.OnCleanup(func() { stop() })
	})
}

func (a *app) checkUpdates(c *ui.Context) {
	u := a.updates
	old := u.state.Peek()
	if old.message == "checkUpdate" || old.message == "downloadingUpdate" || old.message == "updateReady" || old.message == "installingUpdate" {
		return
	}
	u.state.Set(updateState{message: "checkUpdate", release: old.release})
	version := currentBuild().version
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		release, err := u.latest(a.lifetime, version)
		state := updateState{message: "upToDate"}
		switch {
		case err != nil:
			state.message = "updateFailed"
		case release != nil:
			state = updateState{message: "updateAvailable", release: release}
		case a.win != nil:
			_ = preferences.Set("lastUpdateCheck", time.Now())
		}
		if a.lifetime.Err() == nil {
			c.Post(func() { u.state.Set(state) })
		}
	}()
}

func (a *app) downloadUpdate(c *ui.Context, release *update.Release) {
	u := a.updates
	if release == nil || u.state.Peek().message != "updateAvailable" {
		return
	}
	ctx, cancel := context.WithCancel(a.lifetime)
	u.cancel = cancel
	u.state.Set(updateState{message: "downloadingUpdate", release: release})
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		defer cancel()
		dir, err := os.UserCacheDir()
		var path string
		if err == nil {
			path, err = release.Download(ctx, filepath.Join(dir, "Vela", "updates"), func(percent int) {
				c.Post(func() { u.state.Set(updateState{message: "downloadingUpdate", release: release, percent: percent}) })
			})
		}
		state := updateState{message: "updateReady", release: release, path: path}
		switch {
		case ctx.Err() != nil && err != nil:
			state.message = "updateAvailable"
		case errors.Is(err, update.ErrInvalid):
			state.message = "updateMismatch"
		case err != nil:
			state.message = "downloadFailed"
		}
		if a.lifetime.Err() == nil {
			c.Post(func() { u.cancel = nil; u.state.Set(state) })
		}
	}()
}

// installUpdate replaces the running Vela.exe with the verified download,
// then quits; Run starts the new one once the state lock is free.
func (a *app) installUpdate(c *ui.Context) {
	u := a.updates
	ready := u.state.Peek()
	if ready.message != "updateReady" {
		return
	}
	u.state.Set(updateState{message: "installingUpdate", release: ready.release})
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		exe, err := os.Executable()
		if err == nil {
			err = update.Replace(exe, ready.path)
		}
		if a.lifetime.Err() != nil {
			return
		}
		c.Post(func() {
			if err != nil {
				u.state.Set(updateState{message: "installFailed", release: ready.release})
				return
			}
			a.relaunch = exe
			allowForeground()
			mygo.App.Quit()
		})
	}()
}

func (a *app) updateSetting() {
	u := a.updates
	ui.Row().Style(row, s.Height(50)).Children(func() {
		ui.Text(a.label("autoUpdates")).Style(s.FontSize(14))
		ui.Text(func() string {
			a.lang.Get()
			if u.automatic.Get() {
				return a.tr("dailyUpdates")
			}
			return a.tr("manualUpdates")
		}).Style(muted, grow, compact)
		ui.Switch(u.automatic, "").Label(a.label("autoUpdates"))
	})
}

func (a *app) updateStatus() {
	u := a.updates
	ui.Text(func() string {
		a.lang.Get()
		state := u.state.Get()
		switch state.message {
		case "updateAvailable":
			return a.msg(state.message, map[string]any{"version": state.release.Version})
		case "downloadingUpdate":
			return a.msg(state.message, map[string]any{"percent": a.percent(float64(state.percent) / 100)})
		}
		return a.tr(state.message)
	}).Style(muted)
	ui.Show(func() bool { return u.state.Get().message == "downloadingUpdate" }, func() {
		ui.Box().Style(s.Height(3), s.Radius(2), s.Background(s.Palette.Border), s.Margin(3, 0, 0, 0)).Children(func() {
			ui.Box().Style(s.Height(3), s.Radius(2), s.Background(blue), s.Dynamic(func() s.Attr {
				return s.Width(s.Percent(float32(u.state.Get().percent)))
			}))
		})
	})
}

func (a *app) updateAction() {
	c, u := ui.Current(), a.updates
	ui.DynamicOn(func() string { return u.state.Get().message }, func(message string) {
		switch message {
		case "checkUpdate", "installingUpdate":
			ui.Spinner()
		case "downloadingUpdate":
			settingsAction(a.label("cancel"), func() {
				if u.cancel != nil {
					u.cancel()
				}
			})
		case "updateReady":
			if runtime.GOOS == "windows" {
				ui.PrimaryButton(a.label("restartUpdate")).Style(s.FontSize(13), s.Height(28), s.Radius(8)).OnClick(func() { a.installUpdate(c) })
				return
			}
			preferenceButton(a.label("openInstaller"), func() {
				state := u.state.Peek()
				if err := mygo.Shell.OpenPath(state.path); err != nil {
					u.state.Set(updateState{message: "downloadFailed", release: state.release})
				}
			})
		case "updateAvailable":
			ui.PrimaryButton(a.label("getUpdate")).Style(s.FontSize(13), s.Height(28), s.Radius(8)).OnClick(func() { a.downloadUpdate(c, u.state.Peek().release) })
		case "updateFailed", "downloadFailed", "updateMismatch", "installFailed":
			settingsAction(func() string { return "GitHub ↗" }, func() { _ = mygo.Shell.OpenExternal(update.Releases) })
			settingsAction(a.label("retry"), func() { a.checkUpdates(c) })
		default:
			preferenceButton(a.label("checkUpdates"), func() { a.checkUpdates(c) })
		}
	})
}
