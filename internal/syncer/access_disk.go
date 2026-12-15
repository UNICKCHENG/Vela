//go:build !android

package syncer

import (
	"context"
	"path/filepath"

	"vela/internal/engine"
)

func localID(ctx context.Context, ref string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return diskID(diskRoot(ref))
}

// openLocal opens the local folder. Its history must come from the same
// disk session, which the caller closes.
func openLocal(ctx context.Context, ref string) (*engine.Remote, engine.Folder, error) {
	disk := engine.Disk()
	f, err := disk.Folder(ctx, filepath.ToSlash(diskRoot(ref)))
	if err != nil {
		disk.Close()
		return nil, f, err
	}
	return disk, f, nil
}
