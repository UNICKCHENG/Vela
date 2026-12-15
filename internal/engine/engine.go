// Package engine is the only owner of the embedded rclone API.
package engine

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	_ "github.com/rclone/rclone/backend/drive"
	_ "github.com/rclone/rclone/backend/dropbox"
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/onedrive"
	_ "github.com/rclone/rclone/backend/s3"
	_ "github.com/rclone/rclone/backend/webdav"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/rc"
	"github.com/rclone/rclone/lib/encoder"

	"vela/internal/l10n"
	"vela/internal/proxy"
)

var Version = fs.VersionTag

var (
	ErrDecrypt = l10n.New("wrongPassword", "wrong password or damaged cloud check file")
	ErrMissing = l10n.New("missingRemote", "cloud folder not found")
	ErrIO      = l10n.Failed
	ErrChanged = l10n.New("localChanged", "local file changed; check again")
	ErrUnsafe  = l10n.New("unsafeFolder", "folder has duplicate names or unsupported files")
)

func init() {
	// Upstream error logs can contain request details. Surface only classified errors.
	fs.GetConfig(context.Background()).LogLevel = fs.LogLevelEmergency
}

func Scope(ctx context.Context, id string) context.Context {
	ctx, ci := fs.AddConfig(ctx)
	ci.ConnectTimeout = fs.Duration(15 * time.Second)
	ci.Timeout = fs.Duration(time.Minute)
	ci.LowLevelRetries = 2
	ci.AskPassword = false
	return accounting.WithStatsGroup(ctx, id)
}

// EndScope frees the stats group of a context Scope made, as rclone's
// core/stats-delete does. Call it when nothing will use ctx again.
func EndScope(ctx context.Context) {
	group, ok := accounting.StatsGroupFromContext(ctx)
	if call := rc.Calls.Get("core/stats-delete"); ok && call != nil {
		_, _ = call.Fn(context.Background(), rc.Params{"group": group})
	}
}

func classify(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrorDirNotFound), errors.Is(err, fs.ErrorObjectNotFound):
		return ErrMissing
	case errors.Is(err, os.ErrPermission), errors.Is(err, fs.ErrorPermissionDenied):
		return os.ErrPermission
	default:
		return ErrIO
	}
}

// Use registry defaults, never the process-wide config file, flags or environment.
func options(kind string, values map[string]string, save func(string, string)) (*fs.RegInfo, configmap.Mapper, error) {
	ri, err := fs.Find(kind)
	if err != nil {
		return nil, nil, ErrIO
	}
	// Keep rclone's option defaults. Drop its flag, environment and file
	// providers before the first lookup, including the global config writer.
	m := fs.ConfigMap(ri.Prefix, ri.Options, "", nil).
		ClearGetters(configmap.PriorityNormal).
		ClearGetters(configmap.PriorityConfig).
		ClearSetters().
		AddGetter(configmap.Simple(values), configmap.PriorityNormal)
	if save != nil {
		m.AddSetter(setter(save))
	}
	return ri, m, nil
}

type setter func(string, string)

func (s setter) Set(k, v string) { s(k, v) }

func connect(ctx context.Context, kind, base string, values map[string]string, save func(string, string)) (*Remote, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ri, m, e := options(kind, values, save)
	if e != nil {
		return nil, e
	}
	return newRemote(kind, base, func(ctx context.Context, name, root string) (fs.Fs, error) {
		return ri.NewFs(withProxy(ctx, kind, values), name, root, m)
	}), nil
}

// apiHosts holds each cloud backend's main host, the one the system's proxy
// settings are asked about. The server a profile names, an S3 endpoint or
// a WebDAV url, takes its place.
var apiHosts = map[string]string{
	"drive":    "https://www.googleapis.com",
	"onedrive": "https://graph.microsoft.com",
	"dropbox":  "https://api.dropboxapi.com",
	"s3":       "https://s3.amazonaws.com",
}

// withProxy has every request of a backend made with ctx, from login to
// the last transfer, use the proxy chosen in Settings.
func withProxy(ctx context.Context, kind string, values map[string]string) context.Context {
	host := apiHosts[kind]
	if server := cmp.Or(values["endpoint"], values["url"]); server != "" {
		host = server
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
	}
	if host == "" {
		return ctx
	}
	target, err := url.Parse(host)
	if err != nil {
		return ctx
	}
	p := proxy.For(target)
	if p == nil {
		return ctx
	}
	ctx, ci := fs.AddConfig(ctx)
	ci.HTTPProxy = p.String()
	return ctx
}

// Plain reports whether a listed name is stored under the same name in a
// local folder. rclone lists a control character as a symbol such as ␊
// and quotes a name that already holds such a symbol. A local folder on
// macOS stores neither the way rclone lists it.
func Plain(name string) bool {
	return !strings.ContainsRune(name, encoder.QuoteRune) && !strings.ContainsFunc(encoder.Standard.Decode(name), unicode.IsControl)
}

// Rules decide which paths sync, as rclone filter rules: every path
// except those matching an excluded pattern, or inside a folder that does.
type Rules struct{ f *filter.Filter }

func NewRules(patterns string) (Rules, error) {
	f, e := filter.NewFilter(nil)
	if e != nil {
		return Rules{}, e
	}
	for _, s := range strings.Split(patterns, ",") {
		if p := strings.TrimSpace(s); p != "" {
			if e = f.Add(false, p); e != nil {
				return Rules{}, e
			}
			if e = f.Add(false, p+"/**"); e != nil {
				return Rules{}, e
			}
		}
	}
	return Rules{f}, nil
}

func (r Rules) Include(p string) bool { return r.f.IncludeRemote(p) }
