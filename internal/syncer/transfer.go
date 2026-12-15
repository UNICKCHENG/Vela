package syncer

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vela/internal/engine"
)

// One journal per task is enough. Writes are serial and recovery always
// enumerates both sides again instead of replaying a saved command.
type Operation struct {
	Run, Path, Action, History, Phase string
	Local, Remote                     *File
}

func (s *Service) journal(id string, ops ...Operation) error {
	if s.saveState(id+".pending", ops) != nil {
		return errWriteState
	}
	return nil
}

func (s *Service) interrupted(id string) bool {
	_, err := os.Stat(filepath.Join(s.home, id+".pending"))
	return !os.IsNotExist(err)
}

func expected(tree Tree, p string) *File {
	if f, ok := tree[p]; ok {
		return &f
	}
	return nil
}

func recheck(ctx context.Context, v directory, p string, want *File) error {
	row, e := v.Stat(ctx, p)
	if errors.Is(e, missing) && want == nil {
		return nil
	}
	if e != nil {
		return e
	}
	if want == nil {
		return engine.ErrChanged
	}
	now, e := fileInfo(row)
	if e != nil {
		return e
	}
	if !same(*want, now) {
		return engine.ErrChanged
	}
	return nil
}

func copyFile(ctx context.Context, src, dst directory, p string, f File, progress func(int64), ready func() error) error {
	r, e := src.Open(ctx, p)
	if e != nil {
		return e
	}
	defer r.Close()
	when, e := time.Parse(time.RFC3339Nano, f.ModTime)
	if e != nil {
		return engine.ErrChanged
	}
	return dst.Put(ctx, p, r, f.Size, when, progress, ready)
}

func (s *Service) apply(ctx context.Context, t *Task, ep endpoint, now Snapshot, plan Plan, run string) error {
	root := diskRoot(t.Local)
	include, err := rules(t.Exclude)
	if err != nil {
		return err
	}
	var done int64
	last := time.Now()
	progress := func(delta int64) {
		done += delta
		if time.Since(last) < 200*time.Millisecond {
			return
		}
		last = time.Now()
		s.mu.Lock()
		s.tasks[t.ID].Done = min(done, plan.Total)
		s.mu.Unlock()
		s.changed()
	}
	// Journal bounded batches of additions before the first byte. Operations
	// that can replace or remove a file get individual backup and write records.
	operation := func(change Change) Operation {
		return Operation{Run: run, Path: change.Path, Action: change.Action, Local: expected(now.Local, change.Path), Remote: expected(now.Remote, change.Path), Phase: "write"}
	}
	recorded := 0
	for i, change := range plan.Changes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := change.Path
		op := operation(change)
		dstLocal := change.Action == "down" || change.Action == "removeLocal"
		var src, dst directory = ep.local, ep.data
		bak := ep.backup.Sub(run)
		from, old := op.Local, op.Remote
		if dstLocal {
			src, dst = dst, src
			from, old = old, from
		}
		localIs := func(want *File) error {
			if id, e := localID(ctx, t.Local); e != nil || id != t.LocalID {
				return errReplaced
			}
			if e := checkParents(root, p); e != nil {
				return e
			}
			return recheck(ctx, ep.local, p, want)
		}
		local := func() error { return localIs(op.Local) }
		check := func() error {
			if e := local(); e != nil {
				return e
			}
			return recheck(ctx, ep.data, p, op.Remote)
		}
		if e := check(); e != nil {
			return e
		}
		if change.Action == "conflict" {
			// Keep both versions and replace nothing: move the local file
			// aside, upload it as a new file unless the rules exclude its
			// name, then download the cloud file to the free path. A run that stops between these steps leaves
			// a deletion against a change plus a new file, which the next
			// plan finishes.
			if e := s.journal(t.ID, op); e != nil {
				return e
			}
			if e := renameNew(root, p, change.Copy); e != nil {
				return e
			}
			if include(change.Copy) {
				if e := recheck(ctx, ep.data, change.Copy, nil); e != nil {
					return e
				}
				if e := copyFile(ctx, ep.local, ep.data, change.Copy, *op.Local, progress, nil); e != nil {
					return e
				}
			}
			if e := copyFile(ctx, ep.data, ep.local, p, *op.Remote, progress, func() error { return localIs(nil) }); e != nil {
				return e
			}
			continue
		}
		if old != nil {
			if Mobile {
				return engine.ErrUnsafe
			}
			op.History = run + "/" + p
			if dstLocal {
				localBackup := filepath.Join(filepath.Dir(root), ".vela-history", t.ID, run)
				if e := secureBackup(localBackup); e != nil {
					return e
				}
				var e error
				bak, e = engine.Local(ctx, localBackup)
				if e != nil {
					return e
				}
				op.History = filepath.Join(localBackup, filepath.FromSlash(p))
			}
			op.Phase = "backup"
			if e := s.journal(t.ID, op); e != nil {
				return e
			}
			if e := recheck(ctx, bak, p, nil); e != nil {
				return e
			}
			var backupErr error
			if dstLocal {
				backupErr = copyFile(ctx, dst, bak, p, *old, nil, nil)
				if backupErr == nil {
					// Both copies are on this disk.
					backupErr = verify(ctx, dst, bak, []string{p})
				}
			} else {
				// rclone compares size and stored hash of both objects.
				backupErr = ep.data.CopyHistory(ctx, bak, p)
			}
			if backupErr != nil {
				return backupErr
			}
			op.Phase = "write"
			if e := s.journal(t.ID, op); e != nil {
				return e
			}
			if ep.marker.ID != "" {
				m, e := readMarker(ctx, ep.root)
				if e != nil || m != ep.marker {
					return errCloudChanged
				}
			}
			if e := check(); e != nil {
				return e
			}
		} else if i >= recorded {
			batch := make([]Operation, 0, 128)
			for _, x := range plan.Changes[i:min(i+128, len(plan.Changes))] {
				if x.Replace || x.Action != "up" && x.Action != "down" {
					break
				}
				batch = append(batch, operation(x))
			}
			if len(batch) == 0 {
				return engine.ErrChanged
			}
			if e := s.journal(t.ID, batch...); e != nil {
				return e
			}
			recorded = i + len(batch)
		}
		if strings.HasPrefix(change.Action, "remove") {
			if old == nil || from != nil {
				return engine.ErrChanged
			}
			if e := dst.Remove(ctx, p); e != nil {
				return e
			}
		} else {
			if from == nil {
				return engine.ErrChanged
			}
			// A download replaces the local file only if it is still as
			// planned, so a save made during the transfer is kept.
			var ready func() error
			if dstLocal {
				ready = local
			}
			if e := copyFile(ctx, src, dst, p, *from, progress, ready); e != nil {
				return e
			}
		}
	}
	return nil
}

// renameNew moves a local file to a name that must still be free.
func renameNew(root, from, to string) error {
	if root == "" {
		return engine.ErrUnsafe
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return engine.ErrIO
	}
	defer r.Close()
	if _, e = r.Lstat(filepath.FromSlash(to)); !errors.Is(e, fs.ErrNotExist) {
		return engine.ErrChanged
	}
	if r.Rename(filepath.FromSlash(from), filepath.FromSlash(to)) != nil {
		return engine.ErrIO
	}
	return nil
}

func checkParents(root, p string) error {
	if root == "" {
		return nil
	}
	dir := root
	for _, part := range strings.Split(p, "/") {
		dir = filepath.Join(dir, part)
		st, e := os.Lstat(dir)
		if os.IsNotExist(e) {
			return nil
		}
		if e != nil || st.Mode()&os.ModeSymlink != 0 || !safeEntry(dir) {
			return engine.ErrUnsafe
		}
	}
	return nil
}
