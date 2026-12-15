package engine

import (
	"context"
	"maps"
	"path"
	"strings"
	"sync"

	"github.com/rclone/rclone/backend/crypt"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/cache"
	"github.com/rclone/rclone/fs/config/obscure"
	"github.com/rclone/rclone/fs/fspath"
)

// Remote is one session with a cloud account or with this disk. Every
// folder it opens is an rclone Fs named after the session, with a random
// name that only rclone's in-process Fs cache knows. rclone therefore sees
// a folder and its history as one remote and moves files between them on
// the server, and a crypt folder finds the folder it wraps by that name.
// The crypt folders of one key share a name of their own, so rclone never
// moves a file between two keys. Close forgets them all.
type Remote struct {
	name string
	base string
	open func(ctx context.Context, name, root string) (fs.Fs, error)
	// layer holds the crypt options of an account that is itself an
	// rclone crypt remote, and under the path it encrypts.
	layer map[string]string
	under string

	mu    sync.Mutex
	made  map[string]fs.Fs
	names map[string]bool
}

func newRemote(kind, base string, open func(ctx context.Context, name, root string) (fs.Fs, error)) *Remote {
	name := "vela-" + kind + "-" + randomID()
	return &Remote{name: name, base: base, open: open, made: map[string]fs.Fs{}, names: map[string]bool{name: true}}
}

// Disk opens folders on this disk. A folder and its history must come
// from the same Disk to be moved between.
func Disk() *Remote {
	return newRemote("local", "", func(ctx context.Context, name, root string) (fs.Fs, error) {
		ri, m, err := options("local", nil, nil)
		if err != nil {
			return nil, err
		}
		return ri.NewFs(ctx, name, root, m)
	})
}

func (r *Remote) key(root string) string { return r.name + ":" + root }

// backend returns the account's Fs at root, a path from the account root.
func (r *Remote) backend(ctx context.Context, root string) (fs.Fs, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.made[root]; ok {
		return f, nil
	}
	f, err := r.open(ctx, r.name, root)
	if err != nil {
		return nil, classify(ctx, err)
	}
	// Pinned until Close, so the cache never shuts down a live Fs.
	cache.Put(r.key(root), f)
	cache.Pin(f)
	r.made[root] = f
	return f, nil
}

func (r *Remote) path(dir string) string {
	if r.base == "" {
		return dir
	}
	return path.Join(r.base, dir)
}

// Folder opens dir, a path from the account root, inside the account's
// own crypt remote when it is one.
func (r *Remote) Folder(ctx context.Context, dir string) (Folder, error) {
	if r.layer != nil {
		return r.crypt(ctx, r.name+"-account", r.layer, r.path(r.under), dir, dir)
	}
	f, err := r.backend(ctx, r.path(dir))
	return Folder{f: f, dir: dir, raw: true}, err
}

// Encrypted opens Vela's crypt remote over dir, at sub inside it.
func (r *Remote) Encrypted(ctx context.Context, dir, sub string, k Key) (Folder, error) {
	if r.layer != nil {
		return Folder{}, ErrUnsafe
	}
	return r.crypt(ctx, r.name+"-crypt-"+k.id, k.opts, r.path(dir), sub, dir)
}

// crypt wraps the backend at root with rclone's crypt backend, rooted at
// sub. rclone's crypt finds the folder it wraps through the Fs cache, at
// the encrypted name of sub, so that Fs is made and cached first.
func (r *Remote) crypt(ctx context.Context, name string, values map[string]string, root, sub, dir string) (Folder, error) {
	values = maps.Clone(values)
	values["remote"] = r.key(root)
	_, m, err := options("crypt", values, nil)
	if err != nil {
		return Folder{}, err
	}
	cipher, err := crypt.NewCipher(m)
	if err != nil {
		return Folder{}, ErrIO
	}
	under := root
	if sub != "" {
		under = strings.TrimPrefix(fspath.JoinRootPath(r.key(root), cipher.EncryptDirName(sub)), r.name+":")
	}
	if _, err = r.backend(ctx, under); err != nil {
		return Folder{}, err
	}
	r.mu.Lock()
	r.names[name] = true
	r.mu.Unlock()
	f, err := crypt.NewFs(ctx, name, sub, m)
	if err != nil {
		return Folder{}, classify(ctx, err)
	}
	return Folder{f: f, dir: dir}, nil
}

// Close shuts down and forgets every Fs of the session.
func (r *Remote) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for name := range r.names {
		cache.ClearConfig(name)
	}
	clear(r.made)
}

// Key is a folder's encryption, as the options of an rclone crypt remote.
type Key struct {
	// id names the key's crypt remote in a session.
	id   string
	opts map[string]string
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

func NewKey(password, mode string) (Key, error) {
	opts, err := cryptOptions(password, mode)
	if err != nil {
		return Key{}, err
	}
	return Key{id: randomID()[:8], opts: opts}, nil
}
