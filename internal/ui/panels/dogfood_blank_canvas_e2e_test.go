package panels

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func dogfoodFrameCtx(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops: &ops,
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

func writeDogfoodSeligDat(t *testing.T) string {
	t.Helper()
	// Valid closed Selig-format NACA 2412 coordinates (TE -> LE -> TE).
	af, err := airfoil.FromSpec(model.AirfoilSpec{Type: "naca4", Code: "2412"}, 31)
	if err != nil {
		t.Fatalf("generate NACA 2412 coords: %v", err)
	}
	var sb strings.Builder
	sb.WriteString("DOGFOOD-SELIG-2412\n")
	for _, p := range af.Points {
		sb.WriteString(fmt.Sprintf("  %.6f  %.6f\n", p.X, p.Y))
	}
	path := filepath.Join(t.TempDir(), "dogfood_2412.dat")
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		t.Fatalf("write selig .dat: %v", err)
	}
	return path
}

func TestDogfoodUX_BlankCanvasFullHeadlessJourney(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CloseIntentBridge()
		ctrl.Close()
	})

	// 1. Strictly start from New Blank Aircraft (0 presets, 0 parts).
	blank := kinematics.NewBlankAircraft("Dogfood-Blank-UAV", "uav")
	ctrl.SetModel(blank)
	th := theme.New()
	reg := NewRegistry(ctrl)

	// Verify 0-part blank canvas renders cleanly across all registered panels without panic or nil deref.
	for id, p := range reg {
		dims := p.Layout(dogfoodFrameCtx(1024, 680), th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("0-part blank canvas panel %s returned degenerate dims %+v", id, dims.Size)
		}
	}

	// 2. Add parts (+ Part fuselage/wings/nosecone/nacelle/propeller, + Hardware).
	ctrl.AddFuselageRingPrimitive(32, false)
	if !ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.25) {
		t.Fatalf("SetFuselageEndCap(front, round) failed")
	}
	if !ctrl.SetFuselageEndCap(0, true, model.FuselageCapPoint, 0.30) {
		t.Fatalf("SetFuselageEndCap(rear, point) failed")
	}
	if !ctrl.AddNoseconePrimitive("von_karman", 0.35, 0.18) {
		t.Fatalf("AddNoseconePrimitive failed")
	}
	ctrl.AddWingPrimitive("main_wing", "Main Wing", 2.0, 0.32, 0.20, 0.08, 0.05, true, math3d.Vec3{X: 0.45, Y: 0.0, Z: 0.02})
	ctrl.AddWingPrimitive("hstab", "Horizontal Tail", 0.65, 0.18, 0.12, 0.05, 0.0, true, math3d.Vec3{X: 1.35, Y: 0.0, Z: 0.04})
	ctrl.AddWingPrimitive("vstab", "Vertical Tail", 0.35, 0.20, 0.12, 0.15, math.Pi/2, false, math3d.Vec3{X: 1.35, Y: 0.0, Z: 0.05})
	if !ctrl.AddNacellePrimitive() {
		t.Fatalf("AddNacellePrimitive failed")
	}
	if !ctrl.AddPropellerPrimitive() {
		t.Fatalf("AddPropellerPrimitive failed")
	}
	cat := hardware.Catalog()
	if len(cat) == 0 {
		t.Fatalf("empty hardware catalog")
	}
	if _, err := ctrl.AddHardwareFromCatalog(cat[0].ID); err != nil {
		t.Fatalf("AddHardwareFromCatalog(%q): %v", cat[0].ID, err)
	}

	// 3. Import inline Selig .dat airfoil, delete source .dat, apply to main wing, verify portability.
	datPath := writeDogfoodSeligDat(t)
	seligSpec, err := ImportSeligDatFromPath(datPath)
	if err != nil {
		t.Fatalf("ImportSeligDatFromPath: %v", err)
	}
	if !strings.Contains(seligSpec.FileRef, "\n") {
		t.Fatalf("expected inline multi-line .dat data in FileRef, got %q", seligSpec.FileRef)
	}
	if err := os.Remove(datPath); err != nil {
		t.Fatalf("remove temp .dat: %v", err)
	}
	if _, err := airfoil.FromSpec(seligSpec, 31); err != nil {
		t.Fatalf("airfoil.FromSpec after deleting source .dat failed: %v", err)
	}
	origAirfoil := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Airfoil
	applyAirfoilCmd := &model.FuncCommand{
		CmdID: "dogfood-selig-airfoil",
		Desc:  "Apply inline Selig .dat airfoil",
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].Airfoil = seligSpec
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].Airfoil = origAirfoil
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(applyAirfoilCmd); err != nil {
		t.Fatalf("CommitEditInteractive(selig airfoil): %v", err)
	}

	// 4. 2D CSE vertices: SYM Y mirror drag, Del (DeleteSelectedVertices), Esc (ClearVertexSelection), focus hygiene.
	ctrl.SetSelection(1, "", true)
	ctrl.SetLoopEditorOpen(true)
	lp, ok := reg["loop_editor"].(*LoopEditorPanel)
	if !ok || lp == nil {
		t.Fatalf("loop_editor panel missing from registry")
	}
	var cseRouter input.Router
	var cseOps op.Ops
	pumpCSE := func() {
		cseOps.Reset()
		gtx := layout.Context{
			Ops:         &cseOps,
			Source:      cseRouter.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(340, 720)),
		}
		lp.Layout(gtx, th)
		cseRouter.Frame(gtx.Ops)
	}
	pumpCSE()

	// Verify SYM Y mirror drag preserves left/right symmetry across Y=0.
	baseSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[ctrl.ActiveStation]
	mirrored := applyFreeformVertexDrag(baseSec, false, 0, 360, 24, 0.35, 0.04, true, false)
	if math.Abs(mirrored.ContourYZ[24][0]+mirrored.ContourYZ[8][0]) > 1e-6 {
		t.Fatalf("SYM Y mirror drag asymmetric: v24.Y=%.6f v8.Y=%.6f", mirrored.ContourYZ[24][0], mirrored.ContourYZ[8][0])
	}

	// Select a vertex and delete it (Del) -> vertex count decreases and commits undoable edit.
	lp.SetSelectedVertices([]int{2})
	if !lp.HasSelectedVertices() {
		t.Fatalf("expected HasSelectedVertices() == true after SetSelectedVertices")
	}
	revBeforeDel := ctrl.Store.Snapshot().Revision
	if !lp.DeleteSelectedVertices() {
		t.Fatalf("DeleteSelectedVertices returned false on 32-vertex loop")
	}
	if ctrl.Store.Snapshot().Revision == revBeforeDel {
		t.Fatalf("DeleteSelectedVertices did not commit undoable edit")
	}

	// Select a vertex and clear selection (Esc) without closing the Loop Editor dock.
	lp.SetSelectedVertices([]int{4})
	lp.ClearVertexSelection()
	if lp.HasSelectedVertices() {
		t.Fatalf("ClearVertexSelection (Esc) left vertices selected")
	}
	if !ctrl.ShowLoopEditor {
		t.Fatalf("ClearVertexSelection (Esc) must not close Loop Editor dock")
	}

	// Closing Loop Editor must clear IsCSEFocused() (zero focus leak).
	ctrl.SetCSEFocused(true)
	ctrl.SetLoopEditorOpen(false)
	if ctrl.IsCSEFocused() {
		t.Fatalf("SetLoopEditorOpen(false) leaked CSE focus")
	}

	// 5. Gizmo Shift fine-drag, pointer.Cancel non-wipe, and 20x consecutive Undo/Redo cycles.
	vp, ok := reg["viewport"].(*ViewportPanel)
	if !ok || vp == nil {
		t.Fatalf("viewport panel missing from registry")
	}
	ctrl.SnapMode = true
	ctrl.SetSelection(1, "", true)
	ctrl.SetGizmoTool("move")

	// Seed a redoable entry, then start + cancel a gizmo drag and verify Redo is NOT wiped.
	origX := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX
	vp.beginGizmoDrag(0)
	vp.setGizmoFineDrag(key.ModShift)
	vp.gizmoAccumM = 0.0144
	vp.previewGizmoDrag()
	if vp.marqueeActive || !vp.isAnyHandleDragActive() {
		t.Fatalf("Shift fine-drag state invalid: marquee=%v active=%v", vp.marqueeActive, vp.isAnyHandleDragActive())
	}
	if lbl := vp.gizmoReadoutLabel(math3d.Vec3{}); !strings.Contains(lbl, "FINE") {
		t.Fatalf("Shift fine-drag readout missing FINE tag: %q", lbl)
	}
	vp.finishGizmoDrag(true)
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX - origX; math.Abs(got-0.014) > 1e-4 {
		t.Fatalf("Shift fine-drag committed deltaX=%.5f, want 0.014", got)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny after fine drag: %v", err)
	}
	redoBeforeCancel := ctrl.RedoDepth()
	if redoBeforeCancel == 0 {
		t.Fatalf("expected RedoDepth > 0 after UndoAny")
	}
	vp.beginGizmoDrag(0)
	vp.setGizmoFineDrag(key.ModShift)
	vp.gizmoAccumM = 0.05
	vp.previewGizmoDrag()
	vp.finishGizmoDrag(false) // Cancel
	if ctrl.RedoDepth() != redoBeforeCancel {
		t.Fatalf("cancelled gizmo drag wiped Redo stack: before=%d after=%d", redoBeforeCancel, ctrl.RedoDepth())
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny after cancelled drag: %v", err)
	}

	// 20x consecutive gizmo Move fine-drags -> 20x UndoAny -> 20x RedoAny.
	const cycles = 20
	stationXs := make([]float64, 0, cycles+1)
	stationXs = append(stationXs, ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX)
	for i := 1; i <= cycles; i++ {
		vp.beginGizmoDrag(0)
		vp.setGizmoFineDrag(key.ModShift)
		vp.gizmoAccumM = 0.010
		vp.previewGizmoDrag()
		vp.finishGizmoDrag(true)
		stationXs = append(stationXs, ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX)
	}
	for i := cycles - 1; i >= 0; i-- {
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("20x UndoAny #%d failed: %v", cycles-i, err)
		}
		got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX
		if math.Abs(got-stationXs[i]) > 1e-5 {
			t.Fatalf("20x UndoAny #%d StationX=%.6f want %.6f", cycles-i, got, stationXs[i])
		}
	}
	for i := 1; i <= cycles; i++ {
		if err := ctrl.RedoAny(); err != nil {
			t.Fatalf("20x RedoAny #%d failed: %v", i, err)
		}
		got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0].StationX
		if math.Abs(got-stationXs[i]) > 1e-5 {
			t.Fatalf("20x RedoAny #%d StationX=%.6f want %.6f", i, got, stationXs[i])
		}
	}

	// 6. Quad-CAD viewport live updates + independent pane cameras + maximize/restore.
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	if dims := vp.Layout(dogfoodFrameCtx(960, 640), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("Quad-CAD initial layout failed: %+v", dims.Size)
	}
	sceneVerBeforeMut := ctrl.SceneVersion()
	if !ctrl.SetFuselageCapLength(0, false, 0.32) {
		t.Fatalf("SetFuselageCapLength failed")
	}
	if ctrl.SceneVersion() == sceneVerBeforeMut {
		t.Fatalf("Quad-CAD mutation did not bump SceneVersion")
	}
	if !vp.OrbitQuadPane(QuadPaneIso, 25, -15) {
		t.Fatalf("OrbitQuadPane(ISO) failed")
	}
	if !vp.PanQuadPane(QuadPaneTop, 20, 10, 480, 320) {
		t.Fatalf("PanQuadPane(TOP) failed")
	}
	if !vp.ZoomQuadPane(QuadPanePort, -100) {
		t.Fatalf("ZoomQuadPane(PORT) failed")
	}
	if got := vp.ToggleQuadPaneMaximize(QuadPaneFront); got != QuadPaneFront {
		t.Fatalf("ToggleQuadPaneMaximize(FRONT) = %d, want %d", got, QuadPaneFront)
	}
	vp.Layout(dogfoodFrameCtx(960, 640), th)
	if got := vp.ToggleQuadPaneMaximize(QuadPaneFront); got != -1 {
		t.Fatalf("ToggleQuadPaneMaximize restore = %d, want -1", got)
	}
	vp.Layout(dogfoodFrameCtx(960, 640), th)
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)

	// 7. Live updates in StructVnPanel across all 4 tabs.
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.SetOMLArealDensity(950.0, 750.0)
	if err := ctrl.UpdateStructuralParams(4.4, -1.8, 0.16, 0.65); err != nil {
		t.Fatalf("UpdateStructuralParams: %v", err)
	}
	if rep := ctrl.EvaluateModelHealth(); len(rep.Items) == 0 {
		t.Fatalf("EvaluateModelHealth returned 0 items on blank-canvas UAV")
	}
	sv, ok := reg["struct_vn"].(*StructVnPanel)
	if !ok || sv == nil {
		t.Fatalf("struct_vn panel missing from registry")
	}
	for _, tab := range []int{StructVnTabVn, StructVnTabWingbox, StructVnTabMassCG, StructVnTabHealth} {
		sv.tab = tab
		if dims := sv.Layout(dogfoodFrameCtx(960, 640), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("StructVnPanel tab %d returned degenerate dims %+v", tab, dims.Size)
		}
	}

	// 8. Switch across all 6 workspaces (Design, Simulate, Flight, Optimize, Studio, Release) in Dark & Light themes.
	workspaceSweep := []struct {
		name  string
		mode  app.EngineeringMode
		panel dock.PanelID
	}{
		{"Design", app.ModeCAD, "viewport"},
		{"Simulate-Aero", app.ModeAero, "aero_deck"},
		{"Simulate-Struct", app.ModeStructProp, "struct_vn"},
		{"Flight", app.ModeFlightFBW, "cockpit_systems"},
		{"Optimize", app.ModeEvolution, "evo_studio"},
		{"Studio", app.ModeCAD, "render_studio"},
		{"Release", app.ModeBlueprint, "blueprint_sheet"},
	}
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, ws := range workspaceSweep {
			ctrl.Mode = ws.mode
			p := reg[ws.panel]
			if p == nil {
				t.Fatalf("workspace %s panel %s missing", ws.name, ws.panel)
			}
			dims := p.Layout(dogfoodFrameCtx(1024, 680), th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("workspace %s (dark=%v) returned degenerate dims %+v", ws.name, dark, dims.Size)
			}
		}
	}

	// Verify IDEPropertyGridPanel renders cleanly for every added blank-canvas part & hardware item.
	propGrid := reg["ide_propgrid"]
	if propGrid == nil {
		t.Fatalf("ide_propgrid missing from registry")
	}
	snapNow, hwSnap := ctrl.ModelAndHardwareSnapshot()
	totalAirframeParts := len(snapNow.Geometry.Fuselages) + len(snapNow.Geometry.Wings) + len(snapNow.Geometry.Nacelles)
	for cid := uint32(1); cid <= uint32(totalAirframeParts); cid++ {
		ctrl.SetSelection(cid, "", true)
		if dims := propGrid.Layout(dogfoodFrameCtx(320, 680), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("ide_propgrid for compID=%d returned degenerate dims %+v", cid, dims.Size)
		}
	}
	for _, hw := range hwSnap.Items {
		ctrl.SetSelection(0, hw.ID, true)
		if dims := propGrid.Layout(dogfoodFrameCtx(320, 680), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("ide_propgrid for hardware %q returned degenerate dims %+v", hw.ID, dims.Size)
		}
	}

	// Verify pointer.Cancel on ViewportPanel never leaves drag state stuck.
	var vpRouter input.Router
	var vpOps op.Ops
	vpRouter.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Mouse, Position: f32.Pt(100, 100), PointerID: 9})
	vpGtx := layout.Context{
		Ops:         &vpOps,
		Source:      vpRouter.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(960, 640)),
	}
	vp.Layout(vpGtx, th)
	vpRouter.Frame(vpGtx.Ops)
	if vp.isAnyHandleDragActive() || vp.marqueeActive {
		t.Fatalf("ViewportPanel drag state stuck after pointer.Cancel")
	}
}
