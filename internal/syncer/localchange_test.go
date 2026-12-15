//go:build darwin || linux

package syncer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

func changeCount(s *Service) (n int) {
	for _, st := range s.Statuses() {
		if st.Activity != nil {
			for _, c := range st.Activity.Days {
				n += c
			}
		}
	}
	return n
}

// Earlier versions stored "mtime/inode-ctime" for local files. An upgrade
// must not make every file look edited.
func TestUpgradedBaselineHasNoChanges(t *testing.T) {
	s, x, r := fixture(t)
	write(t, x.Local+"/a.txt", "first")
	if err := os.Mkdir(x.Local+"/dir", 0700); err != nil {
		t.Fatal(err)
	}
	write(t, x.Local+"/dir/b.txt", "second")
	id := add(t, s, x, "")
	run(t, s, id, "", "review")
	run(t, s, id, s.Plan(id).Digest, "ok")
	file := filepath.Join(s.home, id+".json")
	var saved map[string]any
	if err := json.Unmarshal([]byte(read(t, file)), &saved); err != nil {
		t.Fatal(err)
	}
	local := saved["Base"].(map[string]any)["Local"].(map[string]any)
	for name, entry := range local {
		var st unix.Stat_t
		if err := unix.Stat(filepath.Join(x.Local, name), &st); err != nil {
			t.Fatal(err)
		}
		f := entry.(map[string]any)
		mtime, _, _ := strings.Cut(f["ModTime"].(string), "/")
		f["ModTime"] = fmt.Sprintf("%s/%d-%d-%d", mtime, st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
	}
	b, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	write(t, file, string(b))
	fresh := restartWithKeys(t, s, &testKeys{}, id)
	before := changeCount(fresh)
	run(t, fresh, id, "", "ok")
	if changeCount(fresh) != before {
		t.Fatal("upgrade re-transferred unchanged files")
	}
	if _, err := os.Stat(filepath.Dir(r) + "/.vela-history"); !os.IsNotExist(err) {
		t.Fatal("upgrade replaced cloud files")
	}
}
