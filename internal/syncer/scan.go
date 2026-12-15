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

// rules decide whether a path syncs: it is neither a system file nor
// excluded by the folder's own patterns.
func rules(exclude string) (engine.Rules, error) {
	r, err := engine.NewRules(strings.Join(systemFiles, ",") + "," + exclude)
	if err != nil {
		return engine.Rules{}, errExcludes
	}
	return r, nil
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
	skip, err := unlisted(ctx, diskRoot(t.Local), include.Include)
	if err != nil {
		return n, err
	}
	n.Local, err = scan(ctx, ep.local, false, include, skip)
	if err != nil {
		return n, err
	}
	if ep.create && t.Crypt != "" {
		n.Remote = Tree{}
	} else {
		n.Remote, err = scan(ctx, ep.data, true, include, skip)
		if errors.Is(err, missing) && ep.create {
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

// scan lists a folder's files with rclone's walk, without the marker at
// the root of a marked one, nor the part file of an upload rclone is
// still writing. An entry that cannot be synced is added to skip, and so
// is the topmost folder of a path with a name that cannot.
func scan(ctx context.Context, v engine.Folder, marked bool, include engine.Rules, skip skips) (Tree, error) {
	tree := Tree{}
	// Paths found here join skip when the scan ends.
	found := skips{}
	seen := map[string]bool{}
	err := v.Walk(ctx, include, func(r engine.Entry) error {
		if engine.IsPart(path.Base(r.Path)) {
			return nil
		}
		if marked && r.Path == markerName {
			return nil
		}
		// Google Drive allows several items with one name. None of them
		// can be told apart, so the name is skipped.
		if seen[r.Path] {
			found[r.Path] = true
			return nil
		}
		seen[r.Path] = true
		if bad := unsafeName(r.Path); bad != "" {
			found[bad] = true
			return nil
		}
		if r.Skip {
			found[r.Path] = true
		} else if !r.IsDir {
			tree[r.Path] = File{Size: r.Size, ModTime: r.ModTime, Hashes: r.Hashes}
		}
		return nil
	})
	// A folder that vanishes during a listing does not mean the root is
	// missing.
	if errors.Is(err, missing) {
		if _, e := v.List(ctx, ""); e == nil {
			err = engine.ErrChanged
		}
	}
	if err != nil {
		return nil, err
	}
	for k := range found {
		delete(tree, k)
	}
	maps.Copy(skip, found)
	return tree, ctx.Err()
}

// unsafeName returns the shortest part of p that names an entry Vela
// cannot sync, or "" when there is none.
func unsafeName(p string) string {
	for i := 0; i <= len(p); i++ {
		if i == len(p) || p[i] == '/' {
			if !validPath(p[:i]) || !engine.Plain(path.Base(p[:i])) {
				return p[:i]
			}
		}
	}
	return ""
}

// verify reads both copies of each name and reports ErrChanged when one
// differs.
func verify(ctx context.Context, a, b engine.Folder, names []string) error {
	for _, name := range names {
		same, e := engine.Same(ctx, a, b, name)
		if e != nil {
			return e
		}
		if !same {
			return engine.ErrChanged
		}
	}
	return ctx.Err()
}
