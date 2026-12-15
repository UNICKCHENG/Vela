package syncer

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"vela/internal/engine"
)

const Mobile = runtime.GOOS == "ios" || runtime.GOOS == "android"

type directory interface {
	List(context.Context, string, func(string) bool) ([]engine.Entry, error)
	Stat(context.Context, string) (engine.Entry, error)
	Open(context.Context, string) (io.ReadCloser, error)
	Put(context.Context, string, io.Reader, int64, time.Time, func(int64), func() error) error
	Remove(context.Context, string) error
	Sum(context.Context, string) (string, error)
}

func validLocal(root string) bool {
	switch runtime.GOOS {
	case "android":
		return strings.HasPrefix(root, "content://") && strings.Contains(root, "/tree/")
	case "ios":
		return validPath(root) && !strings.Contains(root, "/")
	}
	return filepath.IsAbs(root) && validPath(strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(root, filepath.VolumeName(root))), "/"))
}

// iOS may assign a different container URL on the next launch. Persist only
// the folder name. Android tree URIs never go through path operations.
func diskRoot(ref string) string {
	switch runtime.GOOS {
	case "android":
		return ""
	case "ios":
		home, err := os.UserHomeDir()
		if err != nil || !validLocal(ref) {
			return ""
		}
		return filepath.Join(home, "Documents", ref)
	}
	return ref
}

func prepareLocal(ctx context.Context, ref string) (string, error) {
	if runtime.GOOS == "ios" {
		root := diskRoot(ref)
		if root == "" || os.MkdirAll(root, 0700) != nil {
			return "", errors.New("本地目录不可用")
		}
	}
	return localID(ctx, ref)
}

func (s *Service) Suspend() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cancel := range s.cancel {
		cancel()
	}
}
