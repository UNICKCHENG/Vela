package syncer

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vela/internal/engine"
	"vela/internal/l10n"
)

func (s *Service) Start(id, secret, approval string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.startLocked(id, secret, approval)
}

func (s *Service) startLocked(id, secret, approval string) error {
	select {
	case <-s.quit:
		return busy
	default:
	}
	t := s.tasks[id]
	if t == nil || s.cancel[id] != nil {
		return busy
	}
	if t.Crypt != "" && secret != "" {
		s.secrets[id] = secret
	}
	if t.Crypt != "" && s.secrets[id] == "" {
		return errUnlockFirst
	}
	if p := s.pending[id]; approval != "" && p.Digest != approval {
		return review
	}
	delete(s.pending, id)
	// A job belongs to the desktop session, independent of the short-lived UI request.
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel[id] = cancel
	t.State = "run"
	t.Message = checking
	t.Done = 0
	t.Total = 0
	if err := s.persist(t); err != nil {
		cancel()
		delete(s.cancel, id)
		t.State = "error"
		return errWriteState
	}
	s.jobs.Add(1)
	go s.worker(ctx, *t, s.secrets[id], approval)
	return nil
}

func (s *Service) worker(ctx context.Context, t Task, secret, approval string) {
	defer s.jobs.Done()
	defer s.changed()
	s.changed()
	renew := t.Locked
	var p Plan
	var err error
	select {
	case s.writer <- struct{}{}:
		p, err = s.execute(ctx, &t, secret, approval)
		<-s.writer
	case <-ctx.Done():
		err = ctx.Err()
	}
	oldRef := t.KeyRef
	keyFailed := err == nil && !s.saveFolderKey(&t, secret, renew)
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel[t.ID]()
	delete(s.cancel, t.ID)
	t.Attempted = time.Now().Unix()
	t.State = "ok"
	t.Message = verified
	t.Done = t.Total
	if err != nil {
		t.State = "error"
		t.Message = l10n.Of(err)
		if errors.Is(err, context.Canceled) {
			t.State = "pause"
			t.Message = paused
		}
		if errors.Is(err, review) {
			t.State = "review"
			s.pending[t.ID] = p
		}
		// A transient listing or transfer error does not invalidate an unlocked session.
		if t.Crypt != "" && t.State == "error" && (t.Locked || errors.Is(err, wrongPassword) || t.Marker.ID == "") {
			delete(s.secrets, t.ID)
			t.Locked = true
		}
	} else {
		t.Updated = time.Now().Unix()
		if keyFailed {
			t.Message = keyNotSaved
		}
		if t.Frequency == Once {
			t.State = "pause"
		}
	}
	if t.State == "error" {
		t.Failures++
	} else {
		t.Failures = 0
	}
	// A run that made a plan reports what it left out.
	if p.Digest != "" {
		t.Skipped = nil
		if len(p.Skipped) > 0 {
			t.Skipped = &Skips{Paths: p.Skipped}
		}
	}
	if t.State != "review" {
		msg := t.Message
		if err == nil && !keyFailed {
			msg = verifiedChanges.Count(len(p.Changes))
		}
		t.History = append([]Event{{time.Now().Unix(), t.Name, msg}}, t.History[:min(len(t.History), 29)]...)
	}
	if e := s.persist(&t); e != nil {
		t.State = "error"
		t.Message = saveFailed
		t.Base = s.tasks[t.ID].Base
		if oldRef != t.KeyRef {
			s.dropKeyLocked(t.KeyRef)
			t.KeyRef = oldRef
		}
	} else if err == nil {
		if t.KeyRef != oldRef {
			s.dropKeyLocked(oldRef)
		}
		_ = os.Remove(filepath.Join(s.home, t.ID+".pending"))
	}
	s.tasks[t.ID] = &t
	s.wakeScheduler()
}

func (s *Service) execute(ctx context.Context, t *Task, secret, approval string) (Plan, error) {
	var empty Plan
	run := time.Now().Format("20060102-150405") + "-" + randomID()[:12]
	ctx = engine.Scope(ctx, run)
	defer engine.EndScope(ctx)
	ep, err := s.c.open(ctx, t.Spec, secret, t.Marker)
	if err != nil {
		return empty, err
	}
	defer ep.close()
	label := s.conflictLabel()
	p, now, err := ep.plan(ctx, t, secret, label)
	if err != nil {
		return empty, err
	}
	// A first run, a mass removal or an unexpected overwrite requires a
	// matching fresh plan. A run after a stopped one plans from the files
	// it finds, so the journal it left needs no review.
	if (Mobile || t.Base == nil || p.Risk || approval != "") && p.Digest != approval {
		return p, review
	}
	if ep.create {
		// A previously download-only folder can have a baseline without
		// a marker. open has already rejected missing or replaced known markers.
		if t.Base != nil && (t.Marker.ID != "" || t.Crypt != "") {
			return p, errLostID
		}
		if err = s.journal(t.ID, Operation{Run: run, Phase: "initialize", Action: "marker", Path: markerName}); err != nil {
			return p, err
		}
		if err = ep.initialize(ctx, randomID()); err != nil {
			return p, err
		}
	}
	t.Marker = ep.marker
	t.Total = p.Total
	s.mu.Lock()
	current := s.tasks[t.ID]
	current.Marker = t.Marker
	current.Total = t.Total
	current.Locked = false
	current.Message = transferring
	err = s.persist(current)
	s.mu.Unlock()
	if err != nil {
		return p, errSaveID
	}
	s.changed()
	if len(p.Changes) == 0 {
		t.Base = &now
		return p, nil
	}
	if err = checkLocal(ctx, *t); err != nil {
		return p, err
	}
	include, err := rules(t.Exclude)
	if err != nil {
		return p, err
	}
	// Every writing run starts and ends without staged downloads. One that
	// stopped may have left some, which are fetched again.
	if err = os.RemoveAll(staging(t)); err != nil {
		return p, errHistoryDir
	}
	defer func() {
		_ = os.RemoveAll(staging(t))
		_ = os.Remove(filepath.Dir(staging(t)))
	}()
	defer s.track(ctx, t.ID)()
	// A conflict whose local file changed after the plan is left as it is.
	// The next pass plans it again, with what the earlier passes did
	// recorded.
	changes := p.Changes
	for pass := 1; ; pass++ {
		late, err := s.apply(ctx, t, ep, now, changes, run)
		if err != nil {
			return p, err
		}
		if err = s.journal(t.ID, Operation{Run: run, Phase: "verify", History: run}); err != nil {
			return p, err
		}
		// Each transfer was checked against the backend's size and stored
		// hash as it ran. Only the planned paths may have changed since
		// the plan.
		after, err := ep.snapshot(ctx, *t)
		if err != nil {
			return p, err
		}
		if len(late) == 0 && consistent(now, after, changes, include.Include) {
			t.Base = &after
			return p, ctx.Err()
		}
		if len(late) == 0 || Mobile || pass == 3 {
			return p, errChanged
		}
		next, err := ep.followUp(ctx, t, now, after, changes, late, label, include.Include)
		if err != nil {
			return p, err
		}
		if next.Risk {
			return p, errChanged
		}
		p.Changes = append(p.Changes, next.Changes...)
		now, changes = after, next.Changes
		s.mu.Lock()
		s.tasks[t.ID].Total += next.Total
		s.mu.Unlock()
	}
}

// landed applies changes to a copy of before the way a run should have,
// with the records of the files the run wrote taken from after. It lists
// the changes whose result after does not show.
func landed(before, after Snapshot, changes []Change, include func(string) bool) (Snapshot, map[string]bool) {
	want := Snapshot{Local: maps.Clone(before.Local), Remote: maps.Clone(before.Remote)}
	missed := map[string]bool{}
	for _, x := range changes {
		switch x.Action {
		case "up":
			v, ok := after.Remote[x.Path]
			if !ok || v.Size != x.Size {
				missed[x.Path] = true
				continue
			}
			want.Remote[x.Path] = v
		case "down":
			v, ok := after.Local[x.Path]
			if !ok || v.Size != x.Size {
				missed[x.Path] = true
				continue
			}
			want.Local[x.Path] = v
		case "conflict":
			got, ok := after.Local[x.Path]
			if !ok || got.Size != before.Remote[x.Path].Size {
				missed[x.Path] = true
				continue
			}
			// A conflict copy the rules exclude stays on this device, so
			// neither snapshot lists it.
			if include(x.Copy) {
				mine, okLocal := after.Local[x.Copy]
				sent, okRemote := after.Remote[x.Copy]
				size := before.Local[x.Path].Size
				if !okLocal || !okRemote || mine.Size != size || sent.Size != size {
					missed[x.Path] = true
					continue
				}
				want.Local[x.Copy], want.Remote[x.Copy] = mine, sent
			}
			want.Local[x.Path] = got
		case "removeLocal":
			delete(want.Local, x.Path)
		case "removeRemote":
			delete(want.Remote, x.Path)
		}
	}
	return want, missed
}

// consistent reports whether only the planned paths changed, each as
// planned.
func consistent(before, after Snapshot, changes []Change, include func(string) bool) bool {
	want, missed := landed(before, after, changes, include)
	return len(missed) == 0 && digest(want) == digest(after)
}

// followUp plans again from what a pass left: every change that landed is
// recorded as synced, and every other path keeps its last synced record,
// so a late path, one the pass left alone, and a file changed during the
// pass all show as changes against it.
func (ep endpoint) followUp(ctx context.Context, t *Task, before, after Snapshot, changes []Change, late []string, label string, include func(string) bool) (Plan, error) {
	base := Snapshot{Local: Tree{}, Remote: Tree{}}
	if t.Base != nil {
		base = Snapshot{Local: maps.Clone(t.Base.Local), Remote: maps.Clone(t.Base.Remote)}
	}
	want, missed := landed(before, after, changes, include)
	for _, p := range late {
		missed[p] = true
	}
	for _, x := range changes {
		if missed[x.Path] {
			continue
		}
		for _, k := range []string{x.Path, x.Copy} {
			for _, side := range []struct{ base, want Tree }{{base.Local, want.Local}, {base.Remote, want.Remote}} {
				if f, ok := side.want[k]; ok {
					side.base[k] = f
				} else {
					delete(side.base, k)
				}
			}
		}
	}
	p, err := compare(t.Spec, &base, after, label, ep.exists(ctx, t))
	if err != nil {
		return Plan{}, err
	}
	return ep.refine(ctx, after, p)
}

func (ep endpoint) plan(ctx context.Context, t *Task, secret, label string) (p Plan, now Snapshot, err error) {
	if t.Crypt != "" && ep.create && len([]rune(secret)) < 12 {
		return Plan{}, now, engine.ErrShortPassword
	}
	t.Locked = false
	now, err = ep.snapshot(ctx, *t)
	if err != nil {
		return Plan{}, now, err
	}
	if t.Crypt != "" && ep.create && len(now.Local) == 0 {
		return Plan{}, now, errEncryptEmpty
	}
	if t.FromCloud && t.Base == nil && t.Marker.ID == "" && len(now.Remote) == 0 {
		return Plan{}, now, errNoCloudFiles
	}
	base := t.Base
	// A persisted marker means this task already passed the initial empty-side check.
	// After an interrupted first run either side may have a verified subset.
	if base == nil && t.Marker.ID != "" && t.Direction == "both" {
		base = &Snapshot{}
	}
	p, err = compare(t.Spec, base, now, label, ep.exists(ctx, t))
	if err != nil {
		return Plan{}, now, err
	}
	if p, err = ep.refine(ctx, now, p); err != nil {
		return Plan{}, now, err
	}
	p.Digest = digest([]any{p.Digest, ep.marker, ep.create})
	return p, now, nil
}

// exists reports whether a name is stored on either side, including files
// the rules leave out of the trees.
func (ep endpoint) exists(ctx context.Context, t *Task) func(string) bool {
	root := diskRoot(t.Local)
	return func(name string) bool {
		if root != "" {
			if _, e := os.Lstat(filepath.Join(root, filepath.FromSlash(name))); !errors.Is(e, fs.ErrNotExist) {
				return true
			}
		}
		_, e := ep.data.Stat(ctx, name)
		return !errors.Is(e, missing)
	}
}

// refine keeps a mobile plan to additions, and records content that is
// the same on both sides instead of copying it.
func (ep endpoint) refine(ctx context.Context, now Snapshot, p Plan) (Plan, error) {
	if Mobile {
		var additions []Change
		for _, x := range p.Changes {
			if strings.HasPrefix(x.Action, "remove") {
				return Plan{}, engine.ErrUnsafe
			}
			if !x.Replace {
				additions = append(additions, x)
				continue
			}
			if verify(ctx, ep.local, ep.data, []string{x.Path}) != nil {
				return Plan{}, errMobileReplace
			}
			p.Total -= x.Size
		}
		p.Changes = additions
	}
	changes := p.Changes[:0]
	for _, x := range p.Changes {
		if x.Action == "conflict" && now.Local[x.Path].Size == now.Remote[x.Path].Size {
			e := verify(ctx, ep.local, ep.data, []string{x.Path})
			if e == nil {
				p.Total -= x.Size
				continue
			}
			if !errors.Is(e, engine.ErrChanged) {
				return Plan{}, e
			}
		}
		changes = append(changes, x)
	}
	p.Changes = changes
	return p, nil
}
