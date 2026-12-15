package app

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

// A remembered master password unlocks the connections at launch so scheduled
// syncs resume. A copy the vault rejects is deleted and Vela asks instead.
func TestRememberedVault(t *testing.T) {
	const pass = "fixture vault password"
	home := t.TempDir()
	config := filepath.Join(home, "accounts.conf")
	if err := (engine.Profiles{"Photos": {"type": "drive"}}).Write(config, pass); err != nil {
		t.Fatal(err)
	}
	stored := func(keys *memoryKeychain) (string, bool) {
		v, err := keys.Get(vaultKey)
		return string(v), !errors.Is(err, mygo.ErrSecretNotFound)
	}
	launch := func(t *testing.T, keys *memoryKeychain) (*app, *ui.Tester) {
		s, err := syncer.New(config, filepath.Join(home, "state"))
		if err != nil {
			t.Fatal(err)
		}
		a := newApp(s)
		a.keychain = keys
		a.chooseLanguage("en")
		tt := ui.NewTester(a.view, 930, 620)
		t.Cleanup(func() { tt.Close(); a.jobs.Wait(); s.Close() })
		return a, tt
	}
	wait := func(t *testing.T, tt *ui.Tester, label string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !tt.HasExactText(label); {
			if time.Now().After(deadline) {
				t.Fatalf("missing %q: %q", label, tt.Texts())
			}
			time.Sleep(10 * time.Millisecond)
			tt.Advance(100 * time.Millisecond)
		}
		tt.Advance(300 * time.Millisecond)
	}
	click := func(t *testing.T, tt *ui.Tester, label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(300 * time.Millisecond)
	}

	t.Run("unlocks at launch", func(t *testing.T) {
		keys := &memoryKeychain{}
		_ = keys.Set(vaultKey, []byte(pass))
		a, tt := launch(t, keys)
		wait(t, tt, "Photos")
		if !a.scheduled || !a.remembered.Peek() || a.dialog.Peek() != "" {
			t.Fatal("remembered password did not resume sync", a.dialog.Peek())
		}
	})

	t.Run("rejected copy is deleted", func(t *testing.T) {
		keys := &memoryKeychain{}
		_ = keys.Set(vaultKey, []byte("an older vault password"))
		a, tt := launch(t, keys)
		wait(t, tt, a.tr("unlockConfig"))
		if _, ok := stored(keys); ok || a.scheduled || a.remembered.Peek() {
			t.Fatal("kept a rejected master password")
		}
		if !tt.Checked(a.tr("rememberVault")) {
			t.Fatal("Keychain is not the default")
		}
		capture(t, "unlock-keychain", tt.Image)
		tt.Type(pass)
		click(t, tt, a.tr("unlock"))
		wait(t, tt, "Photos")
		if v, _ := stored(keys); v != pass || !a.remembered.Peek() || !a.scheduled {
			t.Fatal("unlock did not remember the password")
		}

		// Settings can forget it, and remembering again asks for the password.
		click(t, tt, a.tr("settings"))
		capture(t, "settings-keychain", tt.Image)
		click(t, tt, a.tr("rememberVault"))
		if _, ok := stored(keys); ok || a.remembered.Peek() {
			t.Fatal("turning the setting off kept the password")
		}
		click(t, tt, a.tr("rememberVault"))
		wait(t, tt, a.tr("rememberTitle"))
		tt.Type("not the vault password")
		click(t, tt, a.tr("save"))
		wait(t, tt, a.tr("configWrong"))
		if _, ok := stored(keys); ok {
			t.Fatal("stored an unverified password")
		}
		capture(t, "remember-vault", tt.Image)
		if err := tt.Focus(a.tr("configPass")); err != nil {
			t.Fatal(err)
		}
		tt.Type(pass)
		click(t, tt, a.tr("save"))
		wait(t, tt, a.tr("changePassword"))
		setting, _ := tt.AccessByRole(ui.RoleSwitch, a.tr("rememberVault"))
		if v, _ := stored(keys); v != pass || !a.remembered.Peek() || !setting.Checked {
			t.Fatal("remembering from Settings failed")
		}
	})
}
