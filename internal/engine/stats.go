package engine

import (
	"context"

	"github.com/rclone/rclone/fs/accounting"
)

// Progress is what rclone's accounting reports for the stats group of a
// context, as rclone shows it while it copies.
type Progress struct {
	// Bytes counts what transfers have copied.
	Bytes int64
}

func Stats(ctx context.Context) Progress {
	out, err := accounting.Stats(ctx).RemoteStats(false)
	if err != nil {
		return Progress{}
	}
	p := Progress{}
	p.Bytes, _ = out["bytes"].(int64)
	return p
}

// ResetStats starts the counts of ctx's stats group again.
func ResetStats(ctx context.Context) { accounting.Stats(ctx).ResetCounters() }
