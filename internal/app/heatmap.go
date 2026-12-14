package app

import (
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

type weekGrid struct {
	Start  time.Time
	Today  int
	Counts [syncer.ActivityWeeks * 7]int
}

func activityGrid(tasks []syncer.Status, today time.Time, first time.Weekday) weekGrid {
	i := (int(today.Weekday())+7-int(first))%7 + 7*(syncer.ActivityWeeks-1)
	grid := weekGrid{Start: today.AddDate(0, 0, -i), Today: i}
	for d := 0; d <= i; d++ {
		key := grid.Start.AddDate(0, 0, d).Format(time.DateOnly)
		for i := range tasks {
			if a := tasks[i].Activity; a != nil {
				grid.Counts[d] += a.Days[key]
			}
		}
	}
	return grid
}

var heatColors = []s.Color{
	s.LightDark(s.Hex("#dbe6f5"), s.Hex("#2e4058")),
	s.LightDark(s.Hex("#aacfff"), s.Hex("#325c90")),
	s.LightDark(s.Hex("#72b1ff"), s.Hex("#397fcc")),
	s.LightDark(s.Hex("#358ef7"), s.Hex("#4a9bfa")),
	s.LightDark(s.Hex("#1161cc"), s.Hex("#94caff")),
}

func heatLevel(n int) int {
	switch {
	case n == 0:
		return 0
	case n < 5:
		return 1
	case n < 20:
		return 2
	case n < 100:
		return 3
	default:
		return 4
	}
}

func (a *app) heatmap(tasks *ui.Memo[[]syncer.Status]) {
	c := ui.Current()
	today := func() time.Time {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	}
	day := ui.NewSignal(today())
	var cancel func()
	var schedule func()
	schedule = func() {
		cancel = c.After(time.Until(day.Peek().AddDate(0, 0, 1)), func() {
			day.Set(today())
			schedule()
		})
	}
	schedule()
	ui.OnCleanup(func() { cancel() })
	ui.Column().Style(s.NoShrink(true), s.Gap(8), s.Width(syncer.ActivityWeeks*14-3)).Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text(a.msg("heatTitle", map[string]any{"weeks": syncer.ActivityWeeks})).Style(muted)
			ui.Spacer()
			ui.Text(a.tr("less")).Style(muted, s.FontSize(10))
			for _, color := range heatColors {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(color))
			}
			ui.Text(a.tr("more")).Style(muted, s.FontSize(10))
		})
		locale := a.formatLocale()
		first := i18n.FirstWeekday(locale)
		dates := i18n.NewDateFormatter(locale, i18n.DateOptions{Skeleton: "yMMMd"})
		ui.DynamicOn(func() weekGrid { return activityGrid(tasks.Get(), day.Get(), first) }, func(grid weekGrid) {
			ui.Row().Style(s.Gap(3)).Children(func() {
				for w := range syncer.ActivityWeeks {
					ui.Column().Style(s.Gap(3)).Children(func() {
						for d := range 7 {
							idx := 7*w + d
							if idx > grid.Today {
								break
							}
							count := grid.Counts[idx]
							date := dates.Format(grid.Start.AddDate(0, 0, idx))
							tip := a.msg("heatDay", map[string]any{"date": date, "count": count})
							cell := ui.Box().Style(s.Width(11), s.Height(11), s.Radius(3), s.Background(heatColors[heatLevel(count)]), s.Hover(s.BorderColor(blue), s.BorderWidth(1))).Label(tip).Tooltip(tip)
							if idx == grid.Today {
								cell.Style(s.BorderWidth(1), s.BorderColor(blue))
							}
						}
					})
				}
			})
		})
	})
}
