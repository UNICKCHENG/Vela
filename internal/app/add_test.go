package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

func TestCustomScheduleField(t *testing.T) {
	a := preview()
	freq := ui.NewSignal("手动")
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
	if freq.Peek() != "每小时" {
		t.Fatal(freq.Peek())
	}
}

func TestHeatmapAndCloudFilter(t *testing.T) {
	today := time.Date(2026, 12, 9, 0, 0, 0, 0, time.Local)
	a := preview()
	tasks := a.tasks.Peek()
	for _, i := range []int{0, 1} {
		tasks[i].Activity = &syncer.Activity{Days: map[string]int{"2026-12-09": i + 1, "2026-12-07": 10}}
	}
	grid := activityGrid(tasks, today, time.Monday)
	if grid.Start.Weekday() != time.Monday || grid.Counts[grid.Today] != 3 || grid.Counts[grid.Today-2] != 20 {
		t.Fatal(grid)
	}
	if one := activityGrid(tasks[:1], today, time.Monday); one.Counts[one.Today] != 1 {
		t.Fatal("cloud filter")
	}
}

func TestHeatmapHover(t *testing.T) {
	a := preview()
	day := time.Now().AddDate(0, 0, -1)
	a.tasks.Peek()[0].Activity = &syncer.Activity{Days: map[string]int{day.Format(time.DateOnly): 17}}
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	tip := a.msg("heatDay", map[string]any{"date": i18n.FormatDate(a.formatLocale(), day, i18n.DateOptions{Skeleton: "yMMMd"}), "count": 17})
	cell, ok := tt.Find(tip)
	if !ok {
		t.Fatal("missing activity cell", tip)
	}
	tt.MoveTo(cell.Center())
	if after, ok := tt.Find(tip); !ok || cell != after {
		t.Fatal("cell moved on hover", cell, after)
	}
	tt.Advance(time.Second)
	if popup, ok := tt.Find(tip); !ok || popup.W <= cell.W {
		t.Fatal("missing activity tooltip", tip)
	}
	capture(t, "activity-hover", tt.Image())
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
	today := time.Now()
	activity := &syncer.Activity{Days: map[string]int{}}
	counts := []int{0, 1, 3, 8, 0, 0, 0, 20, 4, 13, 30, 0, 106, 0, 1, 0, 0, 6, 24, 9, 0, 0, 40, 0, 1, 6, 0, 45, 2, 104, 0}
	for i := range syncer.ActivityWeeks * 7 {
		if n := counts[i%len(counts)]; n > 0 {
			activity.Days[today.AddDate(0, 0, -i).Format(time.DateOnly)] = n
		}
	}
	for _, tag := range languages {
		a := preview()
		a.chooseLanguage(tag)
		tasks := a.tasks.Peek()
		for i, name := range names[tag] {
			tasks[i].Name = name
			tasks[i].Local = "~/Documents/" + name
			tasks[i].Remote = name
		}
		tasks[0].Activity = activity
		tasks[1].Direction = "up"
		tasks[2].Direction = "down"
		tasks[3].Remote = "vela-demo/" + tasks[3].Name
		tasks[3].Direction = "up"
		tt := ui.NewTester(a.view, 1100, 640)
		tt.SetDark(true)
		tt.Advance(350 * time.Millisecond)
		capture(t, "vela-"+tag, tt.Image())
		tt.Close()
	}
}
