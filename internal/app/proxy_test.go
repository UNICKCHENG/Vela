package app

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"vela/internal/proxy"
)

// The proxy row applies a choice to the connections that open next and
// keeps it for the next launch, with the password only in the Keychain.
func TestProxySettings(t *testing.T) {
	dir := t.TempDir()
	mygo.App.SetPath(mygo.PathUserData, dir)
	defer mygo.App.SetPath(mygo.PathUserData, "")
	t.Cleanup(func() { _ = proxy.Set(proxy.Setting{}) })
	keys := &memoryKeychain{}
	// launch starts Vela again with the saved preferences and keys.
	launch := func(keys *memoryKeychain) proxy.Setting {
		_ = proxy.Set(proxy.Setting{})
		a := newApp(nil)
		if keys != nil {
			a.keychain = keys
		}
		a.loadProxy()
		return proxy.Current()
	}
	if got := launch(keys); got != (proxy.Setting{Mode: proxy.ModeSystem}) {
		t.Fatalf("first launch: %+v", got)
	}
	drive, _ := url.Parse("https://www.googleapis.com/drive/v3/files")
	saved := func() string {
		data, _ := os.ReadFile(filepath.Join(dir, "preferences.json"))
		return string(data)
	}

	for _, lang := range []string{"en", "zh-Hans"} {
		_ = proxy.Set(proxy.Setting{})
		a := preview()
		a.keychain = keys
		a.chooseLanguage(lang)
		a.dialog.Set("settings")
		tt := ui.NewTester(a.view, 930, 620)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Advance(300 * time.Millisecond)
		}
		enter := func(text string) {
			t.Helper()
			tt.Type(text)
			tt.Key(0, ui.KeyEnter)
			tt.Advance(300 * time.Millisecond)
		}
		click(a.tr("proxyCustom"))
		enter("alice:pw@127.0.0.1")
		if !tt.HasExactText(a.tr("badProxy")) || proxy.Current().Mode != proxy.ModeSystem {
			t.Fatalf("%s: an address without a port: %+v %q", lang, proxy.Current(), tt.Texts())
		}
		capture(t, "settings-proxy-error-"+lang, tt.Image)
		enter(":7890")
		if got := proxy.For(drive); got == nil || got.String() != "http://alice:pw@127.0.0.1:7890" || tt.HasExactText(a.tr("badProxy")) {
			t.Fatalf("%s: custom proxy %v %q", lang, got, tt.Texts())
		}
		if shown := proxyAddress(tt); shown != "http://alice@127.0.0.1:7890" {
			t.Fatalf("%s: the field shows %q", lang, shown)
		}
		capture(t, "settings-proxy-"+lang, tt.Image)
		tt.SetDark(true)
		tt.Advance(400 * time.Millisecond)
		capture(t, "settings-proxy-dark-"+lang, tt.Image)
		tt.SetDark(false)
		if pass, err := keys.Get(proxyKey); err != nil || string(pass) != "pw" {
			t.Fatalf("%s: Keychain holds %q, %v", lang, pass, err)
		}
		if prefs := saved(); !strings.Contains(prefs, "http://alice@127.0.0.1:7890") || strings.Contains(prefs, "pw") {
			t.Fatalf("%s: preferences %s", lang, prefs)
		}

		// None goes direct and forgets the password. Custom brings the
		// address back with it while Settings stays open.
		click(a.tr("proxyDirect"))
		if proxy.For(drive) != nil || proxy.Current().Mode != proxy.ModeDirect {
			t.Fatalf("%s: none: %+v", lang, proxy.Current())
		}
		if _, err := keys.Get(proxyKey); !errors.Is(err, mygo.ErrSecretNotFound) {
			t.Fatalf("%s: Keychain kept the password: %v", lang, err)
		}
		if got := launch(keys); got != (proxy.Setting{Mode: proxy.ModeDirect}) {
			t.Fatalf("%s: relaunch after none: %+v", lang, got)
		}
		click(a.tr("proxyCustom"))
		if got := proxy.For(drive); got == nil || got.String() != "http://alice:pw@127.0.0.1:7890" {
			t.Fatalf("%s: custom again: %v", lang, got)
		}
		if got := launch(keys); got != (proxy.Setting{Mode: proxy.ModeCustom, URL: "http://alice@127.0.0.1:7890", Password: "pw"}) {
			t.Fatalf("%s: relaunch: %+v", lang, got)
		}
		// The Appearance row has a System choice too: pick the proxy's, left of None.
		none, _ := tt.Find(a.tr("proxyDirect"))
		other, _ := tt.Find(a.tr("proxyCustom"))
		tt.ClickAt(ui.Point{X: 2*(none.X+none.W/2) - (other.X + other.W/2), Y: none.Y + none.H/2})
		tt.Advance(300 * time.Millisecond)
		tt.Close()
		if got := launch(keys); got != (proxy.Setting{Mode: proxy.ModeSystem}) {
			t.Fatalf("%s: relaunch after system: %+v", lang, got)
		}
	}

	// Without a Keychain, a password is refused rather than written to a file.
	a := preview()
	a.chooseLanguage("en")
	a.dialog.Set("settings")
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	if err := tt.Click(a.tr("proxyCustom")); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Type("socks5://bob:pw@127.0.0.1:1080")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	if !tt.HasExactText(a.tr("proxyKeychain")) || proxy.Current().Mode != proxy.ModeSystem || strings.Contains(saved(), "bob") {
		t.Fatalf("password without a Keychain: %+v %q", proxy.Current(), tt.Texts())
	}
	if got := launch(nil); got != (proxy.Setting{Mode: proxy.ModeSystem}) {
		t.Fatalf("relaunch: %+v", got)
	}
}

// proxyAddress returns the text in the proxy address field.
func proxyAddress(tt *ui.Tester) string {
	for _, info := range tt.AccessAll() {
		if info.Placeholder == "http://127.0.0.1:7890" {
			return info.Value
		}
	}
	return ""
}
