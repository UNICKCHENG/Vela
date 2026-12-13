//go:build !android

package syncer

import (
	"context"

	"vela/internal/engine"
)

func localID(ctx context.Context, ref string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return diskID(diskRoot(ref))
}

func openLocal(ctx context.Context, ref string) (directory, error) {
	return engine.Local(ctx, diskRoot(ref))
}
