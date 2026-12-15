package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/l10n"
	"vela/internal/syncer"
)

func preview() *app {
	a := newApp(nil)
	a.clouds.Set([]syncer.Cloud{{Name: "Google Drive", Type: "drive"}, {Name: "OneDrive", Type: "onedrive"}, {Name: "Dropbox", Type: "dropbox"}, {Name: "Amazon S3", Type: "s3"}})
	var items []syncer.Status
	for i, name := range []string{"设计项目", "照片图库", "工作文档", "代码仓库"} {
		items = append(items, syncer.Status{Spec: syncer.Spec{Name: name, Cloud: a.clouds.Peek()[i].Name, Local: "~/Documents/" + name, Remote: name, Direction: "both"}, ID: name, State: []string{"run", "ok", "ok", "pause"}[i], Done: 68 << 20, Total: 100 << 20})
	}
	// 32 MiB to go at 2.4 MB/s.
	items[0].Rate, items[0].Left = 2_400_000, 14*time.Second
	a.tasks.Set(items)
	return a
}

func TestNative(t *testing.T) {
	a := preview()
	tt := ui.NewTester(a.view, 1100, 660)
	defer tt.Close()
	if !tt.HasText("设计项目") {
		t.Fatal(tt.Texts())
	}
	if e := tt.Click("添加同步"); e != nil {
		t.Fatal(e)
	}
	if !tt.HasText("本地文件夹") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if e := tt.Click("收起侧边栏"); e != nil {
		t.Fatal(e)
	}
	if tt.HasText("云存储") {
		t.Fatal("sidebar visible")
	}
}

func capture(t *testing.T, name string, render func() *image.RGBA) {
	t.Helper()
	dir := os.Getenv("VELA_PREVIEW")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, render()); err != nil {
		t.Fatal(err)
	}
}

func TestRender(t *testing.T) {
	if os.Getenv("VELA_PREVIEW") == "" {
		t.Skip("set VELA_PREVIEW for snapshots")
	}
	for _, kind := range []string{"", "add"} {
		a := preview()
		a.dialog.Set(kind)
		capture(t, "native"+kind, func() *image.RGBA { return ui.Render(a.view, 1100, 660, 1) })
	}
}

func TestLocalTestUI(t *testing.T) {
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
		deadline := time.Now().Add(15 * time.Second)
		for !tt.HasExactText(label) {
			if time.Now().After(deadline) {
				t.Fatalf("missing %q in %q", label, tt.Texts())
			}
			time.Sleep(20 * time.Millisecond)
			tt.Advance(300 * time.Millisecond)
		}
	}
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatal(e, tt.Texts())
		}
	}
	waitFor("打开测试文件夹")
	waitFor("添加同步")
	waitFor("TestCloud")
	// Temporarily hide only the isolated config, then retry without reopening the form.
	config := filepath.Join(root, ".rclone.conf")
	if err := os.Rename(config, config+".offline"); err != nil {
		t.Fatal(err)
	}
	click("添加同步")
	waitFor("重试")
	if err := os.Rename(config+".offline", config); err != nil {
		t.Fatal(err)
	}
	click("重试")
	// An empty cloud folder offers encryption, and has nothing to download.
	waitFor("云端加密")
	waitFor(a.tr("emptyCloud"))
	if !tt.HasExactText("仅上传") || len(service.Statuses()) != 0 {
		t.Fatal(tt.Texts())
	}
	click("仅下载")
	waitFor(a.tr("noCloudFiles"))
	click("双向同步")
	waitFor(a.tr("emptyCloud"))
	capture(t, "local-form", tt.Image)
	click("启用云端加密")
	tt.Advance(300 * time.Millisecond)
	capture(t, "local-encryption", tt.Image)
	click("启用云端加密")
	// A first sync with nothing to replace or remove starts right away.
	click("检查变更")
	waitFor("同步已完成")
	if b, e := os.ReadFile(filepath.Join(root, "Cloud", "Demo", "Hello.txt")); e != nil || len(b) == 0 {
		t.Fatal("missing synced file", e)
	}
	click("搜索文件")
	tt.Type("hello")
	waitFor("Hello.txt")
	waitFor("Local  ·  TestCloud")
	capture(t, "search", tt.Image)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	click("同步详情")
	click("编辑同步")
	waitFor("保存")
	waitFor("仅下载")
	waitFor("仅上传")
	tt.Advance(300 * time.Millisecond)
	capture(t, "edit-sync", tt.Image)
	click("仅上传")
	click("检查变更")
	waitFor("确认同步")
	click("取消")
	waitFor("检查变更")
	if service.Statuses()[0].Direction != "both" {
		t.Fatal("preview changed the task")
	}
	click("取消")
	click("同步详情")
	click("暂停")
	waitFor("1 个文件夹已暂停")
	click("继续同步")
	waitFor("同步已完成")
	click("活动记录")
	waitFor("已校验 1 项变更")
	wantHints(t, a, tt, "infoActivity")
	hover(t, a, tt, "infoActivity")
	capture(t, "activity-hint", tt.Image)
	click("同步概览")
	click("同步详情")
	click("移除同步")
	click("移除")
	waitFor("尚未添加同步文件夹")
	for _, dir := range []string{"Local", "Cloud/Demo"} {
		if _, err := os.Stat(filepath.Join(root, dir, "Hello.txt")); err != nil {
			t.Fatal(err)
		}
	}
	// The same form now finds files in the cloud and starts from there.
	click("添加同步")
	waitFor(a.tr("plain"))
	waitFor("仅下载")
	if tt.HasExactText("云端加密") {
		t.Fatal("offered encryption for a folder with files", tt.Texts())
	}
	capture(t, "add-cloud-files", tt.Image)
	click("Local")
	click("Restore")
	tt.Advance(250 * time.Millisecond)
	click("手动")
	tt.Advance(250 * time.Millisecond)
	click("自定义")
	tt.Advance(250 * time.Millisecond)
	tt.Type("17")
	waitFor("分钟")
	capture(t, "linked", tt.Image)
	click("检查变更")
	waitFor("同步已完成")
	if got := service.Statuses(); len(got) != 1 || got[0].Direction != "both" || got[0].Frequency != "17m" {
		t.Fatal("linked task", got)
	}
	if b, err := os.ReadFile(filepath.Join(root, "Restore", "Hello.txt")); err != nil || len(b) == 0 {
		t.Fatal("missing restored file", err)
	}
	click("同步详情")
	click("编辑同步")
	waitFor("自定义")
	waitFor("分钟")
}

func TestCompactRender(t *testing.T) {
	if os.Getenv("VELA_PREVIEW") == "" {
		t.Skip("set VELA_PREVIEW for snapshots")
	}
	for _, kind := range []string{"compact", "task", "prefs", "welcome", "empty", "form", "error"} {
		a := preview()
		a.testRoot = "/tmp/Vela-Test-Preview"
		tasks := a.tasks.Peek()
		tasks[0].Local = "/Users/example/Library/CloudStorage/Very-long-test-folder-name-including-subfolders/OneDrive/工作文档"
		tasks[0].Remote = "Projects/2026/秋季新品/设计源文件/最终版/请以这一版为准"
		tasks[0].Name = "秋季新品项目组设计文件和所有原始照片及归档文件夹"
		tasks[0].Frequency = "15m"
		tasks[0].Crypt = "full"
		tasks[0].State = "ok"
		tasks[0].Message = l10n.Message{Key: "changed"}
		tasks[1].State = "run"
		tasks[1].Done = 99
		tasks[1].Total = 100
		view := a.view
		switch kind {
		case "task":
			a.dialog.Set("detail:" + tasks[0].ID)
		case "prefs":
			a.dialog.Set("settings")
		case "empty":
			a.tasks.Set(nil)
		case "form":
			a.testRoot = ""
			a.dialog.Set("add")
		case "welcome", "error":
			failure := ui.NewSignal(l10n.Message{})
			if kind == "error" {
				failure.Set(l10n.Message{Key: "corruptState"})
			}
			view = func() { a.setupPanel(failure, ui.NewSignal(false), func() {}) }
		}
		capture(t, kind, func() *image.RGBA { return ui.Render(view, 930, 620, 1) })
	}
}

// A running folder shows how fast it copies under its progress, and no
// speed while no bytes move.
func TestOverviewSpeed(t *testing.T) {
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{false, true} {
			a := preview()
			a.chooseLanguage(lang)
			tt := ui.NewTester(a.view, 930, 620)
			tt.SetDark(dark)
			tt.Advance(350 * time.Millisecond)
			if !tt.HasExactText("2.4 MB/s") {
				t.Fatal(lang, tt.Texts())
			}
			capture(t, "overview-speed-"+lang+map[bool]string{false: "-light", true: "-dark"}[dark], tt.Image)
			if err := tt.Hover("2.4 MB/s"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(1500 * time.Millisecond)
			if !tt.HasExactText(a.tr("timeLeftSeconds")) {
				t.Fatal(lang, "no time left on hover", tt.Texts())
			}
			capture(t, "overview-speed-left-"+lang+map[bool]string{false: "-light", true: "-dark"}[dark], tt.Image)
			tasks := slices.Clone(a.tasks.Peek())
			tasks[0].Rate = 0
			a.tasks.Set(tasks)
			tt.Advance(350 * time.Millisecond)
			if slices.ContainsFunc(tt.Texts(), func(x string) bool { return strings.HasSuffix(x, "/s") }) {
				t.Fatal("speed shown while nothing is copied", tt.Texts())
			}
			tt.Close()
		}
	}
}

func TestProgressLabels(t *testing.T) {
	a := newApp(nil)
	if a.percent(0.999) != "99%" || a.percent(1) != "100%" {
		t.Fatal("progress")
	}
	a.chooseLanguage("en")
	for d, want := range map[time.Duration]string{
		14 * time.Second:             "Less than a minute left",
		61 * time.Second:             "About 2 minutes left",
		89 * time.Minute:             "About 89 minutes left",
		2*time.Hour + 20*time.Minute: "About 2 hours left",
		90 * time.Minute:             "About 2 hours left",
	} {
		if got := a.timeLeft(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestCompactActions(t *testing.T) {
	a := preview()
	a.testRoot = "/test"
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	for _, labels := range [][]string{{"打开测试文件夹", "搜索文件", "添加同步"}, {"这台 Mac", "设置"}} {
		var end float32
		for _, label := range labels {
			r, ok := tt.Find(label)
			if !ok || r.W <= 0 || r.X < end || r.X+r.W > 930 || r.Y+r.H > 620 {
				t.Fatalf("overlap or off-screen: %q %+v", label, r)
			}
			end = r.X + r.W
		}
	}
	if err := tt.Click("设置"); err != nil || !tt.HasExactText(engine.Version) {
		t.Fatal(err, tt.Texts())
	}
}

func TestFilterAndLiveDetails(t *testing.T) {
	a := preview()
	data := a.tasks.Peek()
	data[1].Locked = true
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	if err := tt.Click("已同步"); err != nil {
		t.Fatal(err)
	}
	if tt.HasExactText(data[1].Name) || !tt.HasExactText(data[2].Name) {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("待处理"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasExactText(data[1].Name) {
		t.Fatal(tt.Texts())
	}
	a.tasks.Set(data[:1])
	tt.Advance(time.Millisecond)
	if !tt.HasText("没有符合筛选条件的文件夹") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(data[0].Name); err != nil {
		t.Fatal(err)
	}
	if tt.HasExactText("编辑同步") || !tt.HasExactText("暂停") {
		t.Fatal(tt.Texts())
	}
	done := data[0]
	done.State = "ok"
	done.Message = l10n.Message{Key: "verified"}
	a.tasks.Set([]syncer.Status{done})
	tt.Advance(300 * time.Millisecond)
	if !tt.HasExactText("编辑同步") || !tt.HasExactText("校验完成") {
		t.Fatal(tt.Texts())
	}
}

func TestCompactLocalizedDialogs(t *testing.T) {
	for _, lang := range languages {
		a := preview()
		a.chooseLanguage(lang)
		tasks := a.tasks.Peek()
		tasks[1].Frequency = "15m"
		tasks[1].Message = l10n.Message{Key: "verified"}
		a.dialog.Set("detail:" + tasks[1].ID)
		tt := ui.NewTester(a.view, 930, 620)
		if lang == "ja" || lang == "en" {
			tt.SetDark(true)
		}
		tt.Advance(350 * time.Millisecond)
		var end float32
		for _, key := range []string{"removeSync", "pause", "editSync", "runNow"} {
			bounds, ok := tt.Find(a.tr(key))
			if !ok || bounds.X < end || bounds.X+bounds.W > 733 || bounds.Y+bounds.H > 620 {
				t.Errorf("%s %s: %v", lang, key, bounds)
			}
			end = bounds.X + bounds.W
		}
		capture(t, "detail-"+lang, tt.Image)
		tt.Close()
	}
}

// The details dialog follows the task: a sync that starts while it is open
// shows as running without Sync Now, and one that ends offers it again.
func TestDetailsFollowLiveState(t *testing.T) {
	a := preview()
	tasks := slices.Clone(a.tasks.Peek())
	tasks[2].State = "pause" // only the folder under test offers Sync Now
	a.tasks.Set(tasks)
	a.dialog.Set("detail:" + tasks[1].ID)
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	tt.Advance(350 * time.Millisecond)
	if !tt.HasExactText(a.tr("runNow")) || tt.HasExactText(a.tr("done")) {
		t.Fatal("idle details", tt.Texts())
	}
	set := func(state string, message l10n.Message) {
		next := slices.Clone(a.tasks.Peek())
		next[1].State, next[1].Message = state, message
		a.tasks.Set(next)
		tt.Advance(350 * time.Millisecond)
	}
	set("run", l10n.Message{Key: "transferring"})
	if tt.HasExactText(a.tr("runNow")) || !tt.HasExactText(a.tr("done")) || !tt.HasExactText(a.tr("transferring")) {
		t.Fatal("running details", tt.Texts())
	}
	capture(t, "detail-live", tt.Image)
	set("ok", l10n.Message{Key: "verified"})
	if !tt.HasExactText(a.tr("runNow")) || tt.HasExactText(a.tr("done")) {
		t.Fatal("finished details", tt.Texts())
	}
}

// Removing a sync is confirmed once in the danger style, with the focus on
// Cancel, so Enter keeps the sync. The preview has no engine: a removal
// reaching it would panic.
func TestRemoveConfirmationKeepsByDefault(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := preview()
		id := a.tasks.Peek()[1].ID
		a.dialog.Set("detail:" + id)
		tt := ui.NewTester(a.view, 930, 620)
		tt.SetDark(dark)
		tt.Advance(350 * time.Millisecond)
		if e := tt.Click(a.tr("removeSync")); e != nil {
			t.Fatal(e)
		}
		tt.Advance(350 * time.Millisecond)
		if a.dialog.Peek() != "remove:"+id || !tt.Focused(a.tr("cancel")) || !tt.HasExactText(a.tr("remove")) {
			t.Fatal(a.dialog.Peek(), tt.Texts())
		}
		name := "remove-confirm"
		if dark {
			name += "-dark"
		}
		capture(t, name, tt.Image)
		tt.Key(0, ui.KeyEnter)
		tt.Advance(350 * time.Millisecond)
		if a.dialog.Peek() != "" {
			t.Fatal("Enter did not cancel", a.dialog.Peek())
		}
		tt.Close()
	}
}

func TestSidebarTitleBar(t *testing.T) {
	a := preview()
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	check := func(key string, x, y float32) {
		t.Helper()
		r, ok := tt.Find(a.tr(key))
		if !ok || r.X < x || r.Center().Y < y-.5 || r.Center().Y > y+.5 {
			t.Fatalf("%s: %+v, want left >= %v and center Y %v", key, r, x, y)
		}
	}
	// macOS can report a 66 pt title bar with the buttons centered at 26 pt.
	tt.SetTitleBar(ui.TitleBar{Left: 79, Height: 66, Bottom: 33})
	check("sidebarHide", 79, 26)
	if err := tt.Click(a.tr("sidebarHide")); err != nil {
		t.Fatal(err)
	}
	check("sidebarExpand", 89, 26)
	check("search", 89, 26)
	tt.SetTitleBar(ui.TitleBar{Left: 94, Height: 44, Bottom: 29})
	check("sidebarExpand", 104, 22)
	tt.SetTitleBar(ui.TitleBar{})
	check("sidebarExpand", 30, 33)
	if r, _ := tt.Find(a.tr("sidebarExpand")); r.X > 31 {
		t.Fatalf("full screen kept the traffic light inset: %+v", r)
	}
	if err := tt.Click(a.tr("sidebarExpand")); err != nil {
		t.Fatal(err)
	}
	check("sidebarHide", 0, 27)
}

func TestWindowsCaptionButtons(t *testing.T) {
	a := preview()
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	// Windows draws minimize, maximize and close at the top right, filling the title bar.
	tt.SetTitleBar(ui.TitleBar{Right: 138, Height: 54, Bottom: 54})
	for _, collapsed := range []bool{false, true} {
		a.collapsed.Set(collapsed)
		tt.Frame()
		for _, key := range []string{"search", "add"} {
			r, ok := tt.Find(a.tr(key))
			if !ok || r.X+r.W > 930-138 {
				t.Errorf("collapsed %v: %s at %+v overlaps the window buttons", collapsed, key, r)
			}
		}
	}
}
