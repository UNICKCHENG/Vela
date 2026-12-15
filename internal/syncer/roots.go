package syncer

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"vela/internal/engine"
)

// folderKey is how a case-insensitive disk or cloud names a path.
func folderKey(p string) string {
	if !Mobile {
		p = filepath.ToSlash(p)
	}
	return strings.ToLower(norm.NFC.String(p))
}

func overlap(a, b string) bool {
	a, b = folderKey(a), folderKey(b)
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// clash reports why two syncs can't coexist. Like separate rclone jobs,
// one local folder may sync to several clouds as long as each sync only
// sends from it: two syncs writing cloud files into one folder would
// overwrite each other's. Nested folders and overlapping cloud folders of
// one account never coexist.
func clash(a, b Spec) error {
	if strings.EqualFold(a.Cloud, b.Cloud) && overlap(a.Remote, b.Remote) {
		return errOverlap
	}
	if !overlap(a.Local, b.Local) {
		return nil
	}
	if folderKey(a.Local) != folderKey(b.Local) {
		return errOverlap
	}
	if a.Direction == "down" || b.Direction == "down" {
		return errSharedDownload
	}
	return nil
}

func validate(s Spec) error {
	if Mobile && (s.Mirror || s.Direction == "both" || s.Frequency != Manual) {
		return errOptions
	}
	if !validLocal(s.Local) || !validPath(s.Remote) || !engine.ValidName(s.Cloud) {
		return errChooseChild
	}
	if (s.Mirror && s.Direction == "both") ||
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
		if id == t.ID {
			continue
		}
		if err := clash(t.Spec, spec); err != nil {
			return err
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
