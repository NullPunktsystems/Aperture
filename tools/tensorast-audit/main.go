package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"text/tabwriter"

	tensorast "github.com/AdityaVG13/TensorAST/bindings/go"
)

type UndoWipeFinding struct {
	File          string `json:"file"`
	Line          int    `json:"line"`
	EnclosingFunc string `json:"enclosing_func"`
}
type CallSite struct {
	File string `json:"file"`
	Line int    `json:"line"`
}
type PanelFinding struct {
	Name   string     `json:"name"`
	File   string     `json:"file"`
	Line   int        `json:"line"`
	Status string     `json:"status"`
	Mounts []CallSite `json:"mounts,omitempty"`
}
type ExportFinding struct {
	Name     string `json:"name"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Status   string `json:"status"`
	Evidence string `json:"evidence,omitempty"`
}
type AuditSummary struct {
	UndoWipeViolations int  `json:"undo_wipe_violations"`
	OrphanPanels       int  `json:"orphan_panels"`
	TotalPanels        int  `json:"total_panels"`
	UngatedExports     int  `json:"ungated_exports"`
	TotalExports       int  `json:"total_exports"`
	Clean              bool `json:"clean"`
}
type Report struct {
	Root        string            `json:"root"`
	UndoWipes   []UndoWipeFinding `json:"undo_wipes"`
	Panels      []PanelFinding    `json:"panels"`
	ExportGates []ExportFinding   `json:"export_gates"`
	Summary     AuditSummary      `json:"summary"`
}
type exportRec struct {
	f     ExportFinding
	calls []string
}
type Auditor struct {
	lang                             *tensorast.Language
	qFuncDecls, qCalls, qExportDecls *tensorast.Query
}

func NewAuditor() (*Auditor, error) {
	lang, err := tensorast.LanguageNamed("go")
	if err != nil {
		return nil, fmt.Errorf("load go language: %w", err)
	}
	a := &Auditor{lang: lang}
	a.qFuncDecls, err = tensorast.NewQuery(lang, `(function_declaration name: (identifier) @fn)`)
	if err == nil {
		a.qCalls, err = tensorast.NewQuery(lang, `[(call_expression function: (identifier) @direct) (call_expression function: (selector_expression operand: (_) @recv field: (field_identifier) @method))]`)
	}
	if err == nil {
		a.qExportDecls, err = tensorast.NewQuery(lang, `[(function_declaration name: (identifier) @name body: (block) @body) (method_declaration name: (field_identifier) @name body: (block) @body)]`)
	}
	if err != nil {
		a.Close()
		return nil, fmt.Errorf("compile query: %w", err)
	}
	return a, nil
}

func (a *Auditor) Close() {
	if a != nil {
		a.qExportDecls.Close()
		a.qCalls.Close()
		a.qFuncDecls.Close()
		a.lang.Close()
	}
}

func (a *Auditor) Audit(root string) (*Report, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve root %q: %w", root, err)
	}
	files := globGoFiles(absRoot, "internal/ui/app/wave*_seams*.go", "internal/ui/app/cad_interop.go", "internal/ui/panels/*.go", "cmd/aperture/*.go")
	var mu sync.Mutex
	undoWipes := make([]UndoWipeFinding, 0)
	panels := make([]PanelFinding, 0)
	panelCalls := make(map[string][]CallSite)
	exportRecs := make([]exportRec, 0)
	err = a.forEachFile(absRoot, files, func(rel string, src []byte, tree *tensorast.Tree) error {
		isUndo := strings.HasPrefix(rel, "internal/ui/app/wave") && strings.Contains(rel, "_seams")
		isPanelDecl := strings.HasPrefix(rel, "internal/ui/panels/")
		isPanelScan := isPanelDecl || strings.HasPrefix(rel, "cmd/aperture/")
		if isUndo || isPanelScan {
			res, qErr := a.qCalls.Exec(tree, nil)
			if qErr != nil {
				return fmt.Errorf("query calls in %s: %w", rel, qErr)
			}
			mu.Lock()
			for _, m := range res.Matches {
				meth := capNode(m, "method")
				if isUndo && !meth.IsNull() && meth.Text(src) == "SetModel" {
					undoWipes = append(undoWipes, UndoWipeFinding{rel, int(meth.StartPoint().Row) + 1, enclosingFuncName(meth, src)})
				}
				if isPanelScan {
					n := meth
					if n.IsNull() {
						n = capNode(m, "direct")
					}
					if name := n.Text(src); isPanelCtor(name) {
						panelCalls[name] = append(panelCalls[name], CallSite{rel, int(n.StartPoint().Row) + 1})
					}
				}
			}
			mu.Unlock()
		}
		if isPanelDecl {
			res, qErr := a.qFuncDecls.Exec(tree, nil)
			if qErr != nil {
				return fmt.Errorf("query panel decls in %s: %w", rel, qErr)
			}
			mu.Lock()
			for _, m := range res.Matches {
				if n := capNode(m, "fn"); isPanelCtor(n.Text(src)) {
					panels = append(panels, PanelFinding{Name: n.Text(src), File: rel, Line: int(n.StartPoint().Row) + 1})
				}
			}
			mu.Unlock()
		}
		if isUndo || rel == "internal/ui/app/cad_interop.go" {
			lExports, qErr := a.extractExports(rel, src, tree)
			if qErr != nil {
				return qErr
			}
			mu.Lock()
			exportRecs = append(exportRecs, lExports...)
			mu.Unlock()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(undoWipes, func(a, b UndoWipeFinding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	orphans := finalizePanels(panels, panelCalls)
	exports, ungated := finalizeExports(exportRecs)
	return &Report{
		Root: root, UndoWipes: undoWipes, Panels: panels, ExportGates: exports,
		Summary: AuditSummary{len(undoWipes), orphans, len(panels), ungated, len(exports), len(undoWipes) == 0 && orphans == 0 && ungated == 0},
	}, nil
}

func (a *Auditor) forEachFile(root string, files []string, fn func(string, []byte, *tensorast.Tree) error) error {
	jobs := make(chan string, len(files))
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	fail := func(err error) { errMu.Lock(); firstErr = cmp.Or(firstErr, err); errMu.Unlock() }
	for range min(4, len(files)) {
		wg.Go(func() {
			p := tensorast.NewParser()
			defer p.Close()
			if err := p.SetLanguage(a.lang); err != nil {
				fail(fmt.Errorf("set language: %w", err))
				return
			}
			for path := range jobs {
				src, err := os.ReadFile(path)
				if err != nil {
					fail(fmt.Errorf("read %s: %w", path, err))
					return
				}
				tree, err := p.Parse(src, nil)
				if err != nil {
					fail(fmt.Errorf("parse %s: %w", path, err))
					return
				}
				rel, _ := filepath.Rel(root, path)
				err = fn(filepath.ToSlash(cmp.Or(rel, path)), src, tree)
				tree.Close()
				if err != nil {
					fail(err)
					return
				}
			}
		})
	}
	wg.Wait()
	return firstErr
}

func (a *Auditor) extractExports(rel string, src []byte, tree *tensorast.Tree) ([]exportRec, error) {
	res, err := a.qExportDecls.Exec(tree, nil)
	if err != nil {
		return nil, fmt.Errorf("query export decls in %s: %w", rel, err)
	}
	var out []exportRec
	for _, m := range res.Matches {
		nameN, bodyN := capNode(m, "name"), capNode(m, "body")
		if nameN.IsNull() || bodyN.IsNull() || !strings.HasPrefix(nameN.Text(src), "Export") {
			continue
		}
		bodyRes, err := a.qCalls.ExecNode(bodyN, src, nil)
		if err != nil {
			return nil, fmt.Errorf("query export body in %s: %w", rel, err)
		}
		r := exportRec{f: ExportFinding{Name: nameN.Text(src), File: rel, Line: int(nameN.StartPoint().Row) + 1, Status: "UNGATED"}}
		for _, bm := range bodyRes.Matches {
			recv := capNode(bm, "recv").Text(src)
			callee := cmp.Or(capNode(bm, "method").Text(src), capNode(bm, "direct").Text(src))
			if ev, ok := gateEvidence(recv, callee); ok {
				r.f.Status, r.f.Evidence = "GATED", cmp.Or(r.f.Evidence, ev)
			} else if callee != "" {
				r.calls = append(r.calls, callee)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func finalizePanels(panels []PanelFinding, calls map[string][]CallSite) int {
	orphans := 0
	for i := range panels {
		mounts := calls[panels[i].Name]
		slices.SortFunc(mounts, func(a, b CallSite) int { return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line)) })
		if mounts = slices.Compact(mounts); len(mounts) > 0 {
			panels[i].Status, panels[i].Mounts = "MOUNTED", mounts
		} else {
			panels[i].Status, orphans = "ORPHAN", orphans+1
		}
	}
	slices.SortFunc(panels, func(a, b PanelFinding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
	return orphans
}

func finalizeExports(recs []exportRec) ([]ExportFinding, int) {
	gated := make(map[string]bool, len(recs))
	for _, r := range recs {
		gated[r.f.Name] = r.f.Status == "GATED"
	}
	for changed := true; changed; {
		changed = false
		for i := range recs {
			if recs[i].f.Status != "GATED" {
				for _, c := range recs[i].calls {
					if gated[c] {
						recs[i].f.Status, recs[i].f.Evidence, gated[recs[i].f.Name], changed = "GATED", "via "+c, true, true
						break
					}
				}
			}
		}
	}
	out, ungated := make([]ExportFinding, len(recs)), 0
	for i, r := range recs {
		out[i] = r.f
		if r.f.Status == "UNGATED" {
			ungated++
		}
	}
	slices.SortFunc(out, func(a, b ExportFinding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
	return out, ungated
}

func capNode(m tensorast.QueryMatch, name string) tensorast.Node {
	for _, c := range m.Captures {
		if c.Name == name {
			return c.Node
		}
	}
	return tensorast.Node{}
}

func gateEvidence(recv, name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if recv == "" {
		return name, strings.Contains(name, "CheckExport")
	}
	return recv + "." + name, recv == "evalgate" || strings.Contains(name, "CheckExport") || (recv == "cad" && strings.HasPrefix(name, "Export"))
}

func enclosingFuncName(n tensorast.Node, src []byte) string {
	for cur := n.Parent(); !cur.IsNull(); cur = cur.Parent() {
		if cur.Kind() == "method_declaration" || cur.Kind() == "function_declaration" {
			if name := cur.ChildByFieldName("name"); !name.IsNull() {
				return name.Text(src)
			}
		}
	}
	return "<top-level>"
}

func isPanelCtor(name string) bool {
	return len(name) > len("NewPanel") && strings.HasPrefix(name, "New") && strings.HasSuffix(name, "Panel")
}

func globGoFiles(root string, patterns ...string) []string {
	var out []string
	for _, pat := range patterns {
		matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(pat)))
		out = append(out, slices.DeleteFunc(matches, func(m string) bool { return strings.HasSuffix(m, "_test.go") })...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func renderTable(w io.Writer, r *Report) {
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "=== TensorAST Wave 7 Audit (%s) ===\n\n[Check 1] Undo-Wipe Guard: %d violation(s)\n", r.Root, len(r.UndoWipes))
	for i, u := range r.UndoWipes {
		if i == 0 {
			fmt.Fprintln(tw, "  LOCATION\tENCLOSING FUNC")
		}
		fmt.Fprintf(tw, "  %s:%d\t%s\n", u.File, u.Line, u.EnclosingFunc)
	}
	fmt.Fprintf(tw, "\n[Check 2] Orphan-Panel Detector: %d orphan(s) / %d total\n", r.Summary.OrphanPanels, r.Summary.TotalPanels)
	for i, p := range r.Panels {
		if i == 0 {
			fmt.Fprintln(tw, "  STATUS\tCONSTRUCTOR\tDECL\tMOUNT SITES")
		}
		sites := make([]string, 0, len(p.Mounts))
		for _, m := range p.Mounts {
			sites = append(sites, fmt.Sprintf("%s:%d", m.File, m.Line))
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s:%d\t%s\n", p.Status, p.Name, p.File, p.Line, cmp.Or(strings.Join(sites, ", "), "-"))
	}
	fmt.Fprintf(tw, "\n[Check 3] Export Gate Surface Inventory: %d ungated / %d total\n", r.Summary.UngatedExports, r.Summary.TotalExports)
	for i, e := range r.ExportGates {
		if i == 0 {
			fmt.Fprintln(tw, "  STATUS\tSYMBOL\tDECL\tEVIDENCE")
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s:%d\t%s\n", e.Status, e.Name, e.File, e.Line, cmp.Or(e.Evidence, "-"))
	}
	fmt.Fprintf(tw, "\nSummary: undo_wipes=%d orphan_panels=%d ungated_exports=%d clean=%v\n",
		r.Summary.UndoWipeViolations, r.Summary.OrphanPanels, r.Summary.UngatedExports, r.Summary.Clean)
	_ = tw.Flush()
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tensorast-audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root, jsonOut, strict := fs.String("root", ".", "Aperture repo root"), fs.Bool("json", false, "JSON output"), fs.Bool("strict", false, "non-zero exit on findings")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	a, err := NewAuditor()
	if err == nil {
		defer a.Close()
		var report *Report
		if report, err = a.Audit(*root); err == nil {
			if *jsonOut {
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				err = enc.Encode(report)
			} else {
				renderTable(stdout, report)
			}
			if err == nil && *strict && !report.Summary.Clean {
				return 1
			}
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "tensorast-audit: %v\n", err)
		return 2
	}
	return 0
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
