package syncer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Write the v1 wire format directly, independent of the current initializer.
func TestLegacyEncryptedRoot(t *testing.T) {
	for _, mode := range []string{"full", "files", "content"} {
		t.Run(mode, func(t *testing.T) {
			s, x, root := fixture(t)
			x.Crypt = mode
			x.FromCloud = true
			ctx := t.Context()
			const pass = "old folder password"
			const folderID = "0123456789abcdef0123456789abcdef"
			cloud, err := s.c.Open(ctx, x.Cloud)
			if err != nil {
				t.Fatal(err)
			}
			defer cloud.Close(ctx)
			raw := cloud.Sub(x.Remote)
			old, err := raw.Encrypt(pass, mode)
			if err != nil {
				t.Fatal(err)
			}
			for name, text := range map[string]string{
				"verify": "Vela/1/" + folderID, "data/file.txt": "first", "history/old/file.txt": "older",
			} {
				if err := writeNew(ctx, old, name, []byte(text)); err != nil {
					t.Fatal(err)
				}
			}
			markerJSON := fmt.Sprintf(`{"Version":1,"ID":"%s","Mode":"%s"}`, folderID, mode)
			if err := writeNew(ctx, raw, ".vela.json", []byte(markerJSON)); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Inspect(ctx, x.Cloud, x.Remote); err != nil || got != mode {
				t.Fatal(got, err)
			}
			id := add(t, s, x, "incorrect password")
			run(t, s, id, "", "error")
			if !s.Statuses()[0].Locked {
				t.Fatal("wrong password accepted")
			}
			if err = s.Unlock(id, pass, false); err != nil {
				t.Fatal(err)
			}
			s.jobs.Wait()
			if p := s.Plan(id); len(p.Changes) != 1 || p.Changes[0].Path != "file.txt" || p.Changes[0].Action != "down" {
				t.Fatal("unexpected restore plan", p)
			}
			run(t, s, id, s.Plan(id).Digest, "ok")
			if read(t, x.Local+"/file.txt") != "first" {
				t.Fatal("restore")
			}
			// Restart with the saved marker and replace a file using the legacy layout.
			fresh := restartWithKeys(t, s, &testKeys{}, id)
			write(t, x.Local+"/file.txt", "replacement")
			if err = fresh.Unlock(id, pass, false); err != nil {
				t.Fatal(err)
			}
			fresh.jobs.Wait()
			if fresh.Statuses()[0].State != "ok" || read(t, root+"/.vela.json") != markerJSON {
				t.Fatal("legacy marker changed", fresh.Statuses())
			}
			for name, want := range map[string]string{"data/file.txt": "replacement", "history/old/file.txt": "older", "verify": "Vela/1/" + folderID} {
				got, e := old.Read(ctx, name, 128)
				if e != nil || string(got) != want {
					t.Fatalf("%s: %q %v", name, got, e)
				}
			}
			if entries, e := old.List(ctx, "history", nil); e != nil || len(entries) != 2 {
				t.Fatal("missing legacy history", entries, e)
			}
			if _, err = os.Stat(filepath.Dir(root) + "/.vela-history"); !os.IsNotExist(err) {
				t.Fatal("unexpected migration")
			}
		})
	}
}

func TestRootLayoutNamesAndSafety(t *testing.T) {
	s, x, root := fixture(t)
	x.Crypt = "content"
	const pass = "current folder password"
	for _, dir := range []string{"data", "history"} {
		if err := os.Mkdir(filepath.Join(x.Local, dir), 0700); err != nil {
			t.Fatal(err)
		}
		write(t, x.Local+"/"+dir+"/user.txt", dir)
	}
	write(t, x.Local+"/verify", "a real file")
	id := add(t, s, x, pass)
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	m := s.tasks[id].Marker
	if m.Version != 2 || m.Check == "" {
		t.Fatal("missing v2 verification")
	}
	for _, path := range []string{"data/user.txt.bin", "history/user.txt.bin", "verify.bin"} {
		if _, err := os.Stat(root + "/" + path); err != nil {
			t.Fatal(err)
		}
	}
	write(t, root+"/unexpected.txt", "not ciphertext")
	run(t, s, id, "", "error")
	if err := os.Remove(root + "/unexpected.txt"); err != nil {
		t.Fatal(err)
	}
	markerPath := root + "/.vela.json"
	raw := read(t, markerPath)
	if err := os.Remove(markerPath); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "error")
	if read(t, x.Local+"/verify") != "a real file" {
		t.Fatal("lost local file")
	}
	// A new machine has no saved marker to compare. The rclone-authenticated
	// value must bind both the folder identity and the declared mode.
	for _, change := range []func(*marker){
		func(b *marker) { b.Version = 99 }, func(b *marker) { b.ID = randomID() },
		func(b *marker) { b.Mode = "files" }, func(b *marker) { b.Check = "" }, func(b *marker) { b.Check = "damaged" },
	} {
		bad := m
		change(&bad)
		data, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		write(t, markerPath, string(data))
		altered := x
		altered.Crypt = bad.Mode
		if ep, err := s.c.open(t.Context(), altered, pass, marker{}); err == nil {
			ep.root.Close(t.Context())
			t.Fatal("accepted altered recovery data")
		}
	}
	write(t, markerPath, raw)
	// The marker alone is not permission to remove the local copy.
	for _, name := range []string{"data/user.txt.bin", "history/user.txt.bin", "verify.bin"} {
		if err := os.Remove(root + "/" + name); err != nil {
			t.Fatal(err)
		}
	}
	run(t, s, id, "", "review")
	if p := s.Plan(id); !p.Risk || len(p.Changes) != 3 || read(t, x.Local+"/verify") != "a real file" {
		t.Fatal(p)
	}
}
