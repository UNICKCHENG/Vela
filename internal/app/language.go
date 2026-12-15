package app

import (
	"embed"
	"io/fs"
	"math"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"vela/internal/l10n"
)

var languages = []string{"zh-Hans", "zh-Hant", "ja", "ko", "en"}
var languageNames = []string{"简体中文", "繁體中文", "日本語", "한국어", "English"}

//go:embed locales/*.json
var translations embed.FS

var catalog *i18n.Catalog

func init() {
	files, err := fs.Sub(translations, "locales")
	if err != nil {
		panic(err)
	}
	catalog, err = i18n.NewCatalog(files, languages[0])
	if err != nil {
		panic(err)
	}
}

func (a *app) chooseLanguage(tag string) {
	if !slices.Contains(languages, tag) || a.lang.Peek() == tag {
		return
	}
	if a.win != nil {
		mygo.App.SetLocale(tag)
	}
	a.lang.Set(tag)
}

// macText holds the keys whose text names a Windows or generic feature, with
// a key+"Mac" variant that names the macOS one.
var macText = map[string]bool{"device": true, "finder": true, "rememberVault": true, "rememberHint": true, "keychainFailed": true, "updateReady": true}

func (a *app) tr(key string) string { return a.msg(key, nil) }
func (a *app) language() string     { return a.lang.Peek() }

func (a *app) msg(key string, args map[string]any) string {
	if runtime.GOOS == "darwin" && macText[key] {
		key += "Mac"
	}
	return catalog.Format(a.language(), key, args)
}

func (a *app) formatLocale() string {
	return a.region.FormatLocale(a.language())
}

func (a *app) timestamp(t time.Time) string {
	return i18n.FormatDate(a.formatLocale(), t, i18n.DateOptions{Skeleton: "Mdjm"})
}

func (a *app) size(n int64) string {
	value := float64(n)
	unit := "B"
	for _, next := range []string{"KB", "MB", "GB", "TB", "PB", "EB"} {
		if value < 1000 {
			break
		}
		value /= 1000
		unit = next
	}
	return i18n.FormatNumber(a.formatLocale(), value, i18n.NumberOptions{MaxFractionDigits: 1}) + " " + unit
}

// timeLeft says about how long the copying still needs.
func (a *app) timeLeft(d time.Duration) string {
	switch {
	case d < time.Minute:
		return a.tr("timeLeftSeconds")
	case d < 90*time.Minute:
		return a.msg("timeLeftMinutes", map[string]any{"count": int(math.Ceil(d.Minutes()))})
	default:
		return a.msg("timeLeftHours", map[string]any{"count": int(math.Round(d.Hours()))})
	}
}

func (a *app) percent(fraction float64) string {
	// Do not show 100% until all bytes have arrived.
	return i18n.FormatNumber(a.formatLocale(), math.Floor(math.Nextafter(fraction*100, 101))/100, i18n.NumberOptions{Percent: true})
}

// say returns what the engine or syncer reported, in the app's language.
func (a *app) say(m l10n.Message) string {
	return a.msg(m.Key, map[string]any{"count": m.N})
}

// explain returns why an action failed, in the app's language.
func (a *app) explain(err error) string { return a.say(l10n.Of(err)) }
