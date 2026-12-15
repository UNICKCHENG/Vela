package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

// A folder that left items out says how many on its row, and its details
// list them.
func TestSkippedItemsShown(t *testing.T) {
	paths := []string{"README.md", "Readme.md", "node_modules/.bin/tool", "photos/link to album"}
	for _, c := range []struct {
		lang string
		dark bool
	}{{"en", false}, {"en", true}, {"ja", false}, {"ko", true}, {"zh-Hans", false}, {"zh-Hant", true}} {
		dark := c.dark
		a := preview()
		a.chooseLanguage(c.lang)
		tasks := a.tasks.Peek()
		tasks[1].Updated = time.Date(2026, 12, 14, 9, 30, 0, 0, time.Local).Unix()
		tasks[1].Skipped = &syncer.Skips{Paths: paths}
		tt := ui.NewTester(a.view, 930, 620)
		tt.SetDark(dark)
		tt.Advance(350 * time.Millisecond)
		mode := c.lang + "-" + map[bool]string{false: "light", true: "dark"}[dark]
		if !tt.HasExactText(a.msg("skippedCount", map[string]any{"count": len(paths)})) || !tt.HasExactText(a.timestamp(time.Unix(tasks[1].Updated, 0))) {
			t.Fatal("missing count or time", tt.Texts())
		}
		capture(t, "skipped-overview-"+mode, tt.Image)
		a.dialog.Set("detail:" + tasks[1].ID)
		tt.Advance(350 * time.Millisecond)
		for _, p := range paths {
			if !tt.HasExactText(p) {
				t.Fatal("missing", p, tt.Texts())
			}
		}
		if !tt.HasExactText(a.tr("skippedHint")) {
			t.Fatal(tt.Texts())
		}
		if bounds, ok := tt.Find(a.tr("runNow")); !ok || bounds.Y+bounds.H > 620 {
			t.Fatal("buttons out of view", bounds)
		}
		capture(t, "skipped-detail-"+mode, tt.Image)
		tt.Close()
	}
}
