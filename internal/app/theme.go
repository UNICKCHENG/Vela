package app

import (
	"embed"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/*
var resources embed.FS

var icons = map[string]*ui.SVG{}
var lakes = map[bool]*ui.Bitmap{}

func init() {
	files, err := resources.ReadDir("assets")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		data, e := resources.ReadFile("assets/" + f.Name())
		if e != nil {
			panic(e)
		}
		if filepath.Ext(f.Name()) == ".png" {
			b, e := ui.DecodeBitmap(data)
			if e != nil {
				panic(e)
			}
			lakes[f.Name() == "dark.png"] = b
		} else {
			icons[f.Name()[:len(f.Name())-4]] = ui.MustParseSVG(data)
		}
	}
}

var (
	blue   = s.LightDark(s.Hex("#087dff"), s.Hex("#69b3ff"))
	green  = s.LightDark(s.Hex("#079a6f"), s.Hex("#49cfac"))
	orange = s.LightDark(s.Hex("#b55a12"), s.Hex("#ffb778"))
	// danger marks every button that removes something, where it starts and where it is confirmed.
	danger  = s.TextColor(s.Palette.Danger)
	bg      = s.LightDark(s.Hex("#ffffff"), s.Hex("#191c23"))
	row     = s.Of(s.Align(s.Center), s.Gap(10))
	grow    = s.Of(s.Grow(1), s.MinWidth(0))
	muted   = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	title   = s.Of(s.FontSize(18), s.FontWeight(s.Bold))
	strong  = s.Of(s.FontSize(14), s.FontWeight(s.Bold))
	compact = s.Of(s.MaxLines(1), s.MinWidth(0))
)

func icon(key string, n float32, color s.Color) {
	svg := icons[key]
	if svg == nil {
		svg = icons["cloud"]
	}
	switch key {
	case "vela", "google-drive", "dropbox", "onedrive":
		ui.Image(svg).Style(s.Width(n), s.Height(n), s.NoShrink(true))
		return
	}
	ui.Icon(svg).Style(s.Width(n), s.Height(n), s.TextColor(color), s.NoShrink(true))
}

// hint is the ⓘ beside an option that needs explaining. Its tip, the text
// of key, shows on hover and on keyboard focus.
func (a *app) hint(key string) {
	ui.Box().Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Radius(9), s.Align(s.Center), s.Justify(s.Center)).
		Role(ui.RoleImage).Focusable().Label(a.label("moreInfo")).Tooltip(a.label(key)).Children(func() { icon("info", 14, s.Palette.TextMuted) })
}

// noHint keeps the place of a hint in a form whose other rows have one, so
// that the controls end in line.
func noHint() { ui.Box().Style(s.Width(18), s.NoShrink(true)) }

func ib(key, label string, click func()) {
	ui.Box().Style(s.Width(29), s.Height(29), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(click).Children(func() { icon(key, 16, s.Palette.TextMuted) })
}
