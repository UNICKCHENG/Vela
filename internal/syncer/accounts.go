package syncer

import (
	"context"
	"errors"
	"path/filepath"
	"slices"

	"vela/internal/engine"
)

type Cloud = engine.Cloud
type client struct{ *engine.Accounts }

var (
	errPrivateRoot  = errors.New("该目录包含 Vela 或 rclone 配置，不能同步")
	ErrConfigLocked = engine.ErrLocked
	missing         = engine.ErrMissing
	wrongPassword   = engine.ErrDecrypt
)

func (s *Service) UnlockConfig(ctx context.Context, password string) ([]Cloud, error) {
	if password == "" || s.c.Test {
		return nil, ErrConfigLocked
	}
	return s.loadClouds(ctx, password)
}

func (s *Service) SetConfigPassword(current, next string) error {
	return s.c.SetPassword(current, next)
}

func (s *Service) AddAccounts(profiles engine.Profiles, source string) error {
	// A selected config may contain credentials for other accounts too.
	// Protect its resolved path before enabling any newly imported connection.
	if source != "" && !Mobile {
		real, err := filepath.EvalSymlinks(source)
		if err != nil || !filepath.IsAbs(real) {
			return engine.ErrConfig
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.protectConfig(real); err != nil {
			return err
		}
	}
	return s.c.Add(profiles)
}

// Call with s.mu held so a new task cannot include a credential file.
func (s *Service) protectConfig(real string) error {
	if slices.Contains(s.sources, real) {
		return nil
	}
	for _, t := range s.tasks {
		if overlap(t.Local, real) {
			return errPrivateRoot
		}
	}
	next := append(s.sources, real)
	if err := s.saveState("sources", next); err != nil {
		return engine.ErrConfig
	}
	s.sources = next
	return nil
}

func (c client) cloud(ctx context.Context, name string) (Cloud, error) {
	all, e := c.List(ctx, "")
	if e != nil {
		return Cloud{}, e
	}
	for _, d := range all {
		if d.Name == name {
			return d, nil
		}
	}
	return Cloud{}, engine.ErrUnsupported
}

func (s *Service) Clouds(ctx context.Context) ([]Cloud, error) { return s.loadClouds(ctx, "") }
func (s *Service) loadClouds(ctx context.Context, pass string) ([]Cloud, error) {
	clouds, err := s.c.List(ctx, pass)
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(clouds))
	for _, c := range clouds {
		active[c.Name] = true
	}
	if pass != "" {
		s.restoreKeys(active)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tasks {
		if active[t.Cloud] || t.State == "run" {
			continue
		}
		t.State = "pause"
		t.Message = engine.ErrUnsupported.Error()
		delete(s.pending, t.ID)
		if s.persist(t) != nil {
			return nil, errors.New("无法写入同步记录")
		}
	}
	return clouds, nil
}

func (s *Service) Folders(ctx context.Context, name, dir string) ([]string, error) {
	if dir != "" && !validPath(dir) {
		return nil, errors.New("目录无效")
	}
	v, e := s.c.Open(ctx, name)
	if e != nil {
		return nil, e
	}
	defer v.Close(ctx)
	rows, e := v.Sub(dir).List(ctx, "", nil)
	if e != nil {
		return nil, e
	}
	var out []string
	for _, r := range rows {
		if r.IsDir && !r.Skip && validPath(r.Path) {
			out = append(out, r.Path)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *Service) Inspect(ctx context.Context, name, dir string) (string, error) {
	if !validPath(dir) {
		return "", errors.New("请选择子目录")
	}
	v, e := s.c.Open(ctx, name)
	if e != nil {
		return "", e
	}
	defer v.Close(ctx)
	m, empty, e := inspect(ctx, v.Sub(dir))
	if errors.Is(e, missing) {
		return "new", nil
	}
	if e != nil {
		return "", e
	}
	if m.Mode != "" {
		return m.Mode, nil
	}
	if empty {
		return "new", nil
	}
	return "plain", nil
}
