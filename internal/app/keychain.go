package app

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/l10n"
	"vela/internal/syncer"
)

// The master password can stay in the Keychain so that scheduled syncs resume
// after a restart without a prompt. It also unlocks the remembered folder
// passwords, which the account vault keeps.
const (
	vaultService = "local.vela.sync.vault"
	vaultKey     = "master"
)

// secretStore is the system credential store, or memoryKeychain.
type secretStore interface {
	Get(string) ([]byte, error)
	Set(string, []byte) error
	Delete(string) error
}

// memoryKeychain keeps secrets for one run: the throwaway setup profile and tests.
type memoryKeychain struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (k *memoryKeychain) Get(key string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	return bytes.Clone(v), nil
}

func (k *memoryKeychain) Set(key string, value []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string][]byte{}
	}
	k.m[key] = bytes.Clone(value)
	return nil
}

func (k *memoryKeychain) Delete(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.m, key)
	return nil
}

// unlockRemembered tries the stored master password. A copy the vault rejects is
// deleted, so the next launch asks once instead of failing on every start.
func (a *app) unlockRemembered(ctx context.Context) ([]syncer.Cloud, bool) {
	if a.keychain == nil {
		return nil, false
	}
	stored, err := a.keychain.Get(vaultKey)
	if err != nil || len(stored) == 0 {
		return nil, false
	}
	clouds, err := a.core.UnlockConfig(ctx, string(stored))
	clear(stored)
	if errors.Is(err, syncer.ErrConfigLocked) {
		_ = a.keychain.Delete(vaultKey)
	}
	return clouds, err == nil
}

// keepVaultPassword stores or forgets the master password and reports whether the
// Keychain holds it now. A failed save also drops any older copy.
func (a *app) keepVaultPassword(password string, remember bool) bool {
	if a.keychain == nil {
		return false
	}
	if remember && a.keychain.Set(vaultKey, []byte(password)) == nil {
		return true
	}
	_ = a.keychain.Delete(vaultKey)
	return false
}

// rememberVault records the outcome of keepVaultPassword on the UI thread.
func (a *app) rememberVault(wanted, saved bool) {
	a.remembered.Set(saved)
	if wanted && !saved {
		a.warning.Set(banner{msg: l10n.Message{Key: "keychainFailed"}})
	}
}

func (a *app) vaultKeychainField(remember *ui.Signal[bool]) {
	if a.keychain != nil {
		ui.Checkbox(remember, a.tr("rememberVault"))
	}
}

func (a *app) keychainSetting() {
	on := ui.NewSignal(a.remembered.Peek())
	ui.Row().Style(row, s.Height(50)).Children(func() {
		a.settingName("rememberVault", "infoKeychain")
		ui.Switch(on, "").Label(a.label("rememberVault"))
	})
	ui.Watch(on.Get, func(v, _ bool) {
		switch {
		case v == a.remembered.Peek():
		case v:
			// The vault never hands its password back, so ask for it once.
			a.dialog.Set("rememberVault")
		default:
			a.keepVaultPassword("", false)
			a.remembered.Set(false)
		}
	})
}

func (a *app) rememberVaultForm() {
	c := ui.Current()
	password, notice, busy := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false)
	back := func() { a.dialog.Set("settings") }
	submit := func() {
		pass := password.Peek()
		if busy.Peek() || pass == "" {
			return
		}
		busy.Set(true)
		notice.Set("")
		a.jobs.Add(1)
		go func() {
			defer a.jobs.Done()
			ctx, cancel := context.WithTimeout(a.lifetime, 15*time.Second)
			defer cancel()
			_, err := a.core.UnlockConfig(ctx, pass)
			saved := err == nil && a.keepVaultPassword(pass, true)
			c.Post(func() {
				busy.Set(false)
				switch {
				case err != nil:
					password.Set("")
					notice.Set(a.explain(err))
				case !saved:
					notice.Set(a.tr("keychainFailed"))
				default:
					a.remembered.Set(true)
					back()
				}
			})
		}()
	}
	ui.Row().Style(row).Children(func() {
		icon("lock", 19, blue)
		ui.Text(a.tr("rememberTitle")).Style(title)
	})
	ui.Text(a.tr("rememberHint")).Style(muted)
	ui.TextInput(password).Password(true).Placeholder(a.tr("configPass")).OnSubmit(submit).AutoFocus()
	connectionError(notice)
	ui.Row().Style(row).Children(func() {
		ui.Spacer()
		ui.Button(a.tr("cancel")).OnClick(back)
		ui.PrimaryButton(a.tr("save")).Disabled(func() bool { return busy.Get() || password.Get() == "" }).OnClick(submit)
	})
}
