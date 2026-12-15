//go:build darwin || linux

package syncer

import (
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func TestMetadataOnlyChangeIsNotAChange(t *testing.T) {
	s, x, r := fixture(t)
	x.Direction = "down"
	if err := os.Mkdir(r, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, r+"/photo.jpg", "remote")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	file := x.Local + "/photo.jpg"
	// Finder tags, quarantine flags and permission changes touch only ctime.
	if err := unix.Setxattr(file, "user.vela-test", []byte("tag"), 0); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
	if err := os.Chmod(file, 0640); err != nil {
		t.Fatal(err)
	}
	run(t, s, id, "", "ok")
}
