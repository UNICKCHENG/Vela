//go:build rcloneinterop

package syncer

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"vela/internal/engine"
)

// Only this opt-in interoperability test executes the user's rclone.
// Use an isolated home, explicit config and synthetic passwords throughout.
func TestStandaloneRclone(t *testing.T) {
	for _, mode := range []string{"full", "files", "content"} {
		t.Run(mode, func(t *testing.T) {
			s, x, id := portableFixture(t, mode)
			dir := t.TempDir()
			file := filepath.Join(dir, "rclone.conf")
			data, err := s.ExportConfig(true)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.SaveExport(file, data); err != nil {
				t.Fatal(err)
			}
			cli := func(args ...string) {
				cmd := exec.CommandContext(t.Context(), "rclone", append([]string{"--config", file, "--ask-password=false", "--retries=1"}, args...)...)
				cmd.Env = []string{"HOME=" + dir, "RCLONE_CONFIG_PASS=" + fixturePass}
				if err := cmd.Run(); err != nil {
					t.Fatal(args[0], err)
				}
			}
			dest := filepath.Join(dir, "plain")
			cli("copy", "Vela-Photos:", dest)
			entries, err := os.ReadDir(dest)
			if err != nil || len(entries) != 2 || read(t, filepath.Join(dest, "旅行.txt")) != "original" {
				t.Fatal("restore failed", entries, err)
			}
			// The marker's copy in the crypt tree is an ordinary file that
			// rclone decrypts to the marker in the clear.
			if m, _ := json.Marshal(s.tasks[id].Marker); read(t, filepath.Join(dest, markerName)) != string(m) {
				t.Fatal("marker copy", read(t, filepath.Join(dest, markerName)))
			}
			write(t, filepath.Join(dest, "new.txt"), "from standalone rclone")
			cli("copyto", filepath.Join(dest, "new.txt"), "Vela-Photos:new.txt")
			run(t, s, id, "", "ok")
			if read(t, filepath.Join(x.Local, "new.txt")) != "from standalone rclone" {
				t.Fatal("Vela missed file at crypt root")
			}
			cli("config", "create", "Additional", "s3", "provider", "AWS", "access_key_id", "fixture-key", "secret_access_key", "fixture-secret", "--non-interactive")
			// Read a fresh copy after the CLI has rewritten the encrypted config.
			profiles, err := engine.ReadProfiles(file, fixturePass, false)
			if err != nil || len(profiles) != 1 || profiles["Additional"]["access_key_id"] != "fixture-key" {
				t.Fatal("could not import rclone changes", err)
			}
			imported := engine.Accounts{File: filepath.Join(dir, "new-device.conf")}
			if err := imported.SetPassword("", "new device password"); err != nil {
				t.Fatal(err)
			}
			if err := imported.Add(profiles); err != nil {
				t.Fatal(err)
			}
			if err := imported.SetPassword("new device password", "changed device password"); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), "rclone", "--config", imported.File, "--ask-password=false", "listremotes")
			cmd.Env = []string{"HOME=" + dir, "RCLONE_CONFIG_PASS=changed device password"}
			if out, err := cmd.Output(); err != nil || string(out) != "Additional:\n" {
				t.Fatal("rclone failed to open re-encrypted credentials", err)
			}
			a := engine.Accounts{File: file, Test: true}
			if _, err = a.List(t.Context(), fixturePass); err != nil {
				t.Fatal(err)
			}
			v, err := a.Open(t.Context(), "Vela-Photos")
			if err != nil {
				t.Fatal(err)
			}
			defer v.Close()
			top, err := v.Folder(t.Context(), "")
			if err != nil {
				t.Fatal(err)
			}
			b, err := top.Read(t.Context(), "new.txt", 64)
			if err != nil || string(b) != "from standalone rclone" {
				t.Fatal("reverse read", err)
			}
		})
	}
}
