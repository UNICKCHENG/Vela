package engine

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/cache"
	"github.com/rclone/rclone/fs/filter"
	"github.com/rclone/rclone/fs/operations"
	fssync "github.com/rclone/rclone/fs/sync"
)

// Copy copies paths from src to dst in one rclone copy of exactly those
// files, the way rclone bisync applies a batch. rclone runs its usual
// number of transfers at once, checks each file's size and a common hash,
// retries and accounts the bytes to ctx's stats group. A file dst holds at
// one of the paths moves to history first, as with --backup-dir, on the
// server where the backend can. Copy returns the error of the first path,
// in name order, that failed.
func Copy(ctx context.Context, src, dst Folder, paths []string, history *Folder) error {
	return transfer(ctx, src, dst, paths, history, false)
}

// Move moves paths from src to dst in one rclone move of exactly those
// files, as rclone move --files-from --backup-dir does: a file dst holds
// at one of the paths moves to history just before the file from src
// takes its place, by a rename when both are on one volume. A path src
// does not hold is left alone. Move returns the error of the first path,
// in name order, that failed.
func Move(ctx context.Context, src, dst Folder, paths []string, history *Folder) error {
	return transfer(ctx, src, dst, paths, history, true)
}

func transfer(ctx context.Context, src, dst Folder, paths []string, history *Folder, move bool) error {
	if len(paths) == 0 {
		return nil
	}
	ctx, ci := fs.AddConfig(ctx)
	ci.PartialSuffix = PartSuffix
	// Where rclone can compare only sizes, as with a plain WebDAV server, it
	// would skip a planned file that kept its size. Copy them all, as
	// --ignore-times does.
	ci.IgnoreTimes = fs.GetModifyWindow(ctx, src.f, dst.f) == fs.ModTimeNotSupported
	if history != nil {
		ci.BackupDir = register(history.f)
	}
	ctx, err := filesFrom(ctx, paths)
	if err != nil {
		return err
	}
	failed := &failures{out: map[string]error{}}
	ctx = operations.WithSyncLogger(ctx, operations.LoggerOpt{LoggerFn: func(ctx context.Context, sigil operations.Sigil, src, dst fs.DirEntry, err error) {
		if sigil != operations.TransferError || err == nil {
			return
		}
		e := dst
		if e == nil {
			e = src
		}
		if e != nil {
			failed.add(ctx, e.Remote(), err)
		}
	}})
	if move {
		err = fssync.MoveDir(ctx, dst.f, src.f, false, false)
	} else {
		err = fssync.CopyDir(ctx, dst.f, src.f, false)
	}
	return failed.first(ctx, err)
}

// Delete moves paths of dst to history, as rclone sync does with the files
// only its destination has. A path already gone is skipped.
func Delete(ctx context.Context, dst, history Folder, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	ctx, err := filesFrom(ctx, paths)
	if err != nil {
		return err
	}
	gone := make(fs.ObjectsChan, fs.GetConfig(ctx).Checkers)
	list := make(chan error, 1)
	go func() {
		defer close(gone)
		// rclone's own lookup of a files-from list, a checker per file.
		list <- filter.GetConfig(ctx).MakeListR(ctx, dst.f.NewObject)(ctx, "", func(entries fs.DirEntries) error {
			for _, e := range entries {
				select {
				case gone <- e.(fs.Object):
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		})
	}()
	err = operations.DeleteFilesWithBackupDir(ctx, gone, history.f)
	if e := <-list; err == nil {
		err = e
	}
	return classify(ctx, err)
}

// filesFrom limits rclone to exactly paths, as --files-from does.
func filesFrom(ctx context.Context, paths []string) (context.Context, error) {
	ctx, fi := filter.AddConfig(ctx)
	for _, p := range paths {
		if err := fi.AddFile(p); err != nil {
			return ctx, ErrIO
		}
	}
	return ctx, nil
}

// register puts f in rclone's Fs cache, where rclone finds --backup-dir.
func register(f fs.Fs) string {
	name := fs.ConfigString(f)
	cache.Put(name, f)
	return name
}

// failures holds the error of each path rclone's sync logger reports.
type failures struct {
	mu  sync.Mutex
	out map[string]error
}

func (f *failures) add(ctx context.Context, p string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.out[p]; !ok {
		f.out[p] = classify(ctx, err)
	}
}

// first is the error of the first failed path, or else of the batch.
func (f *failures) first(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.out) > 0 {
		return f.out[slices.Min(slices.Collect(maps.Keys(f.out)))]
	}
	return classify(ctx, err)
}

// Same reports whether p holds the same content in a and b, reading both.
func Same(ctx context.Context, a, b Folder, p string) (bool, error) {
	x, err := a.f.NewObject(ctx, p)
	if err != nil {
		return false, classify(ctx, err)
	}
	y, err := b.f.NewObject(ctx, p)
	if err != nil {
		return false, classify(ctx, err)
	}
	if x.Size() != y.Size() {
		return false, nil
	}
	same, err := operations.CheckIdenticalDownload(ctx, x, y)
	return same, classify(ctx, err)
}
