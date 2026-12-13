package app

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
)

var languages = []string{"zh-Hans", "zh-Hant", "ja", "ko", "en"}
var languageNames = []string{"简体中文", "繁體中文", "日本語", "한국어", "English"}

//go:embed locales/*.json
var translations embed.FS

var catalog *i18n.Catalog
var messageKeys = make(map[string]string)

func init() {
	files, err := fs.Sub(translations, "locales")
	if err != nil {
		panic(err)
	}
	catalog, err = i18n.NewCatalog(files, languages[0])
	if err != nil {
		panic(err)
	}
	// The sync engine also stores its status messages and schedules in existing profiles.
	// Translate those strings at the display boundary, never user paths or task names.
	raw, err := fs.ReadFile(files, languages[0]+".json")
	if err != nil {
		panic(err)
	}
	var source map[string]string
	if err = json.Unmarshal(raw, &source); err != nil {
		panic(err)
	}
	for key, msg := range source {
		messageKeys[msg] = key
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

func (a *app) tr(key string) string { return a.msg(key, nil) }
func (a *app) language() string {
	lang := a.lang.Peek()
	if lang == "" {
		lang = a.fallback
	}
	return lang
}

func (a *app) msg(key string, args map[string]any) string {
	if runtime.GOOS == "darwin" && (key == "device" || key == "finder") {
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

func (a *app) percent(fraction float64) string {
	// Do not show 100% until all bytes have arrived.
	return i18n.FormatNumber(a.formatLocale(), math.Floor(math.Nextafter(fraction*100, 101))/100, i18n.NumberOptions{Percent: true})
}

func (a *app) message(raw string) string {
	// Existing task histories and the engine use 目录 in their source messages.
	if key, ok := messageKeys[strings.ReplaceAll(raw, "目录", "文件夹")]; ok {
		return a.tr(key)
	}
	if raw == "permission denied" {
		return a.tr("permissionDenied")
	}
	if raw == "context deadline exceeded" {
		return a.tr("timeout")
	}
	var n int
	const verified = "已校验 %d 项变更"
	if _, err := fmt.Sscanf(raw, verified, &n); err == nil && fmt.Sprintf(verified, n) == raw {
		return a.msg("verifiedChanges", map[string]any{"count": n})
	}
	return raw
}
