// Package archcheck enforces Aperture's strict layered acyclic package DAG and
// headless-core isolation invariants using Go's stdlib go/parser.
package archcheck_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/uicheck"
)

const (
	modulePrefix   = "github.com/NullPunktsystems/Aperture/"
	gongjangPrefix = "github.com/NullPunktsystems/Gongjang-core/"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve caller path")
	}
	// internal/archcheck/dag_test.go -> repo root is ../..
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// collectImports walks the repository and maps each package's relative path
// (e.g. "pkg/geom/mesh") to its unique sorted non-test imports.
func collectImports(t *testing.T, root string) map[string][]string {
	t.Helper()
	fset := token.NewFileSet()
	pkgImports := make(map[string]map[string]struct{})

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == ".worktrees" || name == "testdata" || name == "docs" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		relDir, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		relDir = filepath.ToSlash(relDir)

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse imports %s: %v", path, err)
		}
		if pkgImports[relDir] == nil {
			pkgImports[relDir] = make(map[string]struct{})
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			pkgImports[relDir][p] = struct{}{}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}

	out := make(map[string][]string, len(pkgImports))
	for pkg, set := range pkgImports {
		list := make([]string, 0, len(set))
		for imp := range set {
			list = append(list, imp)
		}
		sort.Strings(list)
		out[pkg] = list
	}
	return out
}

func TestArchitectureInvariants(t *testing.T) {
	root := repoRoot(t)
	imports := collectImports(t, root)
	if len(imports) == 0 {
		t.Fatal("no Go packages discovered")
	}

	// 1. Verify zero imports of internal/... from any pkg/... package.
	// 2. Verify zero imports of gioui.org/... outside internal/ui/... and cmd/aperture.
	// 3. Verify zero imports of internal/ui/... or gongjang-core/pkg/ui/... from pkg/..., cmd/aperture-mcp, or cmd/aperture-cli.
	for pkg, imps := range imports {
		isPkg := strings.HasPrefix(pkg, "pkg/") || pkg == "pkg"
		isUIAllowed := strings.HasPrefix(pkg, "internal/ui") || pkg == "cmd/aperture" || strings.HasPrefix(pkg, "cmd/aperture/")
		isHeadlessCmd := pkg == "cmd/aperture-mcp" || pkg == "cmd/aperture-cli"

		for _, imp := range imps {
			if isPkg && strings.HasPrefix(imp, modulePrefix+"internal/") {
				t.Errorf("invariant violation: public package %q imports internal package %q", pkg, imp)
			}
			if !isUIAllowed && (strings.HasPrefix(imp, "gioui.org/") || strings.HasPrefix(imp, "github.com/NullPunktsystems/santokki/")) {
				t.Errorf("invariant violation: headless package %q imports Gio/Santokki UI %q", pkg, imp)
			}
			if (isPkg || isHeadlessCmd) && strings.HasPrefix(imp, modulePrefix+"internal/ui") {
				t.Errorf("invariant violation: headless package %q imports internal/ui %q", pkg, imp)
			}
			if (isPkg || isHeadlessCmd) && strings.HasPrefix(imp, gongjangPrefix+"pkg/ui") {
				t.Errorf("invariant violation: headless package %q imports gongjang-core UI %q", pkg, imp)
			}
		}
	}

	// 4. Layer 0 foundation packages (units, math3d, coord) now live in
	// github.com/NullPunktsystems/Gongjang-core/pkg/{units,math3d,coord} and cannot
	// import Aperture packages by Go module DAG construction. Verify no
	// remaining Aperture package re-introduces a local duplicate of them.
	for _, forbidden := range []string{"pkg/units", "pkg/math3d", "pkg/coord"} {
		if _, exists := imports[forbidden]; exists {
			t.Errorf("layer violation: %q must come from gongjang-core, not duplicated locally", forbidden)
		}
	}

	// 5. Verify strict acyclicity across all intra-module packages via DFS 3-color cycle detection.
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	color := make(map[string]int, len(imports))
	var stack []string

	var dfs func(u string)
	dfs = func(u string) {
		color[u] = visiting
		stack = append(stack, u)
		for _, imp := range imports[u] {
			if !strings.HasPrefix(imp, modulePrefix) {
				continue
			}
			v := strings.TrimPrefix(imp, modulePrefix)
			switch color[v] {
			case visiting:
				t.Errorf("dependency cycle detected: %s -> %s", strings.Join(stack, " -> "), v)
			case unvisited:
				dfs(v)
			}
		}
		stack = stack[:len(stack)-1]
		color[u] = visited
	}

	pkgs := make([]string, 0, len(imports))
	for p := range imports {
		pkgs = append(pkgs, p)
	}
	sort.Strings(pkgs)
	for _, p := range pkgs {
		if color[p] == unvisited {
			dfs(p)
		}
	}
	t.Logf("Verified acyclic DAG & headless isolation across %d Go packages", len(pkgs))
}

func TestUIVerticalCenteringInvariants(t *testing.T) {
	root := repoRoot(t)
	uiDir := filepath.Join(root, "internal", "ui")
	violations := uicheck.CheckDir(uiDir)
	for _, v := range violations {
		t.Errorf("uicheck violation: %s", v.String())
	}
	t.Logf("Verified uicheck vertical-centering invariants across %s (%d violations)", uiDir, len(violations))
}
