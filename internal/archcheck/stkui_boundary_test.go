package archcheck_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestStkUIImportsOnlySantokkiStk enforces the strict .stk-only boundary:
// inside internal/ui/stkui/..., the ONLY permitted santokki import is
// github.com/NullPunktsystems/santokki/stk (no direct layout, op, widget, io,
// gpu, liquidglass, unit, f32, text, font, or app imports).
func TestStkUIImportsOnlySantokkiStk(t *testing.T) {
	const (
		santokkiPrefix = "github.com/NullPunktsystems/santokki/"
		allowedImport  = "github.com/NullPunktsystems/santokki/stk"
	)

	stkDir := filepath.Join(repoRoot(t), "internal", "ui", "stkui")
	fset := token.NewFileSet()
	var violations []string

	err := filepath.WalkDir(stkDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repoRoot(t), path)
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(p, santokkiPrefix) && p != allowedImport {
				pos := fset.Position(imp.Pos())
				violations = append(violations, rel+":"+itoa(pos.Line)+" forbidden direct santokki import "+p+" (only "+allowedImport+" is allowed)")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", stkDir, err)
	}
	if len(violations) > 0 {
		t.Fatalf("stkui boundary violations (SYUBIL024):\n%s", strings.Join(violations, "\n"))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
