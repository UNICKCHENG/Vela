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
	ep, err := s.c.open(ctx, t.Spec, secret, t.Marker)
	if err != nil {
		return empty, err
	}
	defer ep.root.Close(ctx)
	ep.writer = true
	p, now, err := ep.plan(ctx, t, secret, s.conflictLabel())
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
	if err = s.apply(ctx, t, ep, now, p, run); err != nil {
		return p, err
	}
	if err = s.journal(t.ID, Operation{Run: run, Phase: "verify", History: run}); err != nil {
		return p, err
	}
	after, err := ep.snapshot(ctx, *t)
	if err != nil {
		return p, err
	}
	// Each transfer was checked against the backend's size and stored hash
	// as it ran. Only the planned paths may have changed since the plan.
	include, err := rules(t.Exclude)
	if err != nil {
		return p, err
	}
	if !consistent(now, after, p, include) {
		return p, errChanged
	}
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	t.Base = &after
	return p, nil
}

// A conflict copy the rules exclude stays on this device, so neither
// snapshot lists it.
func consistent(before, after Snapshot, p Plan, include func(string) bool) bool {
	// Only accept changes to the exact destination paths that were in the plan.
	for _, x := range p.Changes {
		switch x.Action {
		case "up":
			v, ok := after.Remote[x.Path]
			if !ok || v.Size != x.Size {
				return false
			}
			before.Remote[x.Path] = v
		case "down":
			v, ok := after.Local[x.Path]
			if !ok || v.Size != x.Size {
				return false
			}
			before.Local[x.Path] = v
		case "conflict":
			got, ok := after.Local[x.Path]
			if !ok || got.Size != before.Remote[x.Path].Size {
				return false
			}
			if include(x.Copy) {
				mine, okLocal := after.Local[x.Copy]
				sent, okRemote := after.Remote[x.Copy]
				size := before.Local[x.Path].Size
				if !okLocal || !okRemote || mine.Size != size || sent.Size != size {
					return false
				}
				before.Local[x.Copy], before.Remote[x.Copy] = mine, sent
			}
			before.Local[x.Path] = got
		case "removeLocal":
			delete(before.Local, x.Path)
		case "removeRemote":
			delete(before.Remote, x.Path)
		}
	}
	return digest(before) == digest(after)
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
	root := diskRoot(t.Local)
	exists := func(name string) bool {
		if root != "" {
			if _, e := os.Lstat(filepath.Join(root, filepath.FromSlash(name))); !errors.Is(e, fs.ErrNotExist) {
				return true
			}
		}
		_, e := ep.data.Stat(ctx, name)
		return !errors.Is(e, missing)
	}
	p, err = compare(t.Spec, base, now, label, exists)
	if err != nil {
		return Plan{}, now, err
	}
	if Mobile {
		var additions []Change
		for _, x := range p.Changes {
			if strings.HasPrefix(x.Action, "remove") {
				return Plan{}, now, engine.ErrUnsafe
			}
			if !x.Replace {
				additions = append(additions, x)
				continue
			}
			if verify(ctx, ep.local, ep.data, []string{x.Path}) != nil {
				return Plan{}, now, errMobileReplace
			}
			p.Total -= x.Size
		}
		p.Changes = additions
	}
	// Content that is the same on both sides is recorded, not copied.
	changes := p.Changes[:0]
	for _, x := range p.Changes {
		if x.Action == "conflict" && now.Local[x.Path].Size == now.Remote[x.Path].Size {
			e := verify(ctx, ep.local, ep.data, []string{x.Path})
			if e == nil {
				p.Total -= x.Size
				continue
			}
			if !errors.Is(e, engine.ErrChanged) {
				return Plan{}, now, e
			}
		}
		changes = append(changes, x)
	}
	p.Changes = changes
	p.Digest = digest([]any{p.Digest, ep.marker, ep.create})
	return p, now, nil
}
