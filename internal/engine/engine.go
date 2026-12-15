// Package engine is the only owner of the embedded rclone API.
package engine

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/rclone/rclone/backend/crypt"
	_ "github.com/rclone/rclone/backend/drive"
	"github.com/rclone/rclone/backend/dropbox"
	_ "github.com/rclone/rclone/backend/local"
	_ "github.com/rclone/rclone/backend/onedrive"
	_ "github.com/rclone/rclone/backend/s3"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/accounting"
	"github.com/rclone/rclone/fs/config/configmap"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/hash"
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
	// ErrVerify means one file's content failed a check. Only the marker
	// check, reported as ErrDecrypt, says the password is wrong.
	ErrVerify = l10n.New("verifyFailed", "content check failed; kept the last sync record")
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
	ci.MaxStatsGroups = 4
	ci.AskPassword = false
	return accounting.WithStatsGroup(ctx, id)
}

func classify(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, crypt.ErrorEncryptedBadBlock), errors.Is(err, ErrVerify):
		return ErrVerify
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

// Volume is an immutable view of a root. The cipher belongs to this view,
// never to a global fs cache or a process-wide named crypt remote.
type Volume struct {
	backend    fs.Fs
	base, dir  string
	rootMarker string
	cipher     *crypt.Cipher
	plainData  bool
	local      string
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "/" + b
}

func (v Volume) Sub(p string) Volume { v.dir = join(v.dir, p); return v }

// A sibling of a bucket would be a different bucket on the same service.
func (v Volume) IsBucketRoot() bool {
	return v.backend.Features().BucketBased && v.base == "" && v.dir != "" && !strings.Contains(v.dir, "/")
}

func (v Volume) key(p string, dir bool) string {
	name := join(v.dir, p)
	if v.cipher != nil && name != "" {
		if dir {
			name = v.cipher.EncryptDirName(name)
		} else {
			name = v.cipher.EncryptFileName(name)
		}
	}
	return join(v.base, name)
}

func (v Volume) wrapped(values map[string]string) (Volume, error) {
	if v.cipher != nil {
		return Volume{}, ErrUnsafe
	}
	_, opts, e := options("crypt", values, nil)
	if e != nil {
		return Volume{}, e
	}
	cipher, e := crypt.NewCipher(opts)
	if e != nil {
		return Volume{}, ErrIO
	}
	return Volume{backend: v.backend, base: v.key("", true), cipher: cipher, plainData: values["no_data_encryption"] == "true"}, nil
}

func (v Volume) Encrypt(password, mode string) (Volume, error) {
	opts, err := cryptOptions(password, mode)
	if err != nil {
		return Volume{}, err
	}
	return v.wrapped(opts)
}

// ValidCryptMode lists the on-disk modes understood by this version of Vela.
func ValidCryptMode(mode string) bool { return mode == "full" || mode == "files" || mode == "content" }

func cryptOptions(password, mode string) (map[string]string, error) {
	if password == "" || !ValidCryptMode(mode) {
		return nil, ErrConfig
	}
	obscured, e := obscure.Obscure(password)
	if e != nil {
		return nil, ErrIO
	}
	nameMode := "standard"
	if mode == "content" {
		nameMode = "off"
	}
	opts := map[string]string{"password": obscured, "filename_encryption": nameMode}
	if mode == "files" {
		opts["directory_name_encryption"] = "false"
	}
	return opts, nil
}

func (v Volume) Close(ctx context.Context) {
	if v.backend != nil {
		if shutdown := v.backend.Features().Shutdown; shutdown != nil {
			_ = shutdown(ctx)
		}
	}
}

func connect(ctx context.Context, kind, root string, values map[string]string, save func(string, string)) (Volume, error) {
	if err := ctx.Err(); err != nil {
		return Volume{}, err
	}
	ri, m, e := options(kind, values, save)
	if e != nil {
		return Volume{}, e
	}
	f, e := ri.NewFs(withProxy(ctx, kind, values), "vela-"+kind+"-"+randomID(), root, m)
	if e != nil {
		return Volume{}, classify(ctx, e)
	}
	return Volume{backend: f}, nil
}

// apiHosts holds each cloud backend's main host, the one the system's proxy
// settings are asked about. An endpoint in the profile takes its place.
var apiHosts = map[string]string{
	"drive":    "https://www.googleapis.com",
	"onedrive": "https://graph.microsoft.com",
	"dropbox":  "https://api.dropboxapi.com",
	"s3":       "https://s3.amazonaws.com",
}

// withProxy has every request of a backend made with ctx, from login to
// the last transfer, use the proxy chosen in Settings.
func withProxy(ctx context.Context, kind string, values map[string]string) context.Context {
	host, ok := apiHosts[kind]
	if !ok {
		return ctx
	}
	if endpoint := values["endpoint"]; endpoint != "" {
		host = endpoint
		if !strings.Contains(host, "://") {
			host = "https://" + host
		}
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

func Local(ctx context.Context, root string) (Volume, error) {
	v, e := connect(ctx, "local", filepath.ToSlash(root), nil, nil)
	v.local = root
	return v, e
}

type Entry struct {
	Path    string
	IsDir   bool
	Size    int64
	ModTime string
	Hashes  map[string]string
	// Skip marks an entry that cannot be synced safely: a name listed twice,
	// as Google Drive allows, or an object of unknown size.
	Skip bool
}

func (v Volume) contentEncrypted() bool { return v.cipher != nil && !v.plainData }
func (v Volume) List(ctx context.Context, dir string, include func(string) bool) ([]Entry, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	base := v.key(dir, true)
	rows, e := v.backend.List(ctx, base)
	if e != nil {
		return nil, classify(ctx, e)
	}
	marker := v.rootMarker
	if dir != "" || v.dir != "" {
		marker = ""
	}
	// seen holds each name's index in out, or -1 when it is not included.
	seen := map[string]int{}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		o, file := r.(fs.Object)
		if _, folder := r.(fs.Directory); !file && !folder {
			return nil, ErrUnsafe
		}
		name := path.Base(r.Remote())
		if join(base, name) != r.Remote() {
			return nil, ErrUnsafe
		}
		if marker != "" && name == marker && file {
			marker = ""
			continue
		}
		if v.cipher != nil {
			if file {
				name, e = v.cipher.DecryptFileName(name)
			} else {
				name, e = v.cipher.DecryptDirName(name)
			}
			if e != nil {
				return nil, ErrUnsafe
			}
		}
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
			return nil, ErrUnsafe
		}
		// Google Drive allows several items with one name. None of them
		// can be told apart, so the name is skipped.
		if i, ok := seen[name]; ok {
			if i >= 0 {
				out[i].Skip = true
			}
			continue
		}
		if include != nil && !include(join(dir, name)) {
			seen[name] = -1
			continue
		}
		seen[name] = len(out)
		row := Entry{Path: join(dir, name), IsDir: !file}
		if file {
			row.Size = o.Size()
			if row.Size < 0 {
				row.Skip = true
			} else if v.contentEncrypted() {
				if row.Size, e = v.cipher.DecryptedSize(row.Size); e != nil {
					row.Skip = true
				}
			}
			if include != nil && !row.Skip {
				row, e = v.describe(ctx, row, o)
				if e != nil {
					return nil, e
				}
			}
		}
		out = append(out, row)
	}
	if marker != "" {
		return nil, ErrMissing
	}
	return out, ctx.Err()
}

// hashTypes lists the hashes the backend keeps for its objects. The first
// four keep existing baselines comparable. Others, such as OneDrive's
// QuickXorHash, follow in rclone's fixed order.
func (v Volume) hashTypes() []hash.Type {
	supported := v.backend.Hashes()
	var out []hash.Type
	for _, t := range append([]hash.Type{hash.SHA256, dropbox.DbHashType, hash.MD5, hash.SHA1}, supported.Array()...) {
		if supported.Contains(t) && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// storedHash never reads content. An object without a stored hash is
// compared by size and modification time, as rclone does.
func (v Volume) storedHash(ctx context.Context, o fs.Object) (hash.Type, string, error) {
	for _, t := range v.hashTypes() {
		sum, e := storedSum(ctx, o, t)
		if e != nil || sum != "" {
			return t, sum, e
		}
	}
	return hash.None, "", nil
}

func storedSum(ctx context.Context, o fs.Object, t hash.Type) (string, error) {
	if t == hash.None {
		return "", nil
	}
	sum, e := o.Hash(ctx, t)
	if e != nil && !errors.Is(e, hash.ErrUnsupported) {
		return "", classify(ctx, e)
	}
	return sum, nil
}

func (v Volume) describe(ctx context.Context, row Entry, o fs.Object) (Entry, error) {
	row.ModTime = o.ModTime(ctx).UTC().Format(time.RFC3339Nano)
	if v.local == "" {
		t, sum, e := v.storedHash(ctx, o)
		if e != nil {
			return row, e
		}
		if sum != "" {
			row.Hashes = map[string]string{t.String(): sum}
		}
	}
	return row, ctx.Err()
}

func (v Volume) Stat(ctx context.Context, p string) (Entry, error) {
	if e := ctx.Err(); e != nil {
		return Entry{}, e
	}
	o, e := v.backend.NewObject(ctx, v.key(p, false))
	if e != nil {
		return Entry{}, classify(ctx, e)
	}
	size := o.Size()
	if v.contentEncrypted() {
		size, e = v.cipher.DecryptedSize(size)
		if e != nil {
			return Entry{}, ErrUnsafe
		}
	}
	return v.describe(ctx, Entry{Path: p, Size: size}, o)
}

// Plain reports whether a listed name is stored under the same name in a
// local folder. rclone lists a control character as a symbol such as ␊
// and quotes a name that already holds such a symbol. A local folder on
// macOS stores neither the way rclone lists it.
func Plain(name string) bool {
	return !strings.ContainsRune(name, encoder.QuoteRune) && !strings.ContainsFunc(encoder.Standard.Decode(name), unicode.IsControl)
}

func Exclusions(patterns string) (func(string) bool, error) {
	f, e := filter.NewFilter(nil)
	if e != nil {
		return nil, e
	}
	for _, s := range strings.Split(patterns, ",") {
		if p := strings.TrimSpace(s); p != "" {
			if e = f.Add(false, p); e != nil {
				return nil, e
			}
			if e = f.Add(false, p+"/**"); e != nil {
				return nil, e
			}
		}
	}
	return f.IncludeRemote, nil
}
