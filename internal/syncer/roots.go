package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"vela/internal/engine"
)

func overlap(a, b string) bool {
	if !Mobile {
		a, b = filepath.ToSlash(a), filepath.ToSlash(b)
	}
	a, b = strings.ToLower(norm.NFC.String(a)), strings.ToLower(norm.NFC.String(b))
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

func validate(s Spec) error {
	if Mobile && (s.Mirror || s.Direction == "both" || s.Frequency != Manual) {
		return errOptions
	}
	if !validLocal(s.Local) || !validPath(s.Remote) || !engine.ValidName(s.Cloud) {
		return errChooseChild
	}
	if (s.FromCloud && s.Direction == "up") || (s.Mirror && s.Direction == "both") ||
		(s.Direction != "both" && s.Direction != "up" && s.Direction != "down") ||
		(s.Crypt != "" && !engine.ValidCryptMode(s.Crypt)) {
		return errOptions
	}
	if strings.ContainsAny(s.Exclude, "\r\n\x00") || len(s.Exclude) > 640 {
		return errExcludes
	}
	return nil
}

func (s *Service) checkRoots(spec Spec, id string) error {
	if s.testRoot != "" && (spec.Cloud != "TestCloud" || spec.Local != filepath.Join(s.testRoot, "Local") && spec.Local != filepath.Join(s.testRoot, "Restore")) {
		return errTestFolder
	}
	protected := append([]string{s.home, s.c.File}, s.sources...)
	if real, err := filepath.EvalSymlinks(s.c.File); err == nil && real != s.c.File {
		protected = append(protected, real)
	}
	for _, p := range protected {
		if root := diskRoot(spec.Local); root != "" && overlap(p, root) {
			return errPrivateRoot
		}
	}
	for _, t := range s.tasks {
		if id != t.ID && (overlap(t.Local, spec.Local) || strings.EqualFold(t.Cloud, spec.Cloud) && overlap(t.Remote, spec.Remote)) {
			return errOverlap
		}
	}
	return nil
}

func diskID(root string) (string, error) {
	resolved, e := filepath.EvalSymlinks(root)
	if e != nil || resolved != root {
		return "", errMissingLocal
	}
	info, e := os.Stat(root)
	if e != nil || !info.IsDir() {
		return "", errLocalUnavailable
	}
	return identity(root, info)
}

func checkLocal(ctx context.Context, t Task) error {
	if id, e := localID(ctx, t.Local); e != nil || id != t.LocalID {
		return errReplaced
	}
	return nil
}

func secureBackup(dir string) error {
	for _, p := range []string{filepath.Dir(filepath.Dir(dir)), filepath.Dir(dir), dir} {
		if err := os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
			return errHistoryDir
		}
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || !privateDir(p, st) {
			return errHistoryAccess
		}
	}
	return nil
}
