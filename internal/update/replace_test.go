package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	exe, download := filepath.Join(dir, "Vela.exe"), filepath.Join(t.TempDir(), "Vela.exe")
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	}
	write(exe, "old")
	write(download, "new")
	if err := Replace(exe, download); err != nil {
		t.Fatal(err)
	}
	if read(exe) != "new" || read(exe+".old") != "old" {
		t.Fatalf("exe %q, old %q", read(exe), read(exe+".old"))
	}
	// A second update replaces the copy an earlier one left behind.
	write(download, "newer")
	if err := Replace(exe, download); err != nil || read(exe) != "newer" || read(exe+".old") != "new" {
		t.Fatal(err, read(exe), read(exe+".old"))
	}
	RemoveReplaced(exe)
	if files, _ := os.ReadDir(dir); len(files) != 1 || files[0].Name() != "Vela.exe" {
		t.Fatal(files)
	}
	// A missing download leaves the program as it was.
	if err := Replace(exe, filepath.Join(dir, "missing")); err == nil || read(exe) != "newer" {
		t.Fatal(err, read(exe))
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Fatal(files)
	}
}
