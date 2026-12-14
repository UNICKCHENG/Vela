package syncer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vela/internal/engine"
)

var review = errors.New("需要核对变更")
var busy = errors.New("任务正在执行或不存在")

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
		return errors.New("请先解锁加密目录")
	}
	if p := s.pending[id]; approval != "" && (p.Digest != approval || len(p.Conflicts) > 0) {
		return review
	}
	delete(s.pending, id)
	// A job belongs to the desktop session, independent of the short-lived UI request.
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel[id] = cancel
	t.State = "run"
	t.Message = "正在检查目录"
	t.Done = 0
	t.Total = 0
	if err := s.persist(t); err != nil {
		cancel()
		delete(s.cancel, id)
		t.State = "error"
		return errors.New("无法写入同步记录")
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
	t.State = "ok"
	t.Message = "校验完成"
	t.Done = t.Total
	if err != nil {
		t.State = "error"
		t.Message = err.Error()
		if errors.Is(err, context.Canceled) {
			t.State = "pause"
			t.Message = "已暂停"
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
		finished := time.Now()
		t.Updated = finished.Unix()
		t.recordChanges(finished, len(p.Changes))
		if keyFailed {
			t.Message = "同步已完成，但未能将密码保存到钥匙串。"
		}
		if t.Frequency == "仅执行一次" {
			t.State = "pause"
		}
	}
	if t.State != "review" {
		msg := t.Message
		if err == nil && !keyFailed {
			msg = fmt.Sprintf("已校验 %d 项变更", len(p.Changes))
		}
		t.History = append([]Event{{time.Now().Unix(), t.Name, msg}}, t.History[:min(len(t.History), 29)]...)
	}
	if e := s.persist(&t); e != nil {
		t.State = "error"
		t.Message = "同步记录保存失败，请检查磁盘"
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
	interrupted := s.interrupted(t.ID)
	ep, err := s.c.open(ctx, t.Spec, secret, t.Marker)
	if err != nil {
		return empty, err
	}
	defer ep.root.Close(ctx)
	p, now, err := ep.plan(ctx, t, secret)
	if err != nil {
		return empty, err
	}
	// Every first transfer, removal or unexpected overwrite requires a matching fresh plan.
	if len(p.Conflicts) > 0 || ((Mobile || interrupted || t.Base == nil || p.Risk || approval != "") && p.Digest != approval) {
		return p, review
	}
	if ep.create {
		// A previously download-only folder can have a baseline without
		// a marker. open has already rejected missing or replaced known markers.
		if t.Base != nil && (t.Marker.ID != "" || t.Crypt != "") {
			return p, errors.New("目录标识丢失，已停止")
		}
		if err = s.journal(t.ID, Operation{Run: run, Phase: "initialize", Action: "marker", Path: ".vela.json"}); err != nil {
			return p, err
		}
		markerID := randomID()
		if err = ep.initialize(ctx, markerID); err != nil {
			return p, err
		}
		ep.marker.ID = markerID
		ep.create = false
	}
	t.Marker = ep.marker
	t.Total = p.Total
	s.mu.Lock()
	current := s.tasks[t.ID]
	current.Marker = t.Marker
	current.Total = t.Total
	current.Locked = false
	current.Message = "正在传输并校验"
	err = s.persist(current)
	s.mu.Unlock()
	if err != nil {
		return p, errors.New("无法保存目录标识")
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
	if !consistent(now, after, p) {
		return p, errors.New("传输期间目录有变动，未更新基线，请重新检查")
	}
	var verified []string
	for _, x := range p.Changes {
		if x.Action == "up" || x.Action == "down" {
			verified = append(verified, x.Path)
		}
	}
	if len(verified) > 0 {
		s.mu.Lock()
		current.Message = "正在校验内容"
		current.Done = t.Total
		s.mu.Unlock()
		s.changed()
		if e := verify(ctx, ep.local, ep.data, verified); e != nil {
			return p, errors.New("内容校验未通过，已保留上次同步记录")
		}
	}
	if ctx.Err() != nil {
		return p, ctx.Err()
	}
	t.Base = &after
	return p, nil
}

func consistent(before, after Snapshot, p Plan) bool {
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
		case "removeLocal":
			delete(before.Local, x.Path)
		case "removeRemote":
			delete(before.Remote, x.Path)
		}
	}
	return digest(before) == digest(after)
}

func (ep endpoint) plan(ctx context.Context, t *Task, secret string) (p Plan, now Snapshot, err error) {
	if t.Crypt != "" && ep.create && len([]rune(secret)) < 12 {
		return Plan{}, now, errors.New("新密码至少需要 12 个字符")
	}
	t.Locked = false
	now, err = ep.snapshot(ctx, *t)
	if err != nil {
		return Plan{}, now, err
	}
	if t.Crypt != "" && ep.create && len(now.Local) == 0 {
		return Plan{}, now, errors.New("加密新目录需要至少一个本地文件")
	}
	if t.FromCloud && t.Base == nil && t.Marker.ID == "" && len(now.Remote) == 0 {
		return Plan{}, now, errors.New("未找到云端文件，请选择已有数据的文件夹。")
	}
	base := t.Base
	// A persisted marker means this task already passed the initial empty-side check.
	// After an interrupted first run either side may have a verified subset.
	if base == nil && t.Marker.ID != "" && t.Direction == "both" {
		base = &Snapshot{}
	}
	p, err = compare(t.Spec, base, now)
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
				return Plan{}, now, errors.New("移动端暂不覆盖文件，请先处理同名文件。")
			}
			p.Total -= x.Size
		}
		p.Changes = additions
	}
	if len(p.Conflicts) > 0 {
		identical := true
		for _, name := range p.Conflicts {
			x, l := now.Local[name]
			y, r := now.Remote[name]
			if !l || !r || x.Size != y.Size {
				identical = false
				break
			}
		}
		if identical {
			checkErr := verify(ctx, ep.local, ep.data, p.Conflicts)
			if checkErr == nil {
				p.Conflicts = nil
			}
		}
	}
	p.Digest = digest([]any{p.Digest, ep.marker, ep.create})
	return p, now, nil
}
