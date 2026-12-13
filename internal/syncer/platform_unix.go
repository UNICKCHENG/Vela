//go:build darwin || linux

package syncer

import (
	"os"
	"syscall"
)

func privateDir(_ string, st os.FileInfo) bool { return st.Mode().Perm()&0077 == 0 }
func lockState(f *os.File) error               { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }
func identity(_ string, info os.FileInfo) (string, error) {
	sys := info.Sys().(*syscall.Stat_t)
	return digest([]any{sys.Dev, sys.Ino}), nil
}

func allowedComponent(string) bool { return true }

func safeEntry(string) bool { return true }
