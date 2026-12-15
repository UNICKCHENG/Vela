package l10n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// User-visible text lives in internal/app/locales, never in Go code. Only
// the names of the languages and the table that reads tasks saved before
// 2026-12 may hold Han characters.
func TestNoHanText(t *testing.T) {
	allowed := map[string]bool{"languageNames": true, "legacySchedules": true, "legacyMessages": true, "legacyVerified": true}
	files, err := filepath.Glob("../*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no sources", err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				return !allowed[n.Names[0].Name]
			case *ast.BasicLit:
				text, _ := strconv.Unquote(n.Value)
				if n.Kind == token.STRING && strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
					t.Errorf("%s: %s belongs in internal/app/locales", fset.Position(n.Pos()), n.Value)
				}
			}
			return true
		})
	}
}
