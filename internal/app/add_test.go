package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

func TestCustomScheduleField(t *testing.T) {
	a := preview()
	freq := ui.NewSignal(syncer.Manual)
	tt := ui.NewTester(func() { a.frequencyField(freq) }, 500, 320)
	defer tt.Close()
	for _, label := range []string{"手动", "自定义"} {
		if e := tt.Click(label); e != nil {
			t.Fatal(e, tt.Texts())
		}
		tt.Advance(250 * time.Millisecond)
	}
	if freq.Peek() != "" {
		t.Fatal("blank interval accepted", freq.Peek())
	}
	tt.Type("0")
	if freq.Peek() != "" {
		t.Fatal("zero interval accepted")
	}
	tt.Type("17")
	if freq.Peek() != "17m" {
		t.Fatal(freq.Peek(), tt.Texts())
	}
	for _, label := range []string{"自定义", "每小时"} {
		if e := tt.Click(label); e != nil {
			t.Fatal(e, tt.Texts())
		}
		tt.Advance(250 * time.Millisecond)
	}
	if freq.Peek() != "60m" {
		t.Fatal(freq.Peek())
	}
}

// The details name a saved schedule as the field offers it.
func TestScheduleNames(t *testing.T) {
	a := newApp(nil)
	a.chooseLanguage("en")
	for code, want := range map[string]string{syncer.Auto: "Automatic (every 5 minutes)", "15m": "Every 15 minutes", "60m": "Hourly", "17m": "17 min", syncer.Manual: "Manual", syncer.Once: "Once"} {
		if got := a.schedule(code); got != want {
			t.Errorf("%s: %q, want %q", code, got, want)
		}
	}
}

// The main card answers whether the files are safe: the last sync that
// finished cleanly and the folders the Review filter would show.
func TestSafetySummary(t *testing.T) {
	a := preview()
	tt := ui.NewTester(a.view, 1100, 660)
	defer tt.Close()
	if !tt.HasExactText(a.tr("notYet")) || !tt.HasExactText(a.msg("folderTotal", map[string]any{"count": 0})) {
		t.Fatal(tt.Texts())
	}
	tasks := slices.Clone(a.tasks.Peek())
	last := time.Date(2026, 12, 9, 14, 32, 0, 0, time.Local)
	tasks[1].Updated = last.Unix()
	tasks[2].Updated = last.Add(-time.Hour).Unix()
	tasks[2].State = "error"
	tasks[3].Locked = true
	a.tasks.Set(tasks)
	tt.Advance(100 * time.Millisecond)
	if !tt.HasExactText(a.timestamp(last)) || !tt.HasExactText(a.msg("folderTotal", map[string]any{"count": 2})) {
		t.Fatal(tt.Texts())
	}
}

// A folder's status only reports: clicking it starts, pauses or opens
// nothing, which the buttons beside it do.
func TestFolderStatusIsNotAButton(t *testing.T) {
	a := preview()
	tasks := slices.Clone(a.tasks.Peek())
	tasks[2].State = "error"
	a.tasks.Set(tasks)
	tt := ui.NewTester(a.view, 1100, 660)
	defer tt.Close()
	if e := tt.Click(a.tr("failed")); e != nil {
		t.Fatal(e)
	}
	tt.Advance(100 * time.Millisecond)
	if a.dialog.Peek() != "" {
		t.Fatal("status opened", a.dialog.Peek())
	}
	if e := tt.Click(a.tr("detailsHint")); e != nil || a.dialog.Peek() != "detail:"+tasks[2].ID {
		t.Fatal(e, a.dialog.Peek())
	}
}

func TestActivityPreview(t *testing.T) {
	if os.Getenv("VELA_PREVIEW") == "" {
		t.Skip("set VELA_PREVIEW for snapshots")
	}
	// The localized overviews double as README screenshots. Use only sample paths.
	names := map[string][4]string{
		"en":      {"Design", "Photos", "Research", "Archives"},
		"zh-Hans": {"设计项目", "旅行照片", "研究资料", "项目归档"},
		"zh-Hant": {"設計專案", "旅遊照片", "研究資料", "專案封存"},
		"ja":      {"デザイン", "旅行の写真", "研究資料", "アーカイブ"},
		"ko":      {"디자인", "여행 사진", "연구 자료", "보관함"},
	}
	synced := time.Now().Add(-12 * time.Minute).Unix()
	for _, tag := range languages {
		a := preview()
		a.chooseLanguage(tag)
		tasks := a.tasks.Peek()
		for i, name := range names[tag] {
			tasks[i].Name = name
			tasks[i].Local = "~/Documents/" + name
			tasks[i].Remote = name
		}
		tasks[1].Updated = synced
		tasks[1].Direction = "up"
		tasks[2].Direction = "down"
		tasks[3].Remote = "vela-demo/" + tasks[3].Name
		tasks[3].Direction = "up"
		tt := ui.NewTester(a.view, 1100, 640)
		tt.SetDark(true)
		tt.Advance(350 * time.Millisecond)
		capture(t, "vela-"+tag, tt.Image)
		tt.Close()
	}
}

// A Vela-encrypted cloud folder opens the same Add Sync form in its
// restore shape: it starts from the cloud and asks for the folder password.
func TestAddFollowsEncryptedCloud(t *testing.T) {
	const secret = "folder secret 2026"
	t.Setenv("TMPDIR", t.TempDir())
	service, root, err := syncer.NewLocalTest()
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	a := newApp(service)
	a.testRoot = root
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	waitFor := func(label string) {
		t.Helper()
		for deadline := time.Now().Add(15 * time.Second); !tt.HasExactText(label); {
			if time.Now().After(deadline) {
				t.Fatalf("missing %q in %q", label, tt.Texts())
			}
			time.Sleep(20 * time.Millisecond)
			tt.Advance(300 * time.Millisecond)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Advance(250 * time.Millisecond)
	}
	typeInto := func(placeholder, text string) {
		t.Helper()
		if err := tt.Focus(placeholder); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Type(text)
	}
	waitFor("添加同步")
	click("添加同步")
	waitFor(a.tr("emptyCloud"))
	click(a.tr("enableCrypt"))
	typeInto(a.tr("minimum"), secret)
	typeInto(a.tr("repeatHint"), secret)
	click("检查变更")
	waitFor("确认同步")
	click("确认同步")
	waitFor("同步已完成")
	click("同步详情")
	click("移除同步")
	click("移除")
	waitFor("尚未添加同步文件夹")

	click("添加同步")
	waitFor(a.tr("decrypt"))
	if !tt.HasExactText(a.tr("original")) || !tt.HasExactText("仅下载") || tt.HasExactText(a.tr("enableCrypt")) {
		t.Fatal("encrypted folder did not open the restore shape", tt.Texts())
	}
	click("Local")
	click("Restore")
	typeInto(a.tr("detected"), secret)
	tt.Advance(250 * time.Millisecond)
	capture(t, "add-encrypted-cloud", tt.Image)
	click("检查变更")
	waitFor("确认同步")
	click("确认同步")
	waitFor("同步已完成")
	got := service.Statuses()
	if len(got) != 1 || !got[0].FromCloud || got[0].Crypt != "full" || got[0].Direction != "both" {
		t.Fatal("restored task", got)
	}
	if b, err := os.ReadFile(filepath.Join(root, "Restore", "Hello.txt")); err != nil || len(b) == 0 {
		t.Fatal("missing decrypted file", err)
	}
}
