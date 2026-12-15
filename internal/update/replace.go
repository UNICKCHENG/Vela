package update

import (
	"io"
	"os"
	"path/filepath"
)

// Replace swaps the executable at exe for the verified download at path.
// Windows lets a running program be renamed but not overwritten, so the old
// one moves aside to exe+".old" until RemoveReplaced deletes it after the
// next start. A failure leaves exe as it was.
func Replace(exe, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	// Stage next to exe: a rename does not cross volumes.
	dst, err := os.CreateTemp(filepath.Dir(exe), ".Vela-update-*.exe")
	if err != nil {
		return err
	}
	defer os.Remove(dst.Name())
	_, err = io.Copy(dst, src)
	if err == nil {
		err = dst.Sync()
	}
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	old := exe + ".old"
	if err = os.Rename(exe, old); err != nil {
		return err
	}
	if err = os.Rename(dst.Name(), exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

// RemoveReplaced deletes the executable an update moved aside.
func RemoveReplaced(exe string) {
	_ = os.Remove(exe + ".old")
}
