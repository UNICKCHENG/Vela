package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rclone/rclone/fs"
)

// listing adds entries a local folder cannot hold: Google Drive allows two
// items with one name, and some backends cannot tell an object's size.
type listing struct {
	fs.Fs
}

type unsized struct{ fs.Object }

func (unsized) Size() int64 { return -1 }

func (f listing) List(ctx context.Context, dir string) (fs.DirEntries, error) {
	entries, err := f.Fs.List(ctx, dir)
	var out fs.DirEntries
	for _, e := range entries {
		switch e.Remote() {
		case "twice.txt", "folder":
			out = append(out, e, e)
		case "unsized.bin":
			out = append(out, unsized{e.(fs.Object)})
		default:
			out = append(out, e)
		}
	}
	return out, err
}

func TestListMarksEntriesItCannotSync(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"twice.txt", "unsized.bin", "plain.txt", "folder/inside.txt"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ri, m, err := options("local", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := newRemote("test", dir, func(ctx context.Context, name, root string) (fs.Fs, error) {
		f, err := ri.NewFs(ctx, name, root, m)
		return listing{f}, err
	})
	defer r.Close()
	v, err := r.Folder(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := v.List(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	var skip, keep []string
	for _, r := range rows {
		if r.Skip {
			skip = append(skip, r.Path)
		} else {
			keep = append(keep, r.Path)
		}
	}
	slices.Sort(skip)
	if !slices.Equal(skip, []string{"folder", "twice.txt", "unsized.bin"}) || !slices.Equal(keep, []string{"plain.txt"}) {
		t.Fatal(skip, keep)
	}
}
