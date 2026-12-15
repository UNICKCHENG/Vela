package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/l10n"
)

func TestCatalogCoverage(t *testing.T) {
	var source map[string]string
	for _, tag := range languages {
		data, err := translations.ReadFile("locales/" + tag + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var entries map[string]string
		if err = json.Unmarshal(data, &entries); err != nil {
			t.Fatal(err)
		}
		if source == nil {
			source = entries
		}
		if len(entries) != len(source) {
			t.Fatalf("%s: %d entries vs %d", tag, len(entries), len(source))
		}
		for key := range source {
			if _, lang, ok := catalog.Message(tag, key); !ok || lang != tag || entries[key] == "" {
				t.Errorf("%s missing %s", tag, key)
			}
		}
	}
}

// Every message the engine and syncer can report reads in each language,
// with its count where it has one.
func TestMessagesTranslated(t *testing.T) {
	keys := l10n.Keys()
	if !slices.Contains(keys, engine.ErrMissing.Key) || !slices.Contains(keys, "verifiedChanges") {
		t.Fatal("messages not registered", keys)
	}
	for _, key := range keys {
		for _, tag := range languages {
			if _, lang, ok := catalog.Message(tag, key); !ok || lang != tag {
				t.Errorf("%s has no %s", tag, key)
			}
		}
	}
	a := newApp(nil)
	a.chooseLanguage("en")
	for n, want := range map[int]string{0: "Verified 0 changes", 1: "Verified 1 change", 2: "Verified 2 changes"} {
		if got := a.say(l10n.Message{Key: "verifiedChanges", N: n}); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
	if got := a.explain(errors.New("open /Users/me/x: no space left on device")); got != a.say(l10n.Failed) {
		t.Errorf("an unknown error read as %q", got)
	}
}

func TestLanguageSettings(t *testing.T) {
	a := preview()
	a.dialog.Set("settings")
	a.filter.Set(1)
	a.testRoot = "/tmp/Vela-Test"
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	for _, tag := range []string{"ko", "ja", "zh-Hant", "zh-Hans", "en"} {
		i := slices.Index(languages, tag)
		if err := tt.Click(languageNames[i]); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(300 * time.Millisecond)
		if tag == "ko" {
			capture(t, "settings-ko", tt.Image)
		}
		if a.lang.Peek() != tag || a.dialog.Peek() != "settings" || !tt.HasExactText(a.tr("appearance")) || a.filter.Peek() != 1 {
			t.Fatal(a.lang.Peek(), tt.Texts())
		}
	}
	capture(t, "settings-en", tt.Image)
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	tt.Advance(400 * time.Millisecond)
	capture(t, "settings-dark", tt.Image)
	tt.SetDark(false)
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("Syncing 1 folder") {
		t.Fatal(tt.Texts())
	}
	capture(t, "home-en", tt.Image)
}

func TestSetupPanel(t *testing.T) {
	a := newApp(nil)
	a.chooseLanguage("en")
	failure := ui.NewSignal(l10n.Message{})
	loaded := ui.NewSignal(false)
	tt := ui.NewTester(func() { a.setupPanel(failure, loaded, func() { failure.Set(l10n.Message{}) }) }, 930, 620)
	defer tt.Close()
	if !tt.HasExactText("Preparing sync folders") || tt.HasText(a.tr("selectLanguage")) {
		t.Fatal(tt.Texts())
	}
	capture(t, "first-run", tt.Image)
	failure.Set(l10n.Message{Key: "corruptState"})
	tt.Advance(time.Millisecond)
	if !tt.HasText("sync records") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("Preparing sync folders") {
		t.Fatal(tt.Texts())
	}
}

// The first window opens straight into Vela in the language chosen at launch.
func TestStartupOpensOverview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TMPDIR", home)
	ctx, cancel := context.WithCancel(context.Background())
	a := newApp(nil)
	a.chooseLanguage("en")
	tt := ui.NewTester(func() { a.startup(ctx, home, true) }, 930, 620)
	defer func() {
		cancel()
		a.jobs.Wait()
		tt.Close()
		if a.core != nil {
			a.core.Close()
		}
	}()
	deadline := time.Now().Add(8 * time.Second)
	for !tt.HasExactText("Overview") {
		if time.Now().After(deadline) {
			t.Fatalf("missing Overview in %q", tt.Texts())
		}
		time.Sleep(15 * time.Millisecond)
		tt.Advance(100 * time.Millisecond)
	}
	if a.core == nil || a.testRoot == "" {
		t.Fatal("engine not ready")
	}
}

func TestTranslatedForms(t *testing.T) {
	for _, lang := range languages {
		a := preview()
		a.chooseLanguage(lang)
		a.dialog.Set("add")
		tt := ui.NewTester(a.view, 930, 620)
		if !tt.HasExactText(a.tr("autoInterval")) {
			t.Error(tt.Texts())
		}
		capture(t, "form-"+lang, tt.Image)
		tt.Close()
	}
}

func TestLocalizedOverview(t *testing.T) {
	at := time.Date(2026, 12, 28, 23, 59, 0, 0, time.Local)
	for _, tag := range languages {
		t.Run(tag, func(t *testing.T) {
			a := preview()
			a.chooseLanguage(tag)
			a.testRoot = "/tmp/Vela-Test"
			for i := range a.tasks.Peek() {
				a.tasks.Peek()[i].Updated = at.Unix()
			}
			if a.explain(engine.ErrMissing) != a.tr("missingRemote") {
				t.Fatal("translation of engine errors")
			}
			if changes := a.say(l10n.Message{Key: "verifiedChanges", N: 12345}); !strings.Contains(changes, "12,345") || a.size(1500000) != "1.5 MB" {
				t.Fatal("number formatting", changes, a.size(1500000))
			}
			tt := ui.NewTester(a.view, 930, 620)
			defer tt.Close()
			capture(t, "overview-"+tag, tt.Image)
			if _, ok := tt.Find(a.timestamp(at)); !ok {
				t.Fatal("missing timestamp", a.timestamp(at))
			}

			a.region = i18n.Region{Locale: "en-GB", HourCycle: 24, FirstWeekday: time.Monday}
			if !strings.Contains(a.timestamp(at), "23:59") || i18n.FirstWeekday(a.formatLocale()) != time.Monday {
				t.Fatal("region overrides ignored", a.timestamp(at), a.formatLocale())
			}
		})
	}
}
