package syncer

import (
	"context"
	"errors"
	"path"
	"path/filepath"

	"vela/internal/engine"
)

func (ep endpoint) snapshot(ctx context.Context, t Task) (Snapshot, error) {
	var n Snapshot
	if err := checkLocal(ctx, t); err != nil {
		return n, err
	}
	include, err := engine.Exclusions(t.Exclude)
	if err != nil {
		return n, errors.New("排除规则无效")
	}
	n.Local, err = scan(ctx, ep.local, diskRoot(t.Local), false, include)
	if err != nil {
		return n, err
	}
	if ep.create && t.Crypt != "" {
		n.Remote = Tree{}
		return n, nil
	}
	n.Remote, err = scan(ctx, ep.data, "", t.Crypt == "", include)
	if errors.Is(err, missing) && (ep.create || t.Crypt != "" && ep.marker.Version == legacyLayout && t.Base == nil) {
		n.Remote = Tree{}
		err = nil
	}
	return n, err
}

func fileInfo(row engine.Entry, local string) (File, error) {
	f := File{Size: row.Size, ModTime: row.ModTime, Hashes: row.Hashes}
	if f.Size < 0 {
		return File{}, engine.ErrUnsafe
	}
	if local != "" {
		stamp, e := fileStamp(filepath.Join(local, filepath.FromSlash(row.Path)))
		if e != nil {
			return File{}, e
		}
		f.ModTime += "/" + stamp
	}
	return f, nil
}

func scan(ctx context.Context, vol directory, local string, plain bool, include func(string) bool) (Tree, error) {
	tree := Tree{}
	// Filter before opening any file for a fallback hash.
	wanted := func(p string) bool { return !(plain && p == markerName) && path.Base(p) != ".DS_Store" && include(p) }
	pending := []string{""}
	for len(pending) > 0 {
		dir := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		rows, e := vol.List(ctx, dir, wanted)
		if e != nil {
			// A child vanishing during a listing does not mean the root is empty.
			if dir != "" && errors.Is(e, missing) {
				return nil, engine.ErrChanged
			}
			return nil, e
		}
		for _, r := range rows {
			if !validPath(r.Path) {
				return nil, engine.ErrUnsafe
			}
			if r.IsDir {
				pending = append(pending, r.Path)
				continue
			}
			if _, exists := tree[r.Path]; exists {
				return nil, engine.ErrUnsafe
			}
			f, err := fileInfo(r, local)
			if err != nil {
				return nil, err
			}
			tree[r.Path] = f
		}
	}
	return tree, ctx.Err()
}

func verify(ctx context.Context, a, b directory, names []string) error {
	for _, name := range names {
		x, e := a.Sum(ctx, name)
		if e != nil {
			return e
		}
		y, e := b.Sum(ctx, name)
		if e != nil {
			return e
		}
		if x != y {
			return engine.ErrChanged
		}
	}
	return ctx.Err()
}
