package syncer

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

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

// Snapshot holds the files on both sides. Skipped lists, sorted, the paths
// left out because they cannot be synced safely. Each tree holds the last
// synced record of a skipped path, so none of them is seen as changed.
type Snapshot struct {
	Local, Remote Tree
	Skipped       []string `json:"-"`
}

// Change is one step of a plan. A "conflict" keeps both versions: the
// local file moves to Copy and is uploaded, then the cloud file is
// downloaded to Path. Its Size counts both transfers.
type Change struct {
	Path, Action string
	Size         int64
	Replace      bool
	Copy         string `json:",omitempty"`
}

type Plan struct {
	Changes []Change
	Skipped []string `json:",omitempty"`
	Digest  string
	Total   int64
	Risk    bool
}

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// same reports whether a and b are one version, as rclone compares files:
// by a hash both hold, otherwise by size and modification time. A value
// that is missing on both sides matches nothing.
func same(a, b File) bool {
	if a.Size != b.Size {
		return false
	}
	for k, v := range a.Hashes {
		if v != "" && b.Hashes[k] != "" {
			return v == b.Hashes[k]
		}
	}
	return a.ModTime != "" && a.ModTime == b.ModTime
}

// exists reports whether a name is stored on either side, including files
// the rules leave out of the trees. It may be nil.
func compare(s Spec, old *Snapshot, now Snapshot, label string, exists func(string) bool) (Plan, error) {
	var p Plan
	l, r := now.Local, now.Remote
	if old == nil && s.Direction == "both" && len(l) > 0 && len(r) > 0 {
		return p, errFirstEmpty
	}
	if s.Direction == "up" && len(l) == 0 && len(r) > 0 || s.Direction == "down" && len(r) == 0 && len(l) > 0 {
		return p, errEmptySource
	}
	p.Skipped = now.Skipped
	removed := map[string]int{}
	keys := map[string]bool{}
	// Names in use, folded as a case-insensitive disk sees them.
	taken := map[string]bool{}
	for _, side := range []Tree{l, r} {
		for k := range side {
			keys[k] = true
			for a := k; a != "."; a = path.Dir(a) {
				taken[fold(a)] = true
			}
		}
	}
	for _, k := range now.Skipped {
		taken[fold(k)] = true
	}
	for k := range keys {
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
			// As in rclone bisync, a changed file wins over a deletion and
			// a file deleted on both sides needs nothing.
			switch {
			case x && y && lc && rc:
				op = "conflict"
			case x && lc:
				op = "up"
			case y && rc:
				op = "down"
			case x:
				op = "removeLocal"
			case y:
				op = "removeRemote"
			}
		default:
			return p, errDirection
		}
		if op == "" {
			continue
		}
		c := Change{Path: k, Action: op, Size: a.Size, Replace: x && y}
		switch op {
		case "down", "removeRemote":
			c.Size = b.Size
		case "conflict":
			c.Size, c.Replace = a.Size+b.Size, false
			c.Copy = conflictCopy(k, a.ModTime, label, func(name string) bool { return taken[fold(name)] || exists != nil && exists(name) })
		}
		p.Changes = append(p.Changes, c)
		if strings.HasPrefix(op, "remove") {
			removed[op]++
		} else {
			p.Total += c.Size
		}
		if c.Replace && (old == nil || s.Direction == "up" && rc || s.Direction == "down" && lc) {
			p.Risk = true
		}
	}
	// Removed files move to history. As with rclone bisync's --max-delete
	// default, removing more than half of one side's files waits for review.
	if removed["removeRemote"]*2 > len(r) || removed["removeLocal"]*2 > len(l) {
		p.Risk = true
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
	p.Digest = digest([]any{s, old, now, p.Changes})
	return p, nil
}

func fold(name string) string { return strings.ToLower(norm.NFC.String(name)) }

// conflictCopy names the local version of a file changed on both sides
// "<name> (<label> <local modification time>)<ext>", with a counter when
// taken reports the name is in use. It depends only on the plan's input,
// so a plan keeps its digest from review to approval.
func conflictCopy(k, mtime, label string, taken func(string) bool) string {
	when, _ := time.Parse(time.RFC3339Nano, mtime)
	dir, name := path.Split(k)
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	stamp := label + " " + when.Local().Format("2006-01-02 150405")
	for n := 1; ; n++ {
		tag := stamp
		if n > 1 {
			tag += " " + strconv.Itoa(n)
		}
		if c := dir + stem + " (" + tag + ")" + ext; !taken(c) {
			return c
		}
	}
}

// validPath accepts a clean relative path. Colons, backslashes and
// surrounding spaces are allowed, since rclone's backends encode them.
func validPath(k string) bool {
	if k == "" || path.Clean(k) != k || k == "." || k == ".." || strings.HasPrefix(k, "../") || strings.HasPrefix(k, "/") || strings.ContainsAny(k, "\n\r\x00") {
		return false
	}
	for _, part := range strings.Split(k, "/") {
		if !allowedComponent(part) || strings.HasPrefix(strings.ToLower(part), ".vela-") || strings.EqualFold(part, markerName) {
			return false
		}
	}
	return true
}
