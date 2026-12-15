package syncer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rclone/rclone/fs/config/obscure"
)

func TestExistingCryptRemote(t *testing.T) {
	s, x, root := fixture(t)
	obscured, err := obscure.Obscure("fixture password")
	if err != nil {
		t.Fatal(err)
	}
	config := read(t, s.c.File) + "\n[Vault]\ntype = crypt\nremote = test:encrypted\npassword = " + strings.TrimSpace(string(obscured)) + "\n"
	write(t, s.c.File, config)
	x.Cloud = "Vault"
	x.Crypt = "full"
	if _, err = s.Add(t.Context(), x, "another password"); err == nil {
		t.Fatal("unexpected double encryption")
	}
	x.Crypt = ""
	write(t, x.Local+"/sample.txt", "local fixture")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if _, err = os.Stat(filepath.Join(filepath.Dir(root), "encrypted", x.Remote, "sample.txt")); !os.IsNotExist(err) {
		t.Fatal("plain file found")
	}
	vol, err := s.c.Open(t.Context(), "Vault")
	if err != nil {
		t.Fatal(err)
	}
	defer vol.Close()
	dir, err := vol.Folder(t.Context(), x.Remote)
	if err != nil {
		t.Fatal(err)
	}
	data, err := dir.Read(t.Context(), "sample.txt", 128)
	if err != nil || string(data) != "local fixture" {
		t.Fatal("cannot decrypt upload", err)
	}
	if err = dir.Write(t.Context(), "from-cloud.txt", []byte("remote fixture")); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if read(t, x.Local+"/from-cloud.txt") != "remote fixture" {
		t.Fatal("missing decrypted file")
	}
}

func TestTestModeDoesNotUseConfigCredentials(t *testing.T) {

	t.Setenv("RCLONE_CONFIG_PASS", "fixture")
	t.Setenv("RCLONE_PASSWORD_COMMAND", "/bin/false")
	t.Setenv("TMPDIR", t.TempDir())
	service, _, err := NewLocalTest()
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	clouds, err := service.Clouds(t.Context())
	if err != nil || len(clouds) != 1 || clouds[0].Name != "TestCloud" {
		t.Fatal("personal configuration inherited")
	}
}
