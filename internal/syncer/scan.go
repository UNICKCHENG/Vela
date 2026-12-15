package syncer

import (
	"context"
	"errors"
	"path"
	"strings"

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
	// A part file left by a crashed download is never synced. Only a run
	// that holds the writer slot knows none is live and removes it.
	part := func(string) {}
	if ep.writer {
		part = func(p string) { _ = ep.local.Remove(ctx, p) }
	}
	n.Local, err = scan(ctx, ep.local, false, include, part)
	if err != nil {
		return n, err
	}
	if ep.create && t.Crypt != "" {
		n.Remote = Tree{}
		return n, nil
	}
	n.Remote, err = scan(ctx, ep.data, t.Crypt == "", include, nil)
	if errors.Is(err, missing) && (ep.create || t.Crypt != "" && ep.marker.Version == legacyLayout && t.Base == nil) {
		n.Remote = Tree{}
		err = nil
	}
	return n, err
}

// Local files compare by size and mtime, as in rclone. Attribute, tag and
// permission changes update only ctime and are not edits.
func fileInfo(row engine.Entry) (File, error) {
	if row.Size < 0 {
		return File{}, engine.ErrUnsafe
	}
	return File{Size: row.Size, ModTime: row.ModTime, Hashes: row.Hashes}, nil
}

// part is set only for the local side. It receives each download part
// file, which is then left out of the tree.
func scan(ctx context.Context, vol directory, plain bool, include func(string) bool, part func(string)) (Tree, error) {
	tree := Tree{}
	// Filter before the engine asks the backend about each file.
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
			if part != nil && !r.IsDir && strings.HasPrefix(path.Base(r.Path), engine.PartPrefix) {
				part(r.Path)
				continue
			}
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
			f, err := fileInfo(r)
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
