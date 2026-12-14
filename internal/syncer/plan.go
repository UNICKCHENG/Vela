package syncer

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type Spec struct {
	Remember                                                         bool `json:",omitempty"`
	Name, Local, Cloud, Remote, Direction, Frequency, Crypt, Exclude string
	Mirror                                                           bool
	FromCloud                                                        bool `json:",omitempty"`
}

type File struct {
	Size    int64
	ModTime string
	Hashes  map[string]string
}

type Tree map[string]File
type Snapshot struct{ Local, Remote Tree }
type Change struct {
	Path, Action string
	Size         int64
	Replace      bool
}

type Plan struct {
	Changes   []Change
	Conflicts []string
	Digest    string
	Total     int64
	Risk      bool
}

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func same(a, b File) bool {
	if a.Size != b.Size {
		return false
	}
	for k, v := range a.Hashes {
		if v != "" && b.Hashes[k] != "" {
			return v == b.Hashes[k]
		}
	}
	return a.ModTime == b.ModTime
}

func compare(s Spec, old *Snapshot, now Snapshot) (Plan, error) {
	var p Plan
	l, r := now.Local, now.Remote
	if old == nil && s.Direction == "both" && len(l) > 0 && len(r) > 0 {
		return p, errors.New("首次双向同步需要一端为空，请选择空目录以避免覆盖")
	}
	if s.Direction == "up" && len(l) == 0 && len(r) > 0 || s.Direction == "down" && len(r) == 0 && len(l) > 0 {
		return p, errors.New("源目录为空，已停止以保护目标文件")
	}
	keys := map[string]bool{}
	folded := map[string]string{}
	for _, side := range []Tree{l, r} {
		for k := range side {
			if !validPath(k) {
				return p, errors.New("存在不兼容的文件路径，已停止")
			}
			keys[k] = true
			for a := k; a != "."; a = path.Dir(a) {
				lower := strings.ToLower(norm.NFC.String(a))
				if prev, ok := folded[lower]; ok && prev != a {
					return p, errors.New("存在仅大小写不同的路径，已停止")
				}
				folded[lower] = a
			}
		}
	}
	for k := range keys {
		for a := path.Dir(k); a != "."; a = path.Dir(a) {
			if keys[a] {
				return p, errors.New("文件与目录重名，已停止")
			}
		}
		a, x := l[k]
		b, y := r[k]
		var u, v File
		var i, j bool
		if old != nil {
			u, i = old.Local[k]
			v, j = old.Remote[k]
		}
		lc, rc := x != i || x && !same(a, u), y != j || y && !same(b, v)
		if !lc && !rc {
			continue
		}
		op := ""
		switch s.Direction {
		case "up":
			if x {
				op = "up"
			} else if s.Mirror {
				op = "removeRemote"
			}
		case "down":
			if y {
				op = "down"
			} else if s.Mirror {
				op = "removeLocal"
			}
		case "both":
			switch {
			case lc && rc:
				p.Conflicts = append(p.Conflicts, k)
			case lc && x:
				op = "up"
			case rc && y:
				op = "down"
			case lc:
				op = "removeRemote"
			case rc:
				op = "removeLocal"
			}
		default:
			return p, errors.New("无效的同步方向")
		}
		if op == "" {
			continue
		}
		n := a.Size
		if op == "down" || op == "removeRemote" {
			n = b.Size
		}
		p.Changes = append(p.Changes, Change{k, op, n, x && y})
		if strings.HasPrefix(op, "remove") {
			p.Risk = true
		} else {
			p.Total += n
		}
		if x && y && (old == nil || s.Direction == "up" && rc || s.Direction == "down" && lc) {
			p.Risk = true
		}
	}
	slices.SortFunc(p.Changes, func(a, b Change) int {
		// Finish non-destructive transfers first.
		ar, br := strings.HasPrefix(a.Action, "remove"), strings.HasPrefix(b.Action, "remove")
		if ar != br {
			if ar {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Path, b.Path)
	})
	slices.Sort(p.Conflicts)
	p.Digest = digest([]any{s, old, now, p.Changes})
	return p, nil
}

func validPath(k string) bool {
	if k == "" || path.Clean(k) != k || k == "." || k == ".." || strings.HasPrefix(k, "../") || strings.HasPrefix(k, "/") || strings.ContainsAny(k, ":\\\n\r\x00") {
		return false
	}
	for _, part := range strings.Split(k, "/") {
		if !allowedComponent(part) || strings.TrimSpace(part) != part || strings.HasPrefix(strings.ToLower(part), ".vela-") || strings.EqualFold(part, ".vela.json") {
			return false
		}
	}
	return true
}
