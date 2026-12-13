package app

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

const custom = "custom"

var frequencies = []string{"自动", "每 15 分钟", "每小时", custom, "手动", "仅执行一次"}

func (a *app) frequencyField(freq *ui.Signal[string]) {
	choice := ui.NewSignal(freq.Peek())
	minutes := ui.NewSignal("")
	if n := syncer.CustomMinutes(freq.Peek()); n != 0 {
		choice.Set(custom)
		minutes.Set(strconv.Itoa(n))
	} else if freq.Peek() == "" {
		choice.Set(custom)
	}
	ui.Watch(func() string {
		if choice.Get() != custom {
			return choice.Get()
		}
		raw := strings.TrimSpace(minutes.Get())
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return ""
		}
		v := strconv.FormatUint(n, 10) + "m"
		if syncer.CustomMinutes(v) == 0 {
			return ""
		}
		return v
	}, func(v, _ string) { freq.Set(v) })
	field(a.tr("frequency"), func() {
		ui.SelectNamed(choice, frequencies, func(v string) string {
			switch v {
			case "自动":
				return a.tr("autoInterval")
			case custom:
				return a.tr("customInterval")
			}
			return a.message(v)
		}).Style(grow, s.Basis(0))
		ui.Show(func() bool { return choice.Get() == custom }, func() {
			ui.TextInput(minutes).Placeholder("5").AutoFocus().Label(a.tr("minutes")).Style(s.Width(74), s.NoShrink(true))
			ui.Text(a.tr("minutes")).Style(muted, s.NoShrink(true))
		})
	})
	ui.Show(func() bool { return choice.Get() == custom && freq.Get() == "" && minutes.Get() != "" }, func() {
		ui.Text(a.tr("invalidMinutes")).Style(s.FontSize(12), s.TextColor(orange))
	})
}
