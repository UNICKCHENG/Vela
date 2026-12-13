package syncer

import (
	"context"
	"errors"
	"io/fs"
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
	if Mobile && (s.Mirror || s.Direction == "both" || s.Frequency != "手动") {
		return errors.New("同步选项无效")
	}
	if !validLocal(s.Local) || !validPath(s.Remote) || !engine.ValidName(s.Cloud) {
		return errors.New("请选择独立的子目录，路径不能包含冒号、换行或相对跳转")
	}
	if (s.FromCloud && s.Direction == "up") || (s.Mirror && s.Direction == "both") ||
		(s.Direction != "both" && s.Direction != "up" && s.Direction != "down") ||
		(s.Crypt != "" && s.Crypt != "full" && s.Crypt != "content") {
		return errors.New("同步选项无效")
	}
	if strings.ContainsAny(s.Exclude, "\r\n\x00") || len(s.Exclude) > 640 {
		return errors.New("排除规则无效")
	}
	return nil
}

func (s *Service) checkRoots(spec Spec, id string) error {
	if s.testRoot != "" && (spec.Cloud != "TestCloud" || spec.Local != filepath.Join(s.testRoot, "Local") && spec.Local != filepath.Join(s.testRoot, "Restore")) {
		return errors.New("本机测试只能选择测试目录中的 Local 或 Restore")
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
			return errors.New("目录与已有任务重叠")
		}
	}
	return nil
}

func diskID(root string) (string, error) {
	resolved, e := filepath.EvalSymlinks(root)
	if e != nil || resolved != root {
		return "", errors.New("本地目录不存在或包含符号链接")
	}
	info, e := os.Stat(root)
	if e != nil || !info.IsDir() {
		return "", errors.New("本地目录不可用")
	}
	return identity(root, info)
}

func checkLocal(ctx context.Context, t Task) error {
	id, e := localID(ctx, t.Local)
	if e != nil || id != t.LocalID {
		return errors.New("本地目录已替换或无法访问")
	}
	root := diskRoot(t.Local)
	if root == "" {
		return nil
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || !safeEntry(p) || d.Type()&os.ModeSymlink != 0 || !d.IsDir() && !d.Type().IsRegular() {
			return errors.New("本地存在符号链接、特殊文件或不可访问目录，请检查后重试")
		}
		return nil
	})
}

func secureBackup(dir string) error {
	for _, p := range []string{filepath.Dir(filepath.Dir(dir)), filepath.Dir(dir), dir} {
		if err := os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
			return errors.New("无法建立本地历史目录")
		}
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || !privateDir(p, st) {
			return errors.New("历史目录权限不安全")
		}
	}
	return nil
}
