package syncer

import (
	"context"
	"io"
	"os"
	"path"
	"time"

	"vela/internal/engine"
)

// The native host owns SAF permissions and path resolution. File descriptors
// are detached by Kotlin and closed in Go; no file is staged in the cache.
var CallTree func(context.Context, string, any, any) error

type tree string
type document struct {
	Name           string
	Directory      bool
	Size, Modified int64
}

func (t tree) call(ctx context.Context, method, p string, out any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if CallTree == nil || !validLocal(string(t)) || p != "" && !validPath(p) {
		return engine.ErrUnsafe
	}
	if e := CallTree(ctx, method, map[string]string{"uri": string(t), "path": p}, out); e != nil {
		return os.ErrPermission
	}
	return nil
}

func localID(ctx context.Context, ref string) (string, error) {
	var id string
	if e := tree(ref).call(ctx, "identity", "", &id); e != nil || id == "" {
		return "", os.ErrPermission
	}
	return digest([]string{ref, id}), nil
}

func openLocal(ctx context.Context, ref string) (directory, error) {
	if _, e := localID(ctx, ref); e != nil {
		return nil, e
	}
	return tree(ref), nil
}

func (t tree) List(ctx context.Context, p string, include func(string) bool) ([]engine.Entry, error) {
	var docs []document
	if e := t.call(ctx, "list", p, &docs); e != nil {
		return nil, e
	}
	if docs == nil {
		return nil, engine.ErrUnsafe
	}
	var out []engine.Entry
	seen := map[string]bool{}
	for _, d := range docs {
		if !validPath(d.Name) || path.Base(d.Name) != d.Name || seen[d.Name] {
			return nil, engine.ErrUnsafe
		}
		seen[d.Name] = true
		if include != nil && !include(path.Join(p, d.Name)) {
			continue
		}
		row := engine.Entry{Path: path.Join(p, d.Name), Size: d.Size, IsDir: d.Directory, ModTime: time.UnixMilli(d.Modified).UTC().Format(time.RFC3339Nano)}
		if include != nil && !d.Directory {
			sum, e := t.Sum(ctx, row.Path)
			if e != nil {
				return nil, e
			}
			row.Hashes = map[string]string{"SHA256": sum}
		}
		out = append(out, row)
	}
	return out, ctx.Err()
}

func (t tree) Stat(ctx context.Context, p string) (engine.Entry, error) {
	var d document
	if e := t.call(ctx, "stat", p, &d); e != nil {
		return engine.Entry{}, e
	}
	if d.Name == "" {
		return engine.Entry{}, engine.ErrMissing
	}
	if d.Directory || d.Name != path.Base(p) {
		return engine.Entry{}, engine.ErrUnsafe
	}
	sum, e := t.Sum(ctx, p)
	return engine.Entry{Path: p, Size: d.Size, ModTime: time.UnixMilli(d.Modified).UTC().Format(time.RFC3339Nano), Hashes: map[string]string{"SHA256": sum}}, e
}

func (t tree) file(ctx context.Context, p, method string) (*os.File, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	var fd int = -1
	// Finish the descriptor hand-off even when the caller cancels.
	if e := t.call(context.WithoutCancel(ctx), method, p, &fd); e != nil || fd < 0 {
		return nil, os.ErrPermission
	}
	f := os.NewFile(uintptr(fd), p)
	if f == nil {
		return nil, engine.ErrIO
	}
	if e := ctx.Err(); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}

func (t tree) Open(ctx context.Context, p string) (io.ReadCloser, error) {
	return t.file(ctx, p, "open")
}

func (t tree) Remove(context.Context, string) error { return engine.ErrUnsafe }
func (t tree) Put(ctx context.Context, p string, r io.Reader, n int64, _ time.Time, progress func(int64), ready func() error) error {
	// Mobile never replaces a file, so the check can run before writing.
	if ready != nil {
		if e := ready(); e != nil {
			return e
		}
	}
	f, e := t.file(ctx, p, "create")
	if e != nil {
		return e
	}
	wrote, e := io.Copy(f, engine.TransferReader(ctx, r, progress))
	ce := f.Close()
	if e != nil || ce != nil || n != wrote {
		return engine.ErrIO
	}
	return ctx.Err()
}

func (t tree) Sum(ctx context.Context, p string) (string, error) {
	f, e := t.Open(ctx, p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	return engine.StreamSum(ctx, f)
}
