package syncer

import (
	"context"
	"slices"
	"strings"
)

type Match struct {
	ID, Path string
	Size     int64
}

func (s *Service) Search(ctx context.Context, q, cloud string) []Match {
	// Published snapshots are immutable. Search without holding up status or transfers.
	s.mu.Lock()
	// Syncs that share a local folder list the same files, so each folder
	// is searched once, through the sync with the lowest ID.
	folders := map[string]*Task{}
	for _, t := range s.tasks {
		if !t.Locked && t.Base != nil && (cloud == "" || t.Cloud == cloud) {
			k := folderKey(t.Local)
			if f := folders[k]; f == nil || t.ID < f.ID {
				folders[k] = t
			}
		}
	}
	sources := make(map[string]Tree, len(folders))
	for _, t := range folders {
		sources[t.ID] = t.Base.Local
	}
	s.mu.Unlock()
	query := strings.ToLower(strings.TrimSpace(q))
	const limit = 80
	out := make([]Match, 0, limit)
	order := func(x, y Match) int {
		if x.Path != y.Path {
			return strings.Compare(x.Path, y.Path)
		}
		return strings.Compare(x.ID, y.ID)
	}
	for id, files := range sources {
		for path, f := range files {
			if ctx.Err() != nil {
				return nil
			}
			m := Match{id, path, f.Size}
			if len(out) == limit && order(m, out[limit-1]) >= 0 {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(path), query) {
				continue
			}
			if len(out) == limit {
				out = out[:limit-1]
			}
			i, _ := slices.BinarySearchFunc(out, m, order)
			out = slices.Insert(out, i, m)
		}
	}
	return out
}
