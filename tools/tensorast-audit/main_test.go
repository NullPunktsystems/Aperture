package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeFixture(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
}

func TestCheck1UndoWipeGuard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"internal/ui/app/wave4_seams.go": `package app
type Controller struct{}
func (c *Controller) ApplyParenting(next any) error {
	return c.SetModel(next)
}
`,
		"internal/ui/app/wave4_seams_test.go": `package app
func testOnly(c *Controller, next any) {
	c.SetModel(next)
}
`,
	})

	a, err := NewAuditor()
	if err != nil {
		t.Fatalf("NewAuditor: %v", err)
	}
	defer a.Close()

	rep, err := a.Audit(dir)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if len(rep.UndoWipes) != 1 {
		t.Fatalf("UndoWipes = %+v, want 1 violation", rep.UndoWipes)
	}
	got := rep.UndoWipes[0]
	if got.File != "internal/ui/app/wave4_seams.go" || got.Line != 4 || got.EnclosingFunc != "ApplyParenting" {
		t.Errorf("got %+v, want wave4_seams.go:4 ApplyParenting", got)
	}

	// Replacing SetModel with ApplyCommand clears Check 1.
	writeFixture(t, dir, map[string]string{
		"internal/ui/app/wave4_seams.go": `package app
type Controller struct{}
func (c *Controller) ApplyParenting(next any) error {
	return c.ApplyCommand(next)
}
`,
	})
	rep, err = a.Audit(dir)
	if err != nil {
		t.Fatalf("Audit (clean): %v", err)
	}
	if len(rep.UndoWipes) != 0 || !rep.Summary.Clean {
		t.Errorf("expected clean report after ApplyCommand, got %+v", rep.Summary)
	}
}

func TestCheck2OrphanPanelDetector(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"internal/ui/panels/orphan.go": `package panels
func NewOrphanPanel() any { return nil }
func NewMountedPanel() any { return nil }
func NewCmdMountedPanel() any { return nil }
`,
		"internal/ui/panels/panels.go": `package panels
func NewRegistry() { _ = NewMountedPanel() }
`,
		"cmd/aperture/main_part2.go": `package main
func mountPanels() { _ = panels.NewCmdMountedPanel() }
`,
	})

	a, err := NewAuditor()
	if err != nil {
		t.Fatalf("NewAuditor: %v", err)
	}
	defer a.Close()

	rep, err := a.Audit(dir)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Summary.TotalPanels != 3 || rep.Summary.OrphanPanels != 1 {
		t.Fatalf("summary = %+v, want 3 total / 1 orphan", rep.Summary)
	}
	byName := map[string]PanelFinding{}
	for _, p := range rep.Panels {
		byName[p.Name] = p
	}
	if byName["NewOrphanPanel"].Status != "ORPHAN" {
		t.Errorf("NewOrphanPanel = %+v, want ORPHAN", byName["NewOrphanPanel"])
	}
	if p := byName["NewMountedPanel"]; p.Status != "MOUNTED" || len(p.Mounts) != 1 || p.Mounts[0].File != "internal/ui/panels/panels.go" {
		t.Errorf("NewMountedPanel = %+v, want MOUNTED in panels.go", p)
	}
	if p := byName["NewCmdMountedPanel"]; p.Status != "MOUNTED" || len(p.Mounts) != 1 || p.Mounts[0].File != "cmd/aperture/main_part2.go" {
		t.Errorf("NewCmdMountedPanel = %+v, want MOUNTED in cmd/aperture/main_part2.go", p)
	}

	// Mount the orphan panel in panels.go -> 0 orphans.
	writeFixture(t, dir, map[string]string{
		"internal/ui/panels/panels.go": `package panels
func NewRegistry() { _ = NewMountedPanel(); _ = NewOrphanPanel() }
`,
	})
	rep, err = a.Audit(dir)
	if err != nil {
		t.Fatalf("Audit (mounted): %v", err)
	}
	if rep.Summary.OrphanPanels != 0 || !rep.Summary.Clean {
		t.Errorf("expected 0 orphans, got %+v", rep.Summary)
	}
}

func TestCheck3ExportGateInventory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"internal/ui/app/cad_interop.go": `package app
type Controller struct{}
func (c *Controller) ExportFoo() error {
	return rawWrite()
}
func (c *Controller) ExportVSP() error {
	return cad.ExportOpenVSP3()
}
func (c *Controller) ExportVSPAsync() {
	go func() { _ = c.ExportVSP() }()
}
func (c *Controller) ExportWithGate() error {
	if err := evalgate.CheckExport(); err != nil { return err }
	return nil
}
`,
	})

	a, err := NewAuditor()
	if err != nil {
		t.Fatalf("NewAuditor: %v", err)
	}
	defer a.Close()

	rep, err := a.Audit(dir)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if rep.Summary.TotalExports != 4 || rep.Summary.UngatedExports != 1 {
		t.Fatalf("summary = %+v, want 4 total / 1 ungated", rep.Summary)
	}
	byName := map[string]ExportFinding{}
	for _, e := range rep.ExportGates {
		byName[e.Name] = e
	}
	if byName["ExportFoo"].Status != "UNGATED" {
		t.Errorf("ExportFoo = %+v, want UNGATED", byName["ExportFoo"])
	}
	if byName["ExportVSP"].Status != "GATED" || byName["ExportVSP"].Evidence != "cad.ExportOpenVSP3" {
		t.Errorf("ExportVSP = %+v, want GATED via cad.ExportOpenVSP3", byName["ExportVSP"])
	}
	if byName["ExportVSPAsync"].Status != "GATED" || byName["ExportVSPAsync"].Evidence != "via ExportVSP" {
		t.Errorf("ExportVSPAsync = %+v, want GATED via ExportVSP", byName["ExportVSPAsync"])
	}
	if byName["ExportWithGate"].Status != "GATED" || byName["ExportWithGate"].Evidence != "evalgate.CheckExport" {
		t.Errorf("ExportWithGate = %+v, want GATED via evalgate.CheckExport", byName["ExportWithGate"])
	}
}

func TestCLIJSONAndStrictExitCodes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"internal/ui/app/wave4_seams.go": `package app
func (c *Controller) Bad() { c.SetModel(nil) }
`,
	})

	var out, errBuf bytes.Buffer
	if code := run([]string{"--root", dir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("non-strict exit = %d (stderr=%q), want 0", code, errBuf.String())
	}
	var rep Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}
	if rep.Summary.UndoWipeViolations != 1 || rep.Summary.Clean {
		t.Errorf("unexpected JSON summary: %+v", rep.Summary)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--root", dir, "--strict"}, &out, &errBuf); code != 1 {
		t.Fatalf("strict exit on violation = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "Undo-Wipe Guard: 1 violation(s)") {
		t.Errorf("table output missing check 1 header:\n%s", out.String())
	}

	// Clean fixture -> strict exits 0.
	cleanDir := t.TempDir()
	writeFixture(t, cleanDir, map[string]string{
		"internal/ui/app/wave4_seams.go": `package app
func (c *Controller) Good() { c.ApplyCommand(nil) }
`,
	})
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"--root", cleanDir, "--strict"}, &out, &errBuf); code != 0 {
		t.Fatalf("strict exit on clean = %d (stderr=%q), want 0", code, errBuf.String())
	}
}

func TestConcurrentAuditUnderRace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeFixture(t, dir, map[string]string{
		"internal/ui/app/wave4_seams.go": `package app
func (c *Controller) Mutate() { c.SetModel(nil) }
`,
		"internal/ui/panels/p.go": `package panels
func NewAlphaPanel() any { return nil }
func NewRegistry() { _ = NewAlphaPanel() }
`,
		"internal/ui/app/cad_interop.go": `package app
func (c *Controller) ExportSTEP() error { return cad.ExportSTEP() }
`,
	})

	a, err := NewAuditor()
	if err != nil {
		t.Fatalf("NewAuditor: %v", err)
	}
	defer a.Close()

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 4 {
				rep, err := a.Audit(dir)
				if err != nil {
					t.Errorf("concurrent Audit: %v", err)
					return
				}
				if rep.Summary.UndoWipeViolations != 1 || rep.Summary.OrphanPanels != 0 || rep.Summary.UngatedExports != 0 {
					t.Errorf("unexpected concurrent summary: %+v", rep.Summary)
				}
			}
		})
	}
	wg.Wait()
}

func TestLiveApertureSmoke(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(repoRoot, "internal", "ui", "app")); err != nil {
		t.Skipf("skipping live Aperture smoke test: %v", err)
	}

	a, err := NewAuditor()
	if err != nil {
		t.Fatalf("NewAuditor: %v", err)
	}
	defer a.Close()

	rep, err := a.Audit(repoRoot)
	if err != nil {
		t.Fatalf("Audit(%s): %v", repoRoot, err)
	}
	if rep.Summary.TotalPanels == 0 {
		t.Errorf("expected >0 panel constructors in live Aperture repo")
	}
	if rep.Summary.TotalExports == 0 {
		t.Errorf("expected >0 Export* symbols in live Aperture repo")
	}
}
