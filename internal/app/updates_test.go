package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/preferences"
	"github.com/egoist/mygo/ui"

	"vela/internal/update"
)

func TestUpdateSettings(t *testing.T) {
	if !update.Supported() {
		t.Skip("no installer for this platform")
	}
	old := appVersion
	appVersion = "0.1.1"
	defer func() { appVersion = old }()
	a := preview()
	a.dialog.Set("settings")
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	u := a.updates
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	release := &update.Release{Version: "v0.1.2"}
	for i, lang := range languages {
		click(languageNames[i])
		u.state.Set(updateState{})
		tt.Advance(300 * time.Millisecond)
		if !tt.HasExactText(a.tr("checkUpdates")) || !tt.HasExactText(a.tr("dailyUpdates")) {
			t.Fatal(tt.Texts())
		}
		capture(t, "updates-"+lang, tt.Image)
		for _, phase := range []string{"updateAvailable", "downloadingUpdate", "updateReady", "updateFailed"} {
			state := updateState{message: phase, release: release, percent: 52}
			if phase == "updateFailed" {
				state.release = nil
			}
			u.state.Set(state)
			tt.Advance(300 * time.Millisecond)
			r, ok := tt.Find(a.tr("autoUpdates"))
			if !ok || r.Y+r.H > 620 || !tt.HasExactText(currentBuild().system) {
				t.Fatal(lang, phase, r)
			}
			capture(t, "updates-"+phase+"-"+lang, tt.Image)
		}
	}
	click(languageNames[0])
	u.state.Set(updateState{})
	tt.Advance(300 * time.Millisecond)
	for i, step := range []struct {
		action, want string
		result       *update.Release
		err          error
	}{
		{"checkUpdates", "updateFailed", nil, errors.New("503 Service Unavailable")},
		{"retry", "upToDate", nil, nil},
		{"checkUpdates", "updateAvailable", release, nil},
	} {
		u.latest = func(ctx context.Context, v string) (*update.Release, error) { return step.result, step.err }
		click(a.tr(step.action))
		a.jobs.Wait()
		tt.Advance(time.Second)
		if u.state.Peek().message != step.want {
			t.Fatal(i, tt.Texts())
		}
	}
	tt.SetDark(true)
	tt.Advance(400 * time.Millisecond)
	available := u.state.Peek()
	u.state.Set(updateState{})
	tt.Advance(300 * time.Millisecond)
	capture(t, "settings-appearance-dark", tt.Image)
	u.state.Set(available)
	tt.Advance(300 * time.Millisecond)
	capture(t, "updates-dark", tt.Image)
	click(a.tr("done"))
	tt.Advance(300 * time.Millisecond)
	click("↑ Vela v0.1.2")
	if !tt.HasExactText(a.tr("getUpdate")) {
		t.Fatal(tt.Texts())
	}
}

func TestAutomaticChecks(t *testing.T) {
	mygo.App.SetPath(mygo.PathUserData, t.TempDir())
	defer mygo.App.SetPath(mygo.PathUserData, "")
	a := preview()
	u := a.updates
	count := 0
	u.latest = func(ctx context.Context, version string) (*update.Release, error) {
		count++
		return nil, nil
	}
	var c *ui.Context
	tt := ui.NewTester(func() { c = ui.Current(); a.scheduleUpdates(c); a.updateSetting() }, 480, 120)
	defer tt.Close()
	wait := func(d time.Duration, want int) {
		t.Helper()
		tt.Advance(d)
		a.jobs.Wait()
		tt.Frame()
		if count != want {
			t.Fatalf("got %d calls, want %d", count, want)
		}
	}
	wait(time.Second, 0)
	wait(5*time.Second, 1)
	if err := tt.Click(a.tr("autoUpdates")); err != nil {
		t.Fatal(err)
	}
	wait(checkInterval+time.Second, 1)
	var enabled bool
	if !preferences.Get("automaticChecks", &enabled) || enabled {
		t.Fatal("switch not saved")
	}
	a.checkUpdates(c)
	a.checkUpdates(c)
	wait(time.Second, 2)
	u.automatic.Set(true)
	tt.Frame()
	wait(time.Second, 3)
	wait(checkInterval, 4)
}

// A download Vela cannot put in place leaves it running and offers GitHub.
func TestInstallUpdateFailure(t *testing.T) {
	a := preview()
	u := a.updates
	var c *ui.Context
	tt := ui.NewTester(func() { c = ui.Current(); a.updateStatus() }, 480, 120)
	defer tt.Close()
	u.state.Set(updateState{message: "updateReady", path: filepath.Join(t.TempDir(), "missing")})
	a.installUpdate(c)
	a.installUpdate(c)
	a.jobs.Wait()
	tt.Frame()
	if got := u.state.Peek().message; got != "installFailed" || a.relaunch != "" || !tt.HasText(a.tr("installFailed")) {
		t.Fatalf("state %q, relaunch %q", got, a.relaunch)
	}
}
