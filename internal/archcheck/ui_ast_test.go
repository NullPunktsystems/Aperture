package archcheck_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

type uiASTViolation struct {
	File string
	Line int
	Rule string
	Msg  string
}

func (v uiASTViolation) String() string {
	return fmt.Sprintf("%s:%d [%s]: %s", v.File, v.Line, v.Rule, v.Msg)
}

// isWhitelistedCanvasFile returns true ONLY for explicit 2D/3D canvas and
// blueprint rendering files allowed to use raw Gio styling primitives.
func isWhitelistedCanvasFile(filename string) bool {
	base := filepath.Base(filename)
	return strings.HasPrefix(base, "viewport_") || strings.HasPrefix(base, "blueprint_")
}

// checkUIASTFile runs the three hard anti-slop AST rules against a single Go
// source file:
//   - Rule A: no direct "gioui.org/widget/material" imports outside whitelist.
//   - Rule B: no hardcoded non-empty color.NRGBA{...} composite literals outside
//     whitelist (zero-value color.NRGBA{} sentinel args are allowed).
//   - Rule C: no ad-hoc widget.Clickable + clip.RRect/clip.UniformRRect custom
//     button/pill wrappers outside whitelist.
func checkUIASTFile(filename string, src any) ([]uiASTViolation, error) {
	if isWhitelistedCanvasFile(filename) {
		return nil, nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}

	var violations []uiASTViolation
	add := func(pos token.Pos, rule, msg string) {
		p := fset.Position(pos)
		violations = append(violations, uiASTViolation{
			File: filename,
			Line: p.Line,
			Rule: rule,
			Msg:  msg,
		})
	}

	// Track local import aliases for gioui.org/widget, gioui.org/op/clip, image/color.
	colorPkg := "color"
	widgetPkg := "widget"
	clipPkg := "clip"
	layoutPkg := "layout"

	for _, imp := range f.Imports {
		path := strings.Trim(imp.Path.Value, `"`)
		if path == "gioui.org/widget/material" {
			add(imp.Pos(), "RuleA-NoMaterialImport", `direct import of "gioui.org/widget/material" is banned outside viewport_*.go/blueprint_*.go; use Gongjang-core/pkg/ui/components or panel primitives`)
		}
		if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
			switch path {
			case "image/color":
				colorPkg = imp.Name.Name
			case "gioui.org/widget":
				widgetPkg = imp.Name.Name
			case "gioui.org/op/clip":
				clipPkg = imp.Name.Name
			case "gioui.org/layout":
				layoutPkg = imp.Name.Name
			}
		}
	}

	// Rule B: ban non-empty color.NRGBA{...} composite literals.
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok || len(cl.Elts) == 0 {
			return true
		}
		if isSelector(cl.Type, colorPkg, "NRGBA") {
			add(cl.Pos(), "RuleB-NoHardcodedNRGBA", "hardcoded color.NRGBA{...} literal is banned; use th.Pal.* theme tokens")
		}
		return true
	})

	// Rule C: ban ad-hoc widget.Clickable + clip.RRect/clip.UniformRRect custom
	// button/pill wrappers.
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		// Case 1: Function taking widget.Clickable / *widget.Clickable parameter
		// and painting clip.RRect / clip.UniformRRect in its body.
		if funcHasClickableParam(fn, widgetPkg) {
			if pos, found := firstRRectPos(fn.Body, clipPkg); found {
				add(pos, "RuleC-NoAdHocClickableRRect", fmt.Sprintf("function %q combines widget.Clickable with clip.RRect/UniformRRect; use Gongjang-core/pkg/ui/components primitives", fn.Name.Name))
				continue
			}
		}
		// Case 2: Inline clickable Layout callback (e.g. clk.Layout(gtx, func(...) { clip.UniformRRect(...) }))
		// where receiver is not a layout.* wiring type.
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Layout" || len(call.Args) != 2 {
				return true
			}
			cb, ok := call.Args[1].(*ast.FuncLit)
			if !ok || isLayoutExpr(sel.X, layoutPkg) {
				return true
			}
			if pos, found := firstRRectPos(cb.Body, clipPkg); found {
				add(pos, "RuleC-NoAdHocClickableRRect", "ad-hoc .Layout(gtx, func) wrapper paints clip.RRect/UniformRRect; use Gongjang-core/pkg/ui/components primitives")
				return false
			}
			return true
		})
	}

	return violations, nil
}

func isSelector(expr ast.Expr, pkgName, selName string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != selName {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkgName
}

func isLayoutExpr(expr ast.Expr, layoutPkg string) bool {
	switch e := expr.(type) {
	case *ast.CompositeLit:
		if sel, ok := e.Type.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == layoutPkg {
				return true
			}
		}
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && id.Name == layoutPkg {
			return true
		}
	}
	return false
}

func funcHasClickableParam(fn *ast.FuncDecl, widgetPkg string) bool {
	if fn.Type == nil || fn.Type.Params == nil {
		return false
	}
	for _, field := range fn.Type.Params.List {
		t := field.Type
		if star, ok := t.(*ast.StarExpr); ok {
			t = star.X
		}
		if isSelector(t, widgetPkg, "Clickable") {
			return true
		}
	}
	return false
}

func firstRRectPos(node ast.Node, clipPkg string) (token.Pos, bool) {
	var found token.Pos
	ast.Inspect(node, func(n ast.Node) bool {
		if found.IsValid() {
			return false
		}
		switch x := n.(type) {
		case *ast.CompositeLit:
			if isSelector(x.Type, clipPkg, "RRect") {
				found = x.Pos()
				return false
			}
		case *ast.CallExpr:
			if isSelector(x.Fun, clipPkg, "UniformRRect") {
				found = x.Pos()
				return false
			}
		}
		return true
	})
	return found, found.IsValid()
}

func checkUIASTDir(root string) ([]uiASTViolation, error) {
	var all []uiASTViolation
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			rel = path
		}
		relSlash := filepath.ToSlash(rel)
		// Temporary Gate-0 deferral: np-vv Gate 0 protects *license*.go files.
		// Follow-up in the next authorized license wave: swap the 2 lines in
		// panels/license_notice.go (material.Body2 -> panelLabel, CenteredLabel -> panelCenteredLabel)
		// and remove this deferral.
		if relSlash == "panels/license_notice.go" {
			return nil
		}
		viols, err := checkUIASTFile(path, nil)
		if err != nil {
			return fmt.Errorf("parse %s: %w", rel, err)
		}
		for i := range viols {
			viols[i].File = relSlash
		}
		all = append(all, viols...)
		return nil
	})
	return all, err
}

func TestUIAntiSlopASTInvariants(t *testing.T) {
	root := repoRoot(t)
	uiDir := filepath.Join(root, "internal", "ui")
	violations, err := checkUIASTDir(uiDir)
	if err != nil {
		t.Fatalf("checkUIASTDir(%s): %v", uiDir, err)
	}
	for _, v := range violations {
		t.Errorf("UI AST violation: %s", v.String())
	}
	t.Logf("Verified UI AST anti-slop invariants across %s (%d violations)", uiDir, len(violations))
}

func TestUIAntiSlopASTRules_SyntheticFixtures(t *testing.T) {
	cases := []struct {
		name      string
		filename  string
		src       string
		wantRules []string
	}{
		{
			name:     "RuleA_BlocksMaterialImport",
			filename: "panels/bad_panel.go",
			src: `package panels
import "gioui.org/widget/material"
var _ = material.Body2
`,
			wantRules: []string{"RuleA-NoMaterialImport"},
		},
		{
			name:     "RuleB_BlocksHardcodedNRGBA",
			filename: "panels/bad_color.go",
			src: `package panels
import "image/color"
var bad = color.NRGBA{R: 255, G: 0, B: 0, A: 255}
`,
			wantRules: []string{"RuleB-NoHardcodedNRGBA"},
		},
		{
			name:     "RuleB_AllowsZeroValueNRGBASentinel",
			filename: "panels/ok_sentinel.go",
			src: `package panels
import "image/color"
var zero = color.NRGBA{}
`,
			wantRules: nil,
		},
		{
			name:     "RuleC_BlocksClickableParamWithRRect",
			filename: "panels/bad_btn.go",
			src: `package panels
import (
	"image"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"
)
func adHocBtn(gtx layout.Context, clk *widget.Clickable) layout.Dimensions {
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		_ = clip.UniformRRect(image.Rect(0, 0, 10, 10), 2)
		return layout.Dimensions{}
	})
}
`,
			wantRules: []string{"RuleC-NoAdHocClickableRRect"},
		},
		{
			name:     "RuleC_BlocksInlineClickableLayoutRRect",
			filename: "panels/bad_inline_pill.go",
			src: `package panels
import (
	"image"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/widget"
)
type p struct{ clk widget.Clickable }
func (x *p) draw(gtx layout.Context) layout.Dimensions {
	return x.clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		_ = clip.RRect{Rect: image.Rect(0, 0, 20, 10), NE: 2, NW: 2, SE: 2, SW: 2}
		return layout.Dimensions{}
	})
}
`,
			wantRules: []string{"RuleC-NoAdHocClickableRRect"},
		},
		{
			name:     "Whitelist_AllowsViewportFile",
			filename: "panels/viewport_gizmo.go",
			src: `package panels
import (
	"image/color"
	"gioui.org/widget/material"
)
var _ = material.Body2
var _ = color.NRGBA{R: 10, G: 20, B: 30, A: 255}
`,
			wantRules: nil,
		},
		{
			name:     "Whitelist_AllowsBlueprintFile",
			filename: "panels/blueprint_sheet.go",
			src: `package panels
import (
	"image/color"
	"gioui.org/widget/material"
)
var _ = material.Body2
var _ = color.NRGBA{R: 10, G: 20, B: 30, A: 255}
`,
			wantRules: nil,
		},
		{
			name:     "Valid80_20_AllowsLayoutFlexInsetAndClipRect",
			filename: "panels/good_panel.go",
			src: `package panels
import (
	"image"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)
func goodPanel(gtx layout.Context) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, thPalBg(), clip.Rect{Max: image.Pt(10, 1)}.Op())
				return layout.Dimensions{}
			}),
		)
	})
}
`,
			wantRules: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkUIASTFile(tc.filename, tc.src)
			if err != nil {
				t.Fatalf("checkUIASTFile: %v", err)
			}
			if len(got) != len(tc.wantRules) {
				t.Fatalf("got %d violations %v, want %d %v", len(got), got, len(tc.wantRules), tc.wantRules)
			}
			for i, want := range tc.wantRules {
				if got[i].Rule != want {
					t.Errorf("violation[%d].Rule = %q, want %q", i, got[i].Rule, want)
				}
			}
		})
	}
}
