package expressionlanguage_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRootPackageUsesStdlibOnlyAndNoReflect guards both portability
// (GOARCH=386 clean, no go.laravel.com or third-party dependencies) and the
// core security invariant: the root expressionlanguage package must never
// import reflect for arbitrary field or method access.
func TestRootPackageUsesStdlibOnlyAndNoReflect(t *testing.T) {
	t.Parallel()

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read root dir: %v", err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(".", name)
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		checked++
		for _, imp := range file.Imports {
			importPath := strings.Trim(imp.Path.Value, `"`)
			if importPath == "reflect" {
				t.Errorf("%s imports reflect; core engine must never use reflection", path)
			}
			firstSeg, _, _ := strings.Cut(importPath, "/")
			if strings.Contains(firstSeg, ".") {
				t.Errorf("%s imports non-stdlib package %q; root core must stay stdlib-only", path, importPath)
			}
		}
	}
	if checked == 0 {
		t.Fatal("expected at least one Go source file in root package")
	}
}
