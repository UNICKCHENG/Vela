// Package app owns the MyGo user interface and application lifecycle.
package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image/png"
	"log"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/desktop"
	"vela/internal/syncer"
)

// Run starts the native UI and waits for pending work on exit.
func Run() {
	home, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	app := newApp(nil)
	ctx, cancel := context.WithCancel(context.Background())

	localTest := slices.Contains(os.Args[1:], "--local-test")
	if runtime.GOOS == "darwin" && !localTest {
		app.keychain = mygo.Secrets.Service(vaultService)
	}
	if slices.Contains(os.Args[1:], "--test-setup") {
		// Walk through first-run setup with an empty profile that is removed on quit.
		home, err = os.MkdirTemp("", "Vela-Setup-")
		if err != nil {
			log.Fatal(err)
		}
		defer os.RemoveAll(home)
		app.keychain = &memoryKeychain{}
	}
	defer func() {
		cancel()
		app.jobs.Wait()
		if app.core != nil {
			app.core.Close()
		}
	}()
	// MyGo shows the first language when the system prefers none of Vela's.
	englishFirst := slices.DeleteFunc(slices.Clone(languages), func(tag string) bool { return tag == "en" })
	mygo.App.SetLanguages(slices.Insert(englishFirst, 0, "en")...)
	mygo.App.WhenReady(func() {
		if lang := mygo.App.Locale(); slices.Contains(languages, lang) {
			app.lang.Set(lang)
		} else {
			app.lang.Set("en")
		}
		app.region = mygo.App.Region()
		app.win = mygo.NewWindow(mygo.WindowOptions{Title: "Vela", Width: 1100, Height: 660, MinWidth: 930, MinHeight: 620, TitleBarStyle: mygo.TitleBarHiddenInset, TitleBarHeight: 54, Vibrancy: mygo.VibrancySidebar, Content: ui.View(func() { app.startup(ctx, home, localTest) })})
		if syncer.Mobile {
			mygo.App.OnDidResignActive(func() {
				if app.core != nil {
					app.core.Suspend()
				}
			})
		}
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			app.tray = desktop.Attach(app.win, trayIcon(), app.trayLabels, app.trayPanel, app.trayHeight)
		}
		if app.tray == nil {
			app.win.OnClosed(mygo.App.Quit)
		}
		done := make(chan os.Signal, 1)
		signal.Notify(done, os.Interrupt, syscall.SIGTERM)
		go func() { <-done; signal.Stop(done); mygo.App.Quit() }()
	})
	if err := mygo.App.Run(); err != nil {
		log.Println(err)
	}
}

type app struct {
	tray                  *desktop.Session
	updates               *updates
	lifetime              context.Context
	jobs                  sync.WaitGroup
	lang                  *ui.Signal[string]
	region                mygo.Region
	loading               *ui.Signal[bool]
	pendingAdd, scheduled bool
	configLocked          *ui.Signal[bool]
	// keychain holds the master password where the system offers one, and remembered
	// tells whether it holds the current password.
	keychain              syncer.FolderKeys
	remembered            *ui.Signal[bool]
	testRoot              string
	win                   *mygo.Window
	core                  *syncer.Service
	page, dialog, warning *ui.Signal[string]
	tasks                 *ui.Signal[[]syncer.Status]
	clouds                *ui.Signal[[]syncer.Cloud]
	filter                *ui.Signal[int]
	collapsed             *ui.Signal[bool]
}

func newApp(engine *syncer.Service) *app {
	return &app{updates: newUpdates(), lifetime: context.Background(), configLocked: ui.NewSignal(false), remembered: ui.NewSignal(false), lang: ui.NewSignal(languages[0]), core: engine, loading: ui.NewSignal(engine != nil), page: ui.NewSignal("home"), dialog: ui.NewSignal(""), warning: ui.NewSignal(""), filter: ui.NewSignal(0), collapsed: ui.NewSignal(false),
		tasks: ui.NewSignalFunc([]syncer.Status{}, slices.Equal[[]syncer.Status]), clouds: ui.NewSignalFunc([]syncer.Cloud{}, slices.Equal[[]syncer.Cloud])}
}

func (a *app) refresh() {
	data := a.core.Statuses()
	slices.SortFunc(data, func(x, y syncer.Status) int { return cmp.Or(cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID)) })
	prevTasks := a.tasks.Peek()
	a.tasks.Set(data)
	for _, t := range data {
		if t.State == "review" && a.dialog.Peek() == "" {
			for _, prev := range prevTasks {
				if prev.ID == t.ID && prev.State == "run" {
					a.dialog.Set("review:" + t.ID)
				}
			}
		}
	}
}

func (a *app) load(c *ui.Context) { a.loadConfig(c, "", false) }

// loadConfig reads the connections, unlocking them with password, else with the
// copy in the Keychain, and keeps password there when remember is set.
func (a *app) loadConfig(c *ui.Context, password string, remember bool) {
	a.loading.Set(true)
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		ctx, cancel := context.WithTimeout(a.lifetime, 15*time.Second)
		defer cancel()
		var clouds []syncer.Cloud
		var err error
		// known tells that this load learned whether the Keychain holds the password.
		known, saved := false, false
		if password != "" {
			clouds, err = a.core.UnlockConfig(ctx, password)
			if known = err == nil && a.keychain != nil; known {
				saved = a.keepVaultPassword(password, remember)
			}
		} else {
			clouds, err = a.core.Clouds(ctx)
			if errors.Is(err, syncer.ErrConfigLocked) {
				if stored, ok := a.unlockRemembered(ctx); ok {
					clouds, err, known, saved = stored, nil, true, true
				}
			}
		}
		if a.lifetime.Err() != nil {
			return
		}
		c.Post(func() {
			a.loading.Set(false)
			if errors.Is(err, syncer.ErrConfigLocked) {
				a.configLocked.Set(true)
				if password != "" {
					a.warning.Set(syncer.ErrConfigLocked.Error())
				}
				if a.dialog.Peek() == "" && password == "" {
					a.dialog.Set("configUnlock")
				}
				return
			}
			requested := a.pendingAdd
			a.pendingAdd = false
			if err != nil {
				a.warning.Set("无法读取连接，请检查配置文件。")
				return
			}
			a.warning.Set("")
			a.configLocked.Set(false)
			if known {
				a.rememberVault(remember || saved, saved)
			}
			if a.dialog.Peek() == "configUnlock" {
				a.close()
			}
			a.clouds.Set(clouds)
			a.refresh()
			if !a.scheduled {
				a.scheduled = true
				a.core.Schedule()
			}
			if requested && a.dialog.Peek() == "" {
				a.openAdd()
			}
		})
	}()
}

func (a *app) report(err error) {
	if err != nil {
		a.warning.Set(err.Error())
	} else {
		a.warning.Set("")
	}
	a.refresh()
}

func (a *app) navigate(key string) { a.page.Set(key); a.filter.Set(0) }
func (a *app) close()              { a.pendingAdd = false; a.dialog.Set("") }
func (a *app) openAdd() {
	if a.loading.Peek() {
		a.pendingAdd = true
		return
	}
	if a.configLocked.Peek() {
		a.pendingAdd = true
		a.dialog.Set("configUnlock")
		return
	}
	if len(a.clouds.Peek()) == 0 {
		a.pendingAdd = true
		a.dialog.Set("cloud")
		return
	}
	a.dialog.Set("add")
}

func trayIcon() []byte {
	img := ui.Render(func() {
		ui.Current().Root().Style(s.Background(s.Transparent))
		icon("vela", 16, blue)
	}, 16, 16, 2)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
