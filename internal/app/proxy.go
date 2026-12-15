package app

import (
	"slices"

	"github.com/egoist/mygo/plugins/preferences"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/l10n"
	"vela/internal/proxy"
)

// proxyKey names the saved setting in the preferences and its password in
// the Keychain.
const proxyKey = "proxy"

var (
	errProxyKeychain = l10n.Message{Key: "proxyKeychain"}
	errProxySave     = l10n.Message{Key: "proxySaveFailed"}
)

var proxyModes = []proxy.Mode{proxy.ModeSystem, proxy.ModeDirect, proxy.ModeCustom}

// loadProxy applies the saved proxy before any connection opens. Without
// a saved one, or with one that can't be read, the system's applies.
func (a *app) loadProxy() {
	var saved proxy.Setting
	if !preferences.Get(proxyKey, &saved) {
		return
	}
	if saved.Mode == proxy.ModeCustom && a.keychain != nil {
		if pass, err := a.keychain.Get(proxyKey); err == nil {
			saved.Password = string(pass)
		}
	}
	_ = proxy.Set(saved)
}

// useProxy applies setting to the connections that open from now on and
// keeps it for the next launch: the password in the Keychain, the rest in
// the preferences.
func (a *app) useProxy(setting proxy.Setting) error {
	if setting == proxy.Current() {
		return nil
	}
	if setting.Password != "" && a.keychain == nil {
		return errProxyKeychain
	}
	if a.keychain != nil {
		var err error
		if setting.Password != "" {
			err = a.keychain.Set(proxyKey, []byte(setting.Password))
		} else {
			err = a.keychain.Delete(proxyKey)
		}
		if err != nil {
			return errProxySave
		}
	}
	if preferences.Set(proxyKey, setting) != nil {
		return errProxySave
	}
	return proxy.Set(setting)
}

func (a *app) proxySetting() {
	// custom holds the custom proxy last used, if any. The address shows it
	// without its password, and going back to Custom restores it with one.
	custom := proxy.Current()
	selected := ui.NewSignal(slices.Index(proxyModes, custom.Mode))
	address, notice := ui.NewSignal(custom.URL), ui.NewSignal("")
	report := func(err error) {
		if err == nil {
			notice.Set("")
		} else {
			notice.Set(a.explain(err))
		}
	}
	commit := func() {
		if address.Peek() == "" {
			report(nil)
			return
		}
		setting, err := proxy.Parse(proxy.ModeCustom, address.Peek())
		if err != nil {
			report(err)
			return
		}
		if setting.Password == "" && setting.URL == custom.URL {
			setting.Password = custom.Password
		}
		if err = a.useProxy(setting); err == nil {
			custom = setting
			address.Set(setting.URL)
		}
		report(err)
	}
	ui.Row().Style(row, s.Height(62)).Children(func() {
		ui.Row().Style(settingLabel, row, s.Gap(6)).Children(func() {
			ui.Text(a.label("proxy")).Style(s.MinWidth(0))
			a.hint("infoProxy")
		})
		ui.Column().Style(grow, s.Basis(0)).Children(func() {
			slidingPicker(selected, a.label("proxy"), a.label("system"), a.label("proxyDirect"), a.label("proxyCustom"))
		})
	})
	ui.Show(func() bool { return proxyModes[selected.Get()] == proxy.ModeCustom }, func() {
		focus := proxy.Current().Mode != proxy.ModeCustom
		ui.Column().Style(s.Padding(0, 0, 14, 102), s.Gap(6)).Children(func() {
			field := ui.TextInput(address).Placeholder("http://127.0.0.1:7890").OnSubmit(commit).OnFocusLeave(commit)
			if focus {
				field.AutoFocus()
			}
			connectionError(notice)
		})
	})
	ui.Watch(selected.Get, func(i, _ int) {
		if mode := proxyModes[i]; mode == proxy.ModeCustom {
			commit()
		} else {
			report(a.useProxy(proxy.Setting{Mode: mode}))
		}
	})
}
