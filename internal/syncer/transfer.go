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

func recheck(ctx context.Context, v engine.Folder, p string, want *File) error {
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

// staging is the folder a task's downloads land in before they move into
// the local folder, beside the task's history on the same volume.
func staging(t *Task) string {
	return filepath.Join(filepath.Dir(diskRoot(t.Local)), ".vela-staging", t.ID)
}

// apply runs one pass of changes as rclone batches, the way rclone bisync
// does: conflicting local files move aside, one copy uploads and one
// downloads, then the removals. Whatever file a batch replaces or removes
// moves to the run's history first, as with rclone's --backup-dir, even
// one that changed after the plan. Downloads land in staging and move in
// by rename as rclone move does, so a file saved during a download moves
// to history too. apply returns the conflicts it left alone because their
// local file changed after the plan.
func (s *Service) apply(ctx context.Context, t *Task, ep endpoint, now Snapshot, changes []Change, run string) ([]string, error) {
	root := diskRoot(t.Local)
	include, err := rules(t.Exclude)
	if err != nil {
		return nil, err
	}
	if id, e := localID(ctx, t.Local); e != nil || id != t.LocalID {
		return nil, errReplaced
	}
	var up, down, removeRemote, removeLocal []string
	var conflicts []Change
	var ops []Operation
	replace := false
	for _, x := range changes {
		p := x.Path
		op := Operation{Run: run, Path: p, Action: x.Action, Local: expected(now.Local, p), Remote: expected(now.Remote, p), Phase: "write"}
		switch x.Action {
		case "up", "removeRemote":
			replace = replace || op.Remote != nil
			if x.Action == "up" {
				up = append(up, p)
			} else {
				removeRemote = append(removeRemote, p)
			}
			if op.Remote != nil {
				op.History = run + "/" + p
			}
		case "down", "removeLocal":
			replace = replace || op.Local != nil
			if x.Action == "down" {
				down = append(down, p)
			} else {
				removeLocal = append(removeLocal, p)
			}
			if op.Local != nil {
				op.History = filepath.Join(filepath.Dir(root), ".vela-history", t.ID, run, filepath.FromSlash(p))
			}
		case "conflict":
			// Keep both versions and replace nothing: the local file moves
			// to the copy's name and uploads unless the rules exclude that
			// name, then the cloud file downloads to the free path. A run
			// that stops between these steps leaves a deletion against a
			// change plus a new file, which the next plan finishes.
			conflicts = append(conflicts, x)
		}
		if e := checkParents(root, p); e != nil {
			return nil, e
		}
		ops = append(ops, op)
	}
	if Mobile && (replace || len(conflicts) > 0) {
		return nil, engine.ErrUnsafe
	}
	toCloud := len(up) > 0 || len(removeRemote) > 0 || len(conflicts) > 0
	if toCloud && ep.marker.ID != "" {
		if m, e := readMarker(ctx, ep.root); e != nil || m != ep.marker {
			return nil, errCloudChanged
		}
	}
	if e := s.journal(t.ID, ops...); e != nil {
		return nil, e
	}
	var late []string
	for _, x := range conflicts {
		e := recheck(ctx, ep.local, x.Path, expected(now.Local, x.Path))
		if errors.Is(e, engine.ErrChanged) {
			late = append(late, x.Path)
			continue
		}
		if e == nil {
			e = renameNew(root, x.Path, x.Copy)
		}
		if e != nil {
			return nil, e
		}
		down = append(down, x.Path)
		if include.Include(x.Copy) {
			up = append(up, x.Copy)
		}
	}
	var remoteHistory, localHistory, stage engine.Folder
	if toCloud {
		if remoteHistory, err = ep.history(ctx, run); err != nil {
			return nil, err
		}
	}
	if len(down) > 0 || len(removeLocal) > 0 {
		dir := filepath.Join(filepath.Dir(root), ".vela-history", t.ID, run)
		if err = secureBackup(dir); err != nil {
			return nil, err
		}
		// A run that replaced nothing here leaves no empty folder.
		defer os.Remove(dir)
		if localHistory, err = ep.disk.Folder(ctx, filepath.ToSlash(dir)); err != nil {
			return nil, err
		}
	}
	if len(down) > 0 {
		dir := filepath.Join(staging(t), run)
		if err = secureBackup(dir); err != nil {
			return nil, err
		}
		if stage, err = ep.disk.Folder(ctx, filepath.ToSlash(dir)); err != nil {
			return nil, err
		}
	}
	if err = engine.Copy(ctx, ep.local, ep.data, up, &remoteHistory); err != nil {
		return nil, err
	}
	// What downloaded moves in even when another download failed, so the
	// next run only fetches the rest.
	err = engine.Copy(ctx, ep.data, stage, down, nil)
	if e := engine.Move(ctx, stage, ep.local, down, &localHistory); err == nil {
		err = e
	}
	if err != nil {
		return nil, err
	}
	if err = engine.Delete(ctx, ep.data, remoteHistory, removeRemote); err != nil {
		return nil, err
	}
	if err = engine.Delete(ctx, ep.local, localHistory, removeLocal); err != nil {
		return nil, err
	}
	return late, ctx.Err()
}

// track publishes how much the run has copied and its speed, from rclone's
// accounting of the run's transfers, five times a second until stop is
// called. The time left is what the run still has to copy at that speed:
// rclone's own estimate covers only the batch that is running.
func (s *Service) track(ctx context.Context, id string) (stop func()) {
	publish := func(p engine.Progress) {
		s.mu.Lock()
		t := s.tasks[id]
		p.Bytes = min(p.Bytes, t.Total)
		var left time.Duration
		if p.Speed > 0 {
			left = time.Duration(float64(t.Total-p.Bytes) / float64(p.Speed) * float64(time.Second))
		}
		changed := t.Done != p.Bytes || t.Rate != p.Speed || t.Left != left
		t.Done, t.Rate, t.Left = p.Bytes, p.Speed, left
		s.mu.Unlock()
		if changed {
			s.changed()
		}
	}
	engine.ResetStats(ctx)
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				publish(engine.Stats(ctx))
			}
		}
	}()
	return func() {
		close(quit)
		<-finished
		publish(engine.Progress{Bytes: engine.Stats(ctx).Bytes})
	}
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
