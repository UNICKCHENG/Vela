package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/engine"
	"vela/internal/syncer"
)

func TestEncryptedConfig(t *testing.T) {
	home := t.TempDir()
	config := filepath.Join(home, "custom settings.conf")
	profiles := engine.Profiles{"Photos": {"type": "drive"}, "Archive": {"type": "crypt", "remote": "Photos:vault"}}
	if err := profiles.Write(config, "fixture-only"); err != nil {
		t.Fatal(err)
	}
	s, err := syncer.New(config, filepath.Join(home, "state"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = s.Clouds(t.Context()); !errors.Is(err, syncer.ErrConfigLocked) {
		t.Fatal(err)
	}
	if _, err = s.UnlockConfig(t.Context(), "bad"); !errors.Is(err, syncer.ErrConfigLocked) {
		t.Fatal(err)
	}
	a := newApp(s)

	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !tt.HasExactText(want) {
			if time.Now().After(deadline) {
				t.Fatalf("missing %q: %q", want, tt.Texts())
			}
			time.Sleep(20 * time.Millisecond)
			tt.Advance(100 * time.Millisecond)
		}
	}
	wait(a.tr("unlockConfig"))
	tt.Advance(300 * time.Millisecond)
	if a.scheduled {
		t.Fatal("scheduled before unlocking")
	}
	tt.Type("fixture-only")
	if err = tt.Click(a.tr("unlock")); err != nil {
		t.Fatal(err)
	}
	wait("Photos")
	wait("Archive")
	if !a.scheduled || !a.isCrypt("Archive") {
		t.Fatal("missing configuration")
	}
	if _, err = s.UnlockConfig(t.Context(), "bad"); err == nil {
		t.Fatal("wrong password accepted")
	}
	if clouds, e := s.Clouds(t.Context()); e != nil || len(clouds) != 2 {
		t.Fatal("lost session", e)
	}
}

func TestFirstConnectionForm(t *testing.T) {
	for _, tag := range languages {
		t.Run(tag, func(t *testing.T) {
			a := newApp(nil)
			a.chooseLanguage(tag)
			a.openAdd()
			tt := ui.NewTester(a.view, 930, 620)
			defer tt.Close()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Advance(300 * time.Millisecond)
			}
			capture(t, "providers-"+tag, tt.Image)
			for _, option := range []string{"Google Drive", "OneDrive", "Dropbox", a.tr("compatibleS3")} {
				click(option)
				if tt.HasExactText(a.tr("vaultPass")) || tt.HasExactText(a.tr("repeat")) {
					t.Fatal("unexpected vault setup in provider form")
				}
				if option == a.tr("compatibleS3") {
					click(a.tr("addCloud"))
					if !tt.HasExactText(a.tr("badEndpoint")) {
						t.Fatal(tt.Texts())
					}
					capture(t, "other-"+tag, tt.Image)
				} else {
					if !tt.HasExactText(a.tr("signIn")) {
						t.Fatal(tt.Texts())
					}
					if option == "Google Drive" {
						if !tt.HasExactText(a.tr("driveFilesHint")) {
							t.Fatal("expected limited access by default", tt.Texts())
						}
						capture(t, "google-"+tag, tt.Image)
						signIn := func() bool {
							info, ok := tt.AccessByRole(ui.RoleButton, a.tr("signIn"))
							return ok && !info.Disabled
						}
						if signIn() {
							t.Fatal("Drive sign-in allowed without an OAuth client")
						}
						for _, label := range []string{"Client ID", "Client Secret"} {
							r, _ := tt.Find(label)
							tt.ClickAt(ui.Point{X: r.X + 160, Y: r.Center().Y})
							tt.Type("fixture")
						}
						tt.Advance(100 * time.Millisecond)
						if !signIn() {
							t.Fatal("Drive sign-in stayed disabled with a client", tt.Texts())
						}
						click(a.tr("driveFull"))
						if !tt.HasExactText(a.tr("driveFullHint")) {
							t.Fatal("missing full access explanation", tt.Texts())
						}
						capture(t, "google-full-"+tag, tt.Image)
						click(a.tr("changeProvider"))
						click(option)
						if !tt.HasExactText(a.tr("driveFilesHint")) {
							t.Fatal("new login retained full access")
						}
					} else if tt.HasExactText(a.tr("driveAccess")) {
						t.Fatal("unexpected Google access control")
					}
				}
				click(a.tr("changeProvider"))
			}
			click(a.tr("importConfig"))
			if !tt.HasExactText(a.tr("previewAccounts")) || !a.pendingAdd {
				t.Fatal(tt.Texts())
			}
			capture(t, "import-"+tag, tt.Image)
			click(a.tr("changeProvider"))
			if err := tt.Click("Amazon S3"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(300 * time.Millisecond)
			capture(t, "s3-"+tag, tt.Image)
			if err := tt.Click(a.tr("addCloud")); err != nil || !tt.HasExactText(a.tr("needS3")) {
				t.Fatal(err, tt.Texts())
			}
			if err := tt.Click(a.tr("cancel")); err != nil || a.pendingAdd {
				t.Fatal("still waiting for an account", err)
			}
		})
	}
}

func TestExportSettings(t *testing.T) {
	for _, lang := range languages {
		t.Run(lang, func(t *testing.T) {
			a := preview()
			a.chooseLanguage(lang)
			tasks := a.tasks.Peek()
			tasks[0].Crypt = "full"
			a.dialog.Set("settings")
			tt := ui.NewTester(a.view, 930, 620)
			defer tt.Close()
			if err := tt.Click(a.tr("exportConfig")); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Advance(300 * time.Millisecond)
			if !tt.HasExactText(a.tr("exportTitle")) || tt.HasExactText(a.tr("exportKeyHelp")) {
				t.Fatal(tt.Texts())
			}
			if err := tt.Click(a.tr("exportKeys")); err != nil {
				t.Fatal(err, tt.Texts())
			}
			tt.Advance(300 * time.Millisecond)
			if !tt.HasExactText(a.tr("exportKeyHelp")) {
				t.Fatal(tt.Texts())
			}
			capture(t, "export-"+lang, tt.Image)
			if err := tt.Click(a.tr("cancel")); err != nil {
				t.Fatal(err)
			}
			tt.Advance(300 * time.Millisecond)
			if a.dialog.Peek() != "settings" {
				t.Fatal("cancel")
			}
			capture(t, "settings-export-"+lang, tt.Image)
		})
	}
}

func TestVaultSetupAndSettings(t *testing.T) {
	const first, next = "first vault password", "second vault password"
	for _, tag := range languages {
		t.Run(tag, func(t *testing.T) {
			home := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			a := newApp(nil)
			a.chooseLanguage(tag)
			keys := &memoryKeychain{}
			a.keychain = keys
			remembered := func() string { v, _ := keys.Get(vaultKey); return string(v) }
			tt := ui.NewTester(func() { a.startup(ctx, home, false) }, 930, 620)
			defer func() {
				cancel()
				a.jobs.Wait()
				tt.Close()
				if a.core != nil {
					a.core.Close()
				}
			}()
			wait := func(label string) {
				t.Helper()
				deadline := time.Now().Add(4 * time.Second)
				for !tt.HasExactText(label) {
					if time.Now().After(deadline) {
						t.Fatalf("missing %s in %v", label, tt.Texts())
					}
					time.Sleep(10 * time.Millisecond)
					tt.Advance(100 * time.Millisecond)
				}
				tt.Advance(300 * time.Millisecond)
			}
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Advance(300 * time.Millisecond)
			}
			tt.SetDark(tag == "zh-Hans")
			wait(a.tr("createVault"))
			capture(t, "vault-setup-"+tag, tt.Image)
			if a.scheduled {
				t.Fatal("scheduled before setup")
			}
			tt.Type(first)
			tt.Key(0, ui.KeyTab)
			tt.Type(first)
			click(a.tr("continue"))
			wait(a.tr("settings"))
			if remembered() != first || !a.remembered.Peek() {
				t.Fatal("new master password was not kept in Keychain")
			}
			click(a.tr("settings"))
			wait(a.tr("changePassword"))
			capture(t, "vault-settings-"+tag, tt.Image)
			click(a.tr("changePassword"))
			wait(a.tr("currentPassword"))
			capture(t, "vault-change-"+tag, tt.Image)
			tt.Type(first)
			tt.Key(0, ui.KeyTab)
			tt.Type(next)
			tt.Key(0, ui.KeyTab)
			tt.Type(next)
			click(a.tr("save"))
			wait(a.tr("done"))
			config := filepath.Join(home, "Vela", "embedded", "accounts.conf")
			if _, err := engine.ReadProfiles(config, next, false); err != nil {
				t.Fatal(err)
			}
			if remembered() != next {
				t.Fatal("Keychain kept the old master password")
			}
		})
	}
}
