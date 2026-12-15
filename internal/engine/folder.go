package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/rclone/rclone/backend/crypt"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/hash"
	"github.com/rclone/rclone/fs/operations"
	"github.com/rclone/rclone/fs/walk"
)

// Folder is a folder as an rclone Fs: a folder of a cloud account or of
// this disk, or an encrypted folder through rclone's crypt backend.
type Folder struct {
	f   fs.Fs
	dir string
	// raw is set when dir is a path of the backend itself, with no crypt
	// remote in between.
	raw bool
}

// IsBucketRoot reports a bucket itself. A sibling of a bucket would be a
// different bucket on the same service.
func (v Folder) IsBucketRoot() bool {
	return v.raw && v.f.Features().BucketBased && v.dir != "" && !strings.Contains(v.dir, "/")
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

// PartSuffix ends the name of a file rclone is still writing, after
// rclone's own random part: "report.txt.1a2b3c4d.vela-part".
const PartSuffix = ".vela-part"

var partName = regexp.MustCompile(`\.[0-9a-f]{8}\` + PartSuffix + `$`)

// IsPart reports a file left by a transfer that has not finished.
func IsPart(name string) bool { return partName.MatchString(name) }

// List lists one folder: names, sizes and which are folders.
func (v Folder) List(ctx context.Context, dir string) ([]Entry, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	rows, e := v.f.List(ctx, dir)
	if e != nil {
		return nil, classify(ctx, e)
	}
	// seen holds each name's index in out.
	seen := map[string]int{}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		name := path.Base(r.Remote())
		if path.Join(dir, name) != r.Remote() || name == "." || name == "/" {
			return nil, ErrUnsafe
		}
		if i, ok := seen[name]; ok {
			out[i].Skip = true
			continue
		}
		seen[name] = len(out)
		row := Entry{Path: r.Remote()}
		switch o := r.(type) {
		case fs.Object:
			row.Size = o.Size()
			row.Skip = row.Size < 0
		case fs.Directory:
			row.IsDir = true
		default:
			return nil, ErrUnsafe
		}
		out = append(out, row)
	}
	return out, ctx.Err()
}

// Walk calls fn with every file and folder below v that include accepts,
// one call at a time, in no set order. It lists the way rclone does: the
// whole tree in one listing where the backend can, as S3 can, otherwise
// folder by folder, as many at once as rclone has checkers. A file gets
// the hash the backend stores for it, or else its modification time, so
// no file's content is read.
func (v Folder) Walk(ctx context.Context, rules Rules, fn func(Entry) error) error {
	// rclone lists a whole tree only without folder rules, so the rules
	// apply to its result. Listing folder by folder skips the ones they
	// leave out.
	all := v.f.Features().ListR != nil
	if !all {
		ctx = filter.ReplaceConfig(ctx, rules.f)
	}
	var mu sync.Mutex
	err := walk.ListR(ctx, v.f, "", all, -1, walk.ListAll, func(entries fs.DirEntries) error {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range entries {
			if !rules.Include(r.Remote()) {
				continue
			}
			row := Entry{Path: r.Remote(), IsDir: true}
			if o, ok := r.(fs.Object); ok {
				var err error
				if row, err = describe(ctx, o); err != nil {
					return err
				}
			}
			if err := fn(row); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return classify(ctx, err)
	}
	return ctx.Err()
}

// Stat describes the file at p.
func (v Folder) Stat(ctx context.Context, p string) (Entry, error) {
	if e := ctx.Err(); e != nil {
		return Entry{}, e
	}
	o, e := v.f.NewObject(ctx, p)
	if e != nil {
		return Entry{}, classify(ctx, e)
	}
	row, e := describe(ctx, o)
	if e == nil && row.Size < 0 {
		e = ErrUnsafe
	}
	return row, e
}

func describe(ctx context.Context, o fs.Object) (Entry, error) {
	row := Entry{Path: o.Remote(), Size: o.Size()}
	row.Skip = row.Size < 0
	t, sum, err := storedHash(ctx, o)
	if err != nil {
		return row, err
	}
	if sum != "" {
		row.Hashes = map[string]string{t.String(): sum}
	} else {
		row.ModTime = o.ModTime(ctx).UTC().Format(time.RFC3339Nano)
	}
	return row, ctx.Err()
}

// storedHash returns the hash the backend keeps for o, of the one type
// rclone picks for the backend, as --checksum does. A backend that
// computes hashes by reading the file, as a local disk does, has none. For
// an encrypted file it is the stored hash of the ciphertext, as rclone
// cryptcheck uses.
func storedHash(ctx context.Context, o fs.Object) (hash.Type, string, error) {
	u := fs.UnWrapObject(o)
	t := u.Fs().Hashes().GetOne()
	if u.Fs().Features().SlowHash || t == hash.None {
		return hash.None, "", nil
	}
	sum, err := u.Hash(ctx, t)
	if err != nil && !errors.Is(err, hash.ErrUnsupported) {
		return hash.None, "", classify(ctx, err)
	}
	return t, sum, nil
}

// Read returns the content of the small file p, up to limit bytes. Content
// that fails rclone crypt's authentication, as with a wrong password, is
// ErrDecrypt.
func (v Folder) Read(ctx context.Context, p string, limit int64) ([]byte, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	o, e := v.f.NewObject(ctx, p)
	if e != nil {
		return nil, classify(ctx, e)
	}
	r, e := operations.Open(ctx, o)
	if e != nil {
		return nil, classify(ctx, e)
	}
	defer r.Close()
	data, e := io.ReadAll(io.LimitReader(r, limit+1))
	if errors.Is(e, crypt.ErrorEncryptedBadBlock) && ctx.Err() == nil {
		return nil, ErrDecrypt
	}
	if e != nil {
		return nil, classify(ctx, e)
	}
	if int64(len(data)) > limit {
		return nil, ErrIO
	}
	return data, ctx.Err()
}

// Write stores data as p. rclone checks the size and a common hash.
func (v Folder) Write(ctx context.Context, p string, data []byte) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	_, e := operations.RcatSize(ctx, v.f, p, io.NopCloser(bytes.NewReader(data)), int64(len(data)), time.Now(), nil)
	return classify(ctx, e)
}

// Remove deletes the file p.
func (v Folder) Remove(ctx context.Context, p string) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	o, e := v.f.NewObject(ctx, p)
	if e != nil {
		return classify(ctx, e)
	}
	return classify(ctx, operations.DeleteFile(ctx, o))
}
