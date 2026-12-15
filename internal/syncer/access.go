package syncer

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const Mobile = runtime.GOOS == "ios" || runtime.GOOS == "android"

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
			return "", errLocalUnavailable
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
