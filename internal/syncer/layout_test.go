package syncer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// An encrypted folder is rclone's crypt layout over the cloud folder, with
// the marker beside it in the clear. Its copy in the crypt tree is an
// ordinary file that reads back only with the right password.
func TestEncryptedLayoutAndMarkers(t *testing.T) {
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
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{".vela.json", ".vela.json.bin", "data", "history", "verify.bin"}) {
		t.Fatal("stored", names)
	}
	for _, path := range []string{"data/user.txt.bin", "history/user.txt.bin"} {
		if _, err := os.Stat(root + "/" + path); err != nil {
			t.Fatal(err)
		}
	}
	// As in rclone's crypt, a name that does not decrypt is left alone.
	write(t, root+"/unexpected.txt", "not ciphertext")
	run(t, s, id, "", "ok")
	if read(t, root+"/unexpected.txt") != "not ciphertext" {
		t.Fatal("changed a file that is not Vela's")
	}
	if _, err := os.Stat(x.Local + "/unexpected.txt"); !os.IsNotExist(err) {
		t.Fatal("synced a name that does not decrypt", err)
	}
	remove(t, root+"/unexpected.txt")
	markerPath := root + "/.vela.json"
	raw := read(t, markerPath)
	remove(t, markerPath)
	run(t, s, id, "", "error")
	if read(t, x.Local+"/verify") != "a real file" {
		t.Fatal("lost local file")
	}
	// A new machine has no saved marker to compare. The copy must match
	// the marker in the clear, and only the right password reads it.
	wrong := func(why string, spec Spec, secret string) {
		t.Helper()
		ep, err := s.c.open(t.Context(), spec, secret, marker{})
		if err == nil {
			ep.close()
		}
		if !errors.Is(err, wrongPassword) {
			t.Fatal(why, err)
		}
	}
	for _, change := range []func(*marker){func(b *marker) { b.ID = randomID() }, func(b *marker) { b.Mode = "files" }} {
		bad := m
		change(&bad)
		data, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		write(t, markerPath, string(data))
		altered := x
		altered.Crypt = bad.Mode
		wrong("accepted an altered marker", altered, pass)
	}
	write(t, markerPath, raw)
	wrong("accepted a wrong password", x, "another folder password")
	copied := read(t, root+"/.vela.json.bin")
	remove(t, root+"/.vela.json.bin")
	wrong("opened without the copy", x, pass)
	write(t, root+"/.vela.json.bin", copied)
	// The marker alone is not permission to remove the local copy.
	for _, name := range []string{"data/user.txt.bin", "history/user.txt.bin", "verify.bin"} {
		remove(t, root+"/"+name)
	}
	run(t, s, id, "", "review")
	if p := s.Plan(id); !p.Risk || len(p.Changes) != 3 || read(t, x.Local+"/verify") != "a real file" {
		t.Fatal(p)
	}
}

// A first run that stopped after the marker in the clear and before its
// copy left a folder the next run finishes, keeping the folder's ID.
func TestEncryptedMarkerConverges(t *testing.T) {
	s, x, root := fixture(t)
	x.Crypt = "full"
	const pass = "current folder password"
	write(t, x.Local+"/a.txt", "content")
	id := add(t, s, x, pass)
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	stopped := marker{ID: randomID(), Mode: "full"}
	data, err := json.Marshal(stopped)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root+"/.vela.json", string(data))
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	if s.tasks[id].Marker != stopped {
		t.Fatal("marker", s.tasks[id].Marker)
	}
	ep, err := s.c.open(t.Context(), x, pass, stopped)
	if err != nil {
		t.Fatal(err)
	}
	defer ep.close()
	if b, err := ep.data.Read(t.Context(), "a.txt", 64); err != nil || string(b) != "content" {
		t.Fatal("upload", err)
	}
}
