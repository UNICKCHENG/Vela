package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rclone/rclone/fs/config/obscure"
)

type Accounts struct {
	File string
	Test bool
	mu   sync.Mutex
	pass string
}

func (a *Accounts) read() (vault, error) {
	if _, err := os.Stat(a.File); os.IsNotExist(err) && !a.Test {
		return vault{profiles: Profiles{}, keys: map[string]string{}}, nil
	}
	return readVault(a.File, a.pass, a.Test)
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
	v, e := a.read()
	return v.profiles.Clouds(), e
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
		return ErrShortPassword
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
	all, e := readVault(a.File, a.pass, false)
	if e != nil {
		return e
	}
	for name, values := range p {
		if !ValidName(name) || !supported(values, false) {
			return ErrConfig
		}
		if all.profiles.hasName(name) {
			return ErrDuplicate
		}
		all.profiles[name] = values
	}
	return all.write(a.File, a.pass)
}

// FolderKey returns the folder password remembered under ref, or "" when there
// is none. Remembered passwords unlock together with the connections.
func (a *Accounts) FolderKey(ref string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pass == "" {
		return "", ErrLocked
	}
	v, e := a.read()
	if e != nil || v.keys[ref] == "" {
		return "", e
	}
	secret, e := obscure.Reveal(v.keys[ref])
	if e != nil {
		return "", ErrConfig
	}
	return secret, nil
}

// SetFolderKey remembers secret under ref, or forgets ref when secret is "".
func (a *Accounts) SetFolderKey(ref, secret string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pass == "" {
		return ErrLocked
	}
	v, e := a.read()
	if e != nil {
		return e
	}
	if secret == "" {
		if _, ok := v.keys[ref]; !ok {
			return nil
		}
		delete(v.keys, ref)
	} else {
		v.keys[ref] = obscure.MustObscure(secret)
	}
	return v.write(a.File, a.pass)
}

func (a *Accounts) Clear() { a.mu.Lock(); a.pass = ""; a.mu.Unlock() }
func (a *Accounts) Open(ctx context.Context, name string) (*Remote, error) {
	a.mu.Lock()
	v, e := a.read()
	a.mu.Unlock()
	if e != nil {
		return nil, e
	}
	p := v.profiles
	m := p[name]
	if m == nil {
		return nil, ErrUnsupported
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
		if err != nil || a.pass == "" || current.profiles[name] == nil || current.profiles[name]["token"] != oldToken {
			return
		}
		current.profiles[name]["token"] = v
		if current.write(a.File, a.pass) == nil {
			oldToken = v
		}
	}
	r, e := connect(ctx, kind, root, m, save)
	if e != nil {
		return nil, e
	}
	if cryptMap != nil {
		r.layer, r.under = cryptMap, prefix
	}
	return r, nil
}
