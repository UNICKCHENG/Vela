package syncer

import (
	"context"
	"errors"
	"strings"

	"vela/internal/engine"
)

// A preview belongs to a specific version of the task. Until confirmation
// neither the saved task nor the scheduler sees the proposed settings.
type Revision struct {
	original *Task
	before   Status
	next     Task
	secret   string
	plan     Plan
}

func (r *Revision) Status() Status { return r.next.Status }
func (r *Revision) Plan() Plan     { return r.plan }

func (s *Service) PreviewEdit(ctx context.Context, id string, spec Spec, password string) (*Revision, error) {
	s.mu.Lock()
	t := s.tasks[id]
	if t == nil || s.cancel[id] != nil {
		s.mu.Unlock()
		return nil, busy
	}
	r := &Revision{original: t, before: t.Status, next: *t, secret: s.secrets[id]}
	err := s.checkRoots(spec, id)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	old := r.before
	remoteChanged := old.Cloud != spec.Cloud || old.Remote != spec.Remote
	relink := remoteChanged || spec.Local != old.Local
	if (remoteChanged && strings.EqualFold(old.Cloud, spec.Cloud) && overlap(old.Remote, spec.Remote)) ||
		(old.Local != spec.Local && overlap(old.Local, spec.Local)) {
		return nil, errors.New("目录与已有任务重叠")
	}
	if !remoteChanged && spec.Crypt != old.Crypt {
		return nil, errors.New("如需更改加密方式，请选择新的空云端文件夹。原文件会保留。")
	}
	if relink && s.interrupted(id) {
		return nil, errors.New("上次任务未完成，请重新检查")
	}
	local, err := s.prepare(ctx, spec, relink)
	if err != nil {
		return nil, err
	}
	if old.Local == spec.Local && local != r.next.LocalID {
		return nil, errors.New("本地目录已替换或无法访问")
	}
	if remoteChanged {
		r.next.Marker = marker{}
	}
	if remoteChanged || old.Locked {
		r.secret = password
		r.next.KeyRef = ""
	}
	if spec.Crypt == "" {
		spec.Remember = false
		r.secret = ""
	}
	if !spec.Remember {
		r.next.KeyRef = ""
	}
	if relink {
		r.next.Base = nil
		r.next.Updated = 0
	} else if old.Direction != spec.Direction || old.Mirror != spec.Mirror {
		// Keep verified pairs. Reconsider one-sided files under the new
		// direction instead of treating them as deletions or skipping them.
		if base := r.next.Base; base != nil {
			paired := &Snapshot{Local: Tree{}, Remote: Tree{}}
			for name, l := range base.Local {
				if r, ok := base.Remote[name]; ok {
					paired.Local[name] = l
					paired.Remote[name] = r
				}
			}
			r.next.Base = paired
		}
	}
	r.next.Spec = spec
	r.next.LocalID = local
	ctx = engine.Scope(ctx, randomID())
	ep, err := s.c.open(ctx, spec, r.secret, r.next.Marker)
	if err != nil {
		return nil, err
	}
	defer ep.root.Close(ctx)
	r.plan, _, err = ep.plan(ctx, &r.next, r.secret)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Service) ApplyEdit(r *Revision) error {
	id := r.before.ID
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tasks[id] != r.original || s.cancel[id] != nil || r.original.Status != r.before {
		return busy
	}
	if len(r.plan.Conflicts) > 0 {
		return review
	}
	if err := s.checkRoots(r.next.Spec, id); err != nil {
		return err
	}
	prevSecret, prevPlan := s.secrets[id], s.pending[id]
	next := r.next
	s.tasks[id] = &next
	s.secrets[id] = r.secret
	s.pending[id] = r.plan
	// Start persists the revision, then recomputes the plan before any write.
	if err := s.startLocked(id, "", r.plan.Digest); err != nil {
		s.tasks[id] = r.original
		s.secrets[id] = prevSecret
		s.pending[id] = prevPlan
		return err
	}
	if r.before.KeyRef != next.KeyRef {
		s.dropKeyLocked(r.before.KeyRef)
	}
	return nil
}
