package app

import (
	"errors"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
)

func TestVersionReport(t *testing.T) {
	meta := &debug.BuildInfo{
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "0123456789abcdef"},
			{Key: "vcs.modified", Value: "true"},
			{Key: "-ldflags", Value: "private-build-path"},
		},
		Deps: []*debug.Module{{Path: "github.com/egoist/mygo", Version: "v1.2.3"}},
	}
	b := describeBuild("0.1.0-rc.1", meta)
	if b.label() != "v0.1.0-rc.1 · 01234567-dirty" {
		t.Fatal(b.label())
	}
	report := b.report()
	for _, want := range []string{b.label(), b.system, "MyGo v1.2.3", "rclone " + engine.Version, "Go "} {
		if !strings.Contains(report, want) {
			t.Fatalf("missing %q in %q", want, report)
		}
	}
	if strings.Contains(report, "private-build-path") {
		t.Fatal("unexpected build settings in clipboard")
	}
	if describeBuild("0.1.0", nil).label() != "v0.1.0" || describeBuild("dev", nil).label() != "dev" {
		t.Fatal("missing version without VCS metadata")
	}
}

func TestCopyVersion(t *testing.T) {
	a := preview()
	a.dialog.Set("settings")
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	info := currentBuild()
	for _, tag := range languages {
		a.chooseLanguage(tag)
		tt.Advance(300 * time.Millisecond)
		if !tt.HasExactText(info.label()) || !tt.HasExactText(info.system) {
			t.Fatal(tt.Texts())
		}
		if err := tt.Click(a.tr("copyVersion")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.Clipboard() != info.report() || !tt.HasExactText(a.tr("copied")) {
			t.Fatal(tag, tt.Texts())
		}
		tt.Advance(2100 * time.Millisecond)
		if !tt.HasExactText(a.tr("copyVersion")) {
			t.Fatal(tag, "missing copy label")
		}
	}
	tt.FailClipboard(errors.New("denied"))
	if err := tt.Click(a.tr("copyVersion")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasExactText(a.tr("copyFailed")) {
		t.Fatal(tt.Texts())
	}
}
