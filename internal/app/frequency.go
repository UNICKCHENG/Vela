package app

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

const custom = "custom"

// The schedules the field offers, in order, and their labels. A custom
// schedule of 15 or 60 minutes is the same as the preset.
var (
	frequencies     = []string{syncer.Auto, "15m", "60m", custom, syncer.Manual, syncer.Once}
	frequencyLabels = map[string]string{syncer.Auto: "autoInterval", "15m": "quarterHour", "60m": "hourly", custom: "customInterval", syncer.Manual: "manual", syncer.Once: "once"}
)

// schedule names a saved schedule in the app's language.
func (a *app) schedule(f string) string {
	if key, ok := frequencyLabels[f]; ok {
		return a.tr(key)
	}
	if n := syncer.CustomMinutes(f); n > 0 {
		return strconv.Itoa(n) + " " + a.tr("minutes")
	}
	return ""
}

func (a *app) frequencyField(freq *ui.Signal[string]) {
	choice := ui.NewSignal(freq.Peek())
	minutes := ui.NewSignal("")
	if _, preset := frequencyLabels[freq.Peek()]; !preset {
		choice.Set(custom)
		if n := syncer.CustomMinutes(freq.Peek()); n != 0 {
			minutes.Set(strconv.Itoa(n))
		}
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
		ui.SelectNamed(choice, frequencies, func(v string) string { return a.tr(frequencyLabels[v]) }).Style(grow, s.Basis(0))
		ui.Show(func() bool { return choice.Get() == custom }, func() {
			ui.TextInput(minutes).Placeholder("5").AutoFocus().Label(a.tr("minutes")).Style(s.Width(74), s.NoShrink(true))
			ui.Text(a.tr("minutes")).Style(muted, s.NoShrink(true))
		})
		a.hint("infoFrequency")
	})
	ui.Show(func() bool { return choice.Get() == custom && freq.Get() == "" && minutes.Get() != "" }, func() {
		ui.Text(a.tr("invalidMinutes")).Style(s.FontSize(12), s.TextColor(orange))
	})
}
