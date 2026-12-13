package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestCatalogCoverage(t *testing.T) {
	for _, tag := range languages {
		data, err := translations.ReadFile("locales/" + tag + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var entries map[string]string
		if err = json.Unmarshal(data, &entries); err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(messageKeys) {
			t.Fatalf("%s: %d entries vs %d", tag, len(entries), len(messageKeys))
		}
		for _, key := range messageKeys {
			if _, lang, ok := catalog.Message(tag, key); !ok || lang != tag || entries[key] == "" {
				t.Errorf("%s missing %s", tag, key)
			}
		}
	}
	a := newApp(nil)
	a.chooseLanguage("en")
	for msg, want := range map[string]string{"已校验 1 项变更": "Verified 1 change", "已校验 2 项变更": "Verified 2 changes", "每 15 分钟": "Every 15 minutes", "user/path": "user/path"} {
		if got := a.message(msg); got != want {
			t.Errorf("%s got %q, want %q", msg, got, want)
		}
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
			capture(t, "settings-ko", tt.Image())
		}
		if a.lang.Peek() != tag || a.dialog.Peek() != "settings" || !tt.HasExactText(a.tr("appearance")) || a.filter.Peek() != 1 {
			t.Fatal(a.lang.Peek(), tt.Texts())
		}
	}
	capture(t, "settings-en", tt.Image())
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.SetDark(true)
	tt.Advance(400 * time.Millisecond)
	capture(t, "settings-dark", tt.Image())
	tt.SetDark(false)
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("Syncing 1 folder") {
		t.Fatal(tt.Texts())
	}
	capture(t, "home-en", tt.Image())
}

func TestLanguageDuringSetup(t *testing.T) {
	a := newApp(nil)
	a.lang.Set("")
	failure := ui.NewSignal("")
	loaded := ui.NewSignal(false)
	tt := ui.NewTester(func() { a.setupPanel(failure, loaded, true, func() { failure.Set("") }) }, 930, 620)
	defer tt.Close()
	capture(t, "first-run", tt.Image())
	if err := tt.Click("한국어"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("동기화 폴더 준비 중") || a.lang.Peek() != "ko" {
		t.Fatal(tt.Texts())
	}
	capture(t, "first-run-ko", tt.Image())
	if err := tt.Click("English"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("Preparing sync folders") {
		t.Fatal(tt.Texts())
	}
	failure.Set("同步记录损坏，已停止启动")
	tt.Advance(time.Millisecond)
	if !tt.HasText("sync records") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText("Preparing sync folders") || a.lang.Peek() != "en" {
		t.Fatal(tt.Texts())
	}
}

func TestStartupOrder(t *testing.T) {
	for _, early := range []bool{false, true} {
		t.Run(map[bool]string{true: "languageFirst", false: "engineFirst"}[early], func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("TMPDIR", home)
			ctx, cancel := context.WithCancel(context.Background())
			a := newApp(nil)
			a.lang.Set("")

			tt := ui.NewTester(func() { a.startup(ctx, home, true) }, 930, 620)
			defer func() {
				cancel()
				a.jobs.Wait()
				tt.Close()
				if a.core != nil {
					a.core.Close()
				}
			}()
			wait := func(label string) {
				t.Helper()
				deadline := time.Now().Add(8 * time.Second)
				for !tt.HasExactText(label) {
					if time.Now().After(deadline) {
						t.Fatalf("missing %s in %q", label, tt.Texts())
					}
					time.Sleep(15 * time.Millisecond)
					tt.Advance(100 * time.Millisecond)
				}
			}
			if !early {
				wait("rclone 已就绪")
				if a.scheduled {
					t.Fatal("activity started before language was chosen")
				}
				capture(t, "ready", tt.Image())
			}
			if err := tt.Click("English"); err != nil {
				t.Fatal(err)
			}
			wait("Overview")
			if a.core == nil || a.testRoot == "" {
				t.Fatal("engine not ready")
			}
		})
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
		capture(t, "form-"+lang, tt.Image())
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
			if a.message("云端目录不存在") != a.tr("missingRemote") || a.message("my/目录") != "my/目录" {
				t.Fatal("translation of stored messages or literal paths")
			}
			if !strings.Contains(a.message("已校验 12345 项变更"), "12,345") || a.size(1500000) != "1.5 MB" {
				t.Fatal("number formatting", a.message("已校验 12345 项变更"), a.size(1500000))
			}
			tt := ui.NewTester(a.view, 930, 620)
			defer tt.Close()
			capture(t, "overview-"+tag, tt.Image())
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
