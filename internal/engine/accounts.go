package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type Accounts struct {
	File string
	Test bool
	mu   sync.Mutex
	pass string
}

func (a *Accounts) read() (Profiles, error) {
	if _, err := os.Stat(a.File); os.IsNotExist(err) && !a.Test {
		return Profiles{}, nil
	}
	return ReadProfiles(a.File, a.pass, a.Test)
}

func (a *Accounts) List(ctx context.Context, pass string) ([]Cloud, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if pass != "" {
		p, e := ReadProfiles(a.File, pass, a.Test)
		if e != nil {
			return nil, e
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a.pass = pass
		return p.Clouds(), nil
	}
	p, e := a.read()
	return p.Clouds(), e
}

// SetPassword creates an empty encrypted store or re-encrypts the unlocked
// store. Serialize with OAuth token refreshes and switch keys only after save.
func (a *Accounts) SetPassword(current, next string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Test {
		return ErrUnsupported
	}
	if len([]rune(next)) < 12 || strings.TrimSpace(next) == "" {
		return errors.New("新密码至少需要 12 个字符")
	}
	var data []byte
	if current == "" {
		if _, err := os.Lstat(a.File); !os.IsNotExist(err) || a.pass != "" {
			return ErrLocked
		}
	} else {
		if a.pass == "" || key(current) != key(a.pass) {
			return ErrLocked
		}
		var err error
		data, err = readConfig(a.File, current)
		if err != nil {
			return err
		}
	}
	if err := writeConfig(a.File, encryptConfig(data, next)); err != nil {
		return err
	}
	a.pass = next
	return nil
}

func (a *Accounts) Add(p Profiles) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.Test || len(p) == 0 {
		return ErrUnsupported
	}
	if a.pass == "" {
		return ErrLocked
	}
	all, e := ReadProfiles(a.File, a.pass, false)
	if e != nil {
		return e
	}
	for name, values := range p {
		if !ValidName(name) || !supported(values, false) {
			return ErrConfig
		}
		if all.hasName(name) {
			return ErrDuplicate
		}
		all[name] = values
	}
	return all.Write(a.File, a.pass)
}

func (a *Accounts) Clear() { a.mu.Lock(); a.pass = ""; a.mu.Unlock() }
func (a *Accounts) Open(ctx context.Context, name string) (Volume, error) {
	a.mu.Lock()
	p, e := a.read()
	a.mu.Unlock()
	if e != nil {
		return Volume{}, e
	}
	m := p[name]
	if m == nil {
		return Volume{}, ErrUnsupported
	}
	var cryptMap map[string]string
	var prefix string
	if m["type"] == "crypt" {
		cryptMap = m
		name, prefix, _ = strings.Cut(m["remote"], ":")
		m = p[name]
	}
	kind := m["type"]
	root := ""
	if kind == "alias" && a.Test {
		kind = "local"
		root = filepath.ToSlash(m["remote"])
	}
	if kind == "drive" {
		m["skip_gdocs"] = "true"
	}
	oldToken := m["token"]
	save := func(k, v string) {
		if k != "token" || v == "" {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		current, err := a.read()
		if err != nil || a.pass == "" || current[name] == nil || current[name]["token"] != oldToken {
			return
		}
		current[name]["token"] = v
		if current.Write(a.File, a.pass) == nil {
			oldToken = v
		}
	}
	v, e := connect(ctx, kind, root, m, save)
	if e != nil {
		return Volume{}, e
	}
	if cryptMap != nil {
		wrapped, err := v.Sub(prefix).wrapped(cryptMap)
		if err != nil {
			v.Close(ctx)
		}
		return wrapped, err
	}
	return v, nil
}
