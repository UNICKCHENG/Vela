package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Remembered folder passwords unlock with the master password, survive every
// later write to the vault, and never appear as connections or in exports.
func TestFolderKeysInVault(t *testing.T) {
	const pass, next, secret = "vault password 2026", "rotated vault password", " folder pass with spaces "
	a := &Accounts{File: filepath.Join(t.TempDir(), "accounts.conf")}
	if err := a.SetFolderKey("ref", secret); !errors.Is(err, ErrLocked) {
		t.Fatal("saved a folder key without a vault", err)
	}
	if err := a.SetPassword("", pass); err != nil {
		t.Fatal(err)
	}
	if err := a.SetFolderKey("ref", secret); err != nil {
		t.Fatal(err)
	}
	if err := a.Add(Profiles{"Drive": {"type": "drive", "token": "test fixture"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPassword(pass, next); err != nil {
		t.Fatal(err)
	}
	a.Clear()
	if _, err := a.FolderKey("ref"); !errors.Is(err, ErrLocked) {
		t.Fatal("read a folder key from a locked vault", err)
	}
	clouds, err := a.List(t.Context(), next)
	if err != nil || len(clouds) != 1 || clouds[0].Name != "Drive" {
		t.Fatal("folder keys listed as a connection", clouds, err)
	}
	if got, err := a.FolderKey("ref"); err != nil || got != secret {
		t.Fatalf("got %q, %v", got, err)
	}
	if p, err := ReadProfiles(a.File, next, false); err != nil || len(p) != 1 {
		t.Fatal("folder keys imported as a connection", p, err)
	}
	exported, err := a.Export(nil)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "export.conf")
	if err = os.WriteFile(file, exported, 0600); err != nil {
		t.Fatal(err)
	}
	if v, err := readVault(file, next, false); err != nil || len(v.keys) != 0 {
		t.Fatal("exported folder keys", err)
	}
	if err = a.SetFolderKey("ref", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := a.FolderKey("ref"); err != nil || got != "" {
		t.Fatal("kept a forgotten folder key", got, err)
	}
}
