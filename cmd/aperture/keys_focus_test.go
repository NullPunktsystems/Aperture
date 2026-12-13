package main

import (
	"image"
	"testing"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type stubISOSheetPanel struct {
	open bool
}

func (p *stubISOSheetPanel) ID() dock.PanelID                                    { return "blueprint_sheet" }
func (p *stubISOSheetPanel) Title() string                                       { return "Blueprint Sheet" }
func (p *stubISOSheetPanel) Layout(layout.Context, *theme.Theme) layout.Dimensions { return layout.Dimensions{} }
func (p *stubISOSheetPanel) IsISOSheetOpen() bool                                { return p.open }
func (p *stubISOSheetPanel) DismissISOSheet() bool {
	if !p.open {
		return false
	}
	p.open = false
	return true
}

func pumpShellKey(s *ideShell, r *input.Router, name key.Name, mods key.Modifiers) {
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      r.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	// Prime filters on frame 1 so Router routes the queued key event on frame 2.
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	r.Frame(&ops)

	r.Queue(key.Event{Name: name, Modifiers: mods, State: key.Press})
	ops.Reset()
	gtx.Ops = &ops
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	r.Frame(&ops)
}

func TestCSEDeleteKeyDeletesVerticesNotFuselage(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	origSnap := s.ctrl.Store.Snapshot()
	if origSnap == nil || len(origSnap.Geometry.Fuselages) == 0 {
		t.Fatalf("expected default aircraft with at least one fuselage")
	}
	origFusCount := len(origSnap.Geometry.Fuselages)

	// Open CSE on the active fuselage and prime one frame so sections sync into cse.Editor.
	s.ctrl.SetSelection(1, "", false)
	s.ctrl.SetLoopEditorOpen(true)

	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)

	lp, ok := s.registry["loop_editor"].(*panels.LoopEditorPanel)
	if !ok || lp == nil {
		t.Fatalf("expected loop_editor panel in registry")
	}

	// Select a CSE vertex, then simulate clicking a CSE checkbox so canvas focus is false.
	lp.SetSelectedVertices([]int{2})
	s.ctrl.SetCSEFocused(false)
	s.ctrl.SetTextInputFocused(false)
	if !lp.HasSelectedVertices() {
		t.Fatalf("expected CSE vertex to be selected before Del")
	}

	activeSta := s.ctrl.ActiveStation
	pumpShellKey(s, &router, key.NameDeleteForward, 0)

	afterSnap := s.ctrl.Store.Snapshot()
	if len(afterSnap.Geometry.Fuselages) != origFusCount {
		t.Fatalf("Del with CSE vertices selected deleted 3D fuselage: got %d fuselages, want %d",
			len(afterSnap.Geometry.Fuselages), origFusCount)
	}
	if lp.HasSelectedVertices() {
		t.Fatalf("expected CSE vertex selection to be cleared after vertex delete")
	}
	afterSec := afterSnap.Geometry.Fuselages[0].Sections[activeSta]
	if len(afterSec.ContourYZ) == 0 {
		t.Fatalf("expected active station ContourYZ to be materialized after vertex delete")
	}

	// Closing CSE must reset CSE focus flag.
	s.ctrl.SetCSEFocused(true)
	s.ctrl.SetLoopEditorOpen(false)
	if s.ctrl.IsCSEFocused() {
		t.Fatalf("SetLoopEditorOpen(false) must clear IsCSEFocused()")
	}
}

func TestEscPriorityOrder(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	isoStub := &stubISOSheetPanel{open: true}
	s.registry["blueprint_sheet"] = isoStub
	vp := s.registry["viewport"].(*panels.ViewportPanel)
	lp := s.registry["loop_editor"].(*panels.LoopEditorPanel)

	// Arm all layers simultaneously so each Esc press peels off exactly one layer in order.
	s.ctrl.SetSelection(1, "", false)
	s.ctrl.FocusSelectedPart()
	s.ctrl.ToggleMeasureTool()
	s.ctrl.Viewport.EditWingNodes = true
	s.ctrl.SliceActive = true
	s.ctrl.Viewport.ShowSectionBar = true
	s.ctrl.SetLoopEditorOpen(true)

	// Sync CSE sections once before selecting a vertex.
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 800)),
	}
	s.layoutWorkbench(gtx)
	s.handleGlobalKeys(gtx)
	router.Frame(&ops)

	lp.SetSelectedVertices([]int{1})
	s.openMenuIdx = 0
	vp.SetAddMenuOpen(true)
	s.ctrl.SetTextInputFocused(true)
	s.pluginsModalOpen = true

	// 1. Plugins modal closes first.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.pluginsModalOpen {
		t.Fatalf("step 1: expected pluginsModalOpen to close on Esc")
	}
	// Re-arm text input focus because closing plugins modal clears it; verify text input priority directly.
	s.ctrl.SetTextInputFocused(true)
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.IsTextInputFocused() {
		t.Fatalf("step 2: expected Esc to dismiss active text input")
	}
	if !vp.DismissOpenPopups() {
		t.Fatalf("step 2: expected viewport popup to remain open while dismissing text input")
	}
	vp.SetAddMenuOpen(true)

	// 3. Viewport popup closes before top menu.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.openMenuIdx != 0 {
		t.Fatalf("step 3: expected top menu to remain open while closing viewport popup")
	}

	// 4. Top menu closes before Blueprint ISO sheet.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.openMenuIdx != -1 {
		t.Fatalf("step 4: expected top menu to close on Esc")
	}
	if !isoStub.IsISOSheetOpen() {
		t.Fatalf("step 4: expected Blueprint ISO sheet to remain open")
	}

	// 5. Blueprint ISO sheet closes before CSE.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if isoStub.IsISOSheetOpen() {
		t.Fatalf("step 5: expected Blueprint ISO sheet to dismiss on Esc")
	}
	if !s.ctrl.ShowLoopEditor || !lp.HasSelectedVertices() {
		t.Fatalf("step 5: expected CSE and vertex selection to remain open")
	}

	// 6. CSE vertex selection clears before closing CSE dock.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if lp.HasSelectedVertices() {
		t.Fatalf("step 6: expected CSE vertex selection to clear on Esc")
	}
	if !s.ctrl.ShowLoopEditor {
		t.Fatalf("step 6: expected CSE dock to remain open after clearing vertex selection")
	}

	// 7. CSE dock closes before SliceActive.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.ShowLoopEditor {
		t.Fatalf("step 7: expected CSE dock to close on Esc")
	}
	if !s.ctrl.SliceActive {
		t.Fatalf("step 7: expected SliceActive to remain active")
	}

	// 8. SliceActive closes before EditWingNodes.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.SliceActive || s.ctrl.Viewport.ShowSectionBar {
		t.Fatalf("step 8: expected SliceActive and ShowSectionBar to clear on Esc")
	}
	if !s.ctrl.Viewport.EditWingNodes {
		t.Fatalf("step 8: expected EditWingNodes to remain active")
	}

	// 9. EditWingNodes closes before Measure tool.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.Viewport.EditWingNodes {
		t.Fatalf("step 9: expected EditWingNodes to clear on Esc")
	}
	if !s.ctrl.Viewport.RulerActive {
		t.Fatalf("step 9: expected Measure tool to remain active")
	}

	// 10. Measure tool closes before Part Focus Isolation.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.Viewport.RulerActive {
		t.Fatalf("step 10: expected Measure tool to close on Esc")
	}
	if !s.ctrl.IsFocusActive() {
		t.Fatalf("step 10: expected Part Focus Isolation to remain active")
	}

	// 11. Part Focus Isolation closes before gizmo tool reset.
	s.ctrl.SetRailTool("move")
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.IsFocusActive() {
		t.Fatalf("step 11: expected Part Focus Isolation to unfocus on Esc")
	}
	if s.ctrl.ActiveTool != "move" {
		t.Fatalf("step 11: expected gizmo tool 'move' to remain active, got %q", s.ctrl.ActiveTool)
	}

	// 12. Gizmo tool resets to "select" before clearing 3D selection.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("step 12: expected ActiveTool='select' on Esc, got %q", s.ctrl.ActiveTool)
	}
	if selComp, _ := s.ctrl.GetSelection(); selComp == 0 {
		t.Fatalf("step 12: expected 3D selection to remain intact before final Esc")
	}

	// 13. Final Esc clears 3D selection.
	pumpShellKey(s, &router, key.NameEscape, 0)
	if selComp, selHW := s.ctrl.GetSelection(); selComp != 0 || selHW != "" {
		t.Fatalf("step 13: expected 3D selection cleared on final Esc, got comp=%d hw=%q", selComp, selHW)
	}
}

func TestKeybindsVQuestionMarkAndMeasureNoMirrorCollision(t *testing.T) {
	s := newTestShell(t)
	var router input.Router

	// V switches tool back to select.
	s.ctrl.SetRailTool("move")
	pumpShellKey(s, &router, "V", 0)
	if s.ctrl.ActiveTool != "select" {
		t.Fatalf("V key: ActiveTool = %q, want select", s.ctrl.ActiveTool)
	}

	// M toggles Measure even when a 3D part is selected (does not mirror).
	s.ctrl.SetSelection(1, "", false)
	pumpShellKey(s, &router, "M", 0)
	if !s.ctrl.Viewport.RulerActive {
		t.Fatalf("M key: expected Measure tool active even with 3D selection")
	}
	pumpShellKey(s, &router, "M", 0)
	if s.ctrl.Viewport.RulerActive {
		t.Fatalf("second M key: expected Measure tool to toggle off")
	}

	// ? opens keyboard shortcuts modal.
	pumpShellKey(s, &router, "?", key.ModShift)
	if !s.shortcutsModal.IsOpen() {
		t.Fatalf("? key: expected shortcutsModal to open")
	}
}
