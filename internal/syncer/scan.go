package syncer

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"vela/internal/engine"
)

// skips holds paths left out of a sync. A folder covers everything in it.
type skips map[string]bool

func (k skips) covers(p string) bool {
	for a := p; a != "."; a = path.Dir(a) {
		if k[a] {
			return true
		}
	}
	return false
}

// systemFiles are what macOS and office apps write beside documents:
// Finder and Spotlight data, AppleDouble files, folder icons, and the lock
// and temporary files of Microsoft Office and LibreOffice. rclone lists the
// carriage return that ends a folder icon's name as ␍.
var systemFiles = []string{
	".DS_Store", "._*", ".Spotlight-V100", ".Trashes", ".fseventsd", ".TemporaryItems",
	".DocumentRevisions-V100", ".apdisk", "Icon\u240d",
	"~$*", "~WRL*.tmp", "~WRD*.tmp", ".~lock.*#", "Thumbs.db", "desktop.ini",
}

// rules reports whether a path syncs: it is neither a system file nor
// excluded by the folder's own patterns.
func rules(exclude string) (func(string) bool, error) {
	include, err := engine.Exclusions(strings.Join(systemFiles, ",") + "," + exclude)
	if err != nil {
		return nil, errExcludes
	}
	return include, nil
}

func (ep endpoint) snapshot(ctx context.Context, t Task) (Snapshot, error) {
	var n Snapshot
	if err := checkLocal(ctx, t); err != nil {
		return n, err
	}
	include, err := rules(t.Exclude)
	if err != nil {
		return n, err
	}
	skip, err := unlisted(ctx, diskRoot(t.Local), include)
	if err != nil {
		return n, err
	}
	// A part file left by a crashed download is never synced. Only a run
	// that holds the writer slot knows none is live and removes it.
	part := func(string) {}
	if ep.writer {
		part = func(p string) { _ = ep.local.Remove(ctx, p) }
	}
	n.Local, err = scan(ctx, ep.local, false, include, skip, part)
	if err != nil {
		return n, err
	}
	if ep.create && t.Crypt != "" {
		n.Remote = Tree{}
	} else {
		n.Remote, err = scan(ctx, ep.data, t.Crypt == "", include, skip, nil)
		if errors.Is(err, missing) && (ep.create || t.Crypt != "" && ep.marker.Version == legacyLayout && t.Base == nil) {
			n.Remote, err = Tree{}, nil
		}
		if err != nil {
			return n, err
		}
	}
	n.settle(skip, t.Base)
	return n, nil
}

// unlisted finds the local entries rclone's local backend leaves out of a
// listing or cannot list: symlinks, special files and unreadable folders.
// Excluded paths are not visited.
func unlisted(ctx context.Context, root string, include func(string) bool) (skips, error) {
	skip := skips{}
	if root == "" {
		return skip, nil
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		folder := d != nil && d.IsDir()
		if include(rel) && (err != nil || !safeEntry(p) || d.Type()&os.ModeSymlink != 0 || !folder && !d.Type().IsRegular()) {
			skip[rel] = true
		}
		if folder && skip.covers(rel) || folder && !include(rel) {
			return filepath.SkipDir
		}
		return nil
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errReplaced
	}
	return skip, nil
}

// settle skips the paths the two sides cannot hold apart: names that
// differ only in case, and a file with the name of a folder. Each skipped
// path then keeps its last synced record on both sides, so it is never
// seen as new, changed or deleted.
func (n *Snapshot) settle(skip skips, base *Snapshot) {
	names := slices.Concat(slices.Collect(maps.Keys(n.Local)), slices.Collect(maps.Keys(n.Remote)), slices.Collect(maps.Keys(skip)))
	folded := map[string]string{}
	for _, k := range names {
		for a := k; a != "."; a = path.Dir(a) {
			f := fold(a)
			if prev, ok := folded[f]; ok && prev != a {
				skip[a], skip[prev] = true, true
			}
			folded[f] = a
			if a == k {
				continue
			}
			if _, ok := n.Local[a]; ok {
				skip[a] = true
			}
			if _, ok := n.Remote[a]; ok {
				skip[a] = true
			}
		}
	}
	var old Snapshot
	if base != nil {
		old = *base
	}
	for _, side := range []struct{ now, old Tree }{{n.Local, old.Local}, {n.Remote, old.Remote}} {
		for k := range side.now {
			if skip.covers(k) {
				delete(side.now, k)
			}
		}
		for k, f := range side.old {
			if skip.covers(k) {
				side.now[k] = f
			}
		}
	}
	n.Skipped = slices.Sorted(maps.Keys(skip))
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
// file, which is then left out of the tree. An entry that cannot be synced
// is added to skip, and a path already in skip is not listed.
func scan(ctx context.Context, vol directory, plain bool, include func(string) bool, skip skips, part func(string)) (Tree, error) {
	tree := Tree{}
	// Filter before the engine asks the backend about each file.
	wanted := func(p string) bool {
		return !(plain && p == markerName) && include(p) && !skip[p]
	}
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
			if r.Skip || !validPath(r.Path) || !engine.Plain(path.Base(r.Path)) {
				skip[r.Path] = true
				continue
			}
			if r.IsDir {
				pending = append(pending, r.Path)
				continue
			}
			tree[r.Path] = File{Size: r.Size, ModTime: r.ModTime, Hashes: r.Hashes}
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
