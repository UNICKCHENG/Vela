package syncer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (s *Service) prepare(ctx context.Context, spec Spec, initial bool) (string, error) {
	if e := validate(spec); e != nil {
		return "", e
	}
	if !validFrequency(spec.Frequency) {
		return "", invalidMinutes
	}
	cloud, err := s.c.cloud(ctx, spec.Cloud)
	if err != nil {
		return "", err
	}
	if cloud.Type == "crypt" && spec.Crypt != "" {
		return "", errors.New("此连接已启用 rclone crypt，无需再次加密。")
	}
	if cloud.Type == "s3" && !strings.Contains(spec.Remote, "/") {
		return "", errors.New("请选择存储桶内的子目录")
	}
	local, err := prepareLocal(ctx, spec.Local)
	if err != nil {
		return "", err
	}
	if initial && spec.FromCloud && spec.Direction == "both" {
		// A new Mac may have only Finder metadata in its destination.
		entries, err := os.ReadDir(spec.Local)
		if err != nil {
			return "", errors.New("本地目录不可用")
		}
		for _, entry := range entries {
			if entry.Name() != ".DS_Store" {
				return "", errors.New("首次关联双向同步时，请选择本地空文件夹。")
			}
		}
	}
	return local, nil
}

func (s *Service) Add(ctx context.Context, spec Spec, secret string) (string, error) {
	local, err := s.prepare(ctx, spec, true)
	if err != nil {
		return "", err
	}
	if spec.Name == "" {
		spec.Name = filepath.Base(spec.Local)
	}
	if spec.Crypt == "" {
		secret = ""
	}
	t := &Task{Status: Status{Spec: spec, ID: randomID(), State: "pause"}, LocalID: local}
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.quit:
		return "", busy
	default:
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err = s.checkRoots(spec, ""); err != nil {
		return "", err
	}
	if err = s.persist(t); err != nil {
		return "", errors.New("无法保存任务")
	}
	s.tasks[t.ID] = t
	s.secrets[t.ID] = secret
	return t.ID, nil
}

func (s *Service) Plan(id string) Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending[id]
}

func (s *Service) Pause(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	if t == nil {
		return busy
	}
	if stop := s.cancel[id]; stop != nil {
		stop()
		return nil
	}
	t.State = "pause"
	s.wakeScheduler()
	return s.persist(t)
}

func (s *Service) Edit(id, name, freq string) error {
	if Mobile && freq != "手动" {
		return invalidMinutes
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tasks[id]
	if t == nil || s.cancel[id] != nil {
		return busy
	}
	if !validFrequency(freq) {
		return invalidMinutes
	}
	edited := *t
	if name != "" {
		edited.Name = name
	}
	edited.Frequency = freq
	if err := s.persist(&edited); err != nil {
		return err
	}
	*t = edited
	s.wakeScheduler()
	return nil
}

func (s *Service) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tasks[id] == nil || s.cancel[id] != nil {
		return errors.New("请等待任务停止")
	}
	if err := os.Remove(filepath.Join(s.home, id+".json")); err != nil {
		return errors.New("无法移除任务")
	}
	_ = os.Remove(filepath.Join(s.home, id+".pending"))
	s.dropKeyLocked(s.tasks[id].KeyRef)
	delete(s.tasks, id)
	delete(s.secrets, id)
	delete(s.pending, id)
	s.wakeScheduler()
	return nil
}
