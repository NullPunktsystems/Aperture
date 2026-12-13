package panels

import (
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/key"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
)

func setupFuselageHandleViewport(t *testing.T) (*app.Controller, *ViewportPanel, int, int) {
	t.Helper()
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(ctrl.CancelBackgroundRefresh)

	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:        "fus_main",
				Name:      "Fuselage",
				OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 2.0, CenterZ: 0.0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
				},
			}},
		},
	}
	ctrl.SetModel(m)
	ctrl.ShowLoopEditor = false
	ctrl.SetSelection(1, "", true)

	// Side-view camera looking from -Y toward +Y so +X maps right and +Z maps up cleanly.
	ctrl.Camera = camera.State{
		Target:     math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Distance:   12.0,
		YawRad:     -math.Pi * 0.5,
		PitchRad:   0.0,
		FOVDeg:     40.0,
		Proj:       camera.Perspective,
		OrthoHalfH: 4.0,
	}

	vp := newViewportPanel(ctrl)
	return ctrl, vp, 1280, 720
}

func TestFuselageCenterlineHandlesVisibilityAndHitTest(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	// In normal transform mode, fuselage sculpting handles are hidden and gizmo + CG/NP remain visible.
	ctrl.Viewport.ShowCGNP = true
	if ShouldDrawFuselageCenterlineHandles(ctrl, false) {
		t.Fatal("expected fuselage handles hidden in normal Move/Scale/Rotate mode")
	}
	if !ctrl.GizmoOverlayVisible() {
		t.Fatal("expected transform gizmo visible in normal mode")
	}
	if !ctrl.CGNPOverlayVisible() {
		t.Fatal("expected CG/NP overlay visible in normal mode when ShowCGNP=true")
	}

	// Entering Fuselage Shape Mode shows handles and hides transform gizmo + CG/NP badges.
	ctrl.SetFuselageShapeMode(true)
	if !ctrl.FuselageHandlesVisible() || !ShouldDrawFuselageCenterlineHandles(ctrl, false) {
		t.Fatal("expected fuselage handles visible in Fuselage Shape Mode")
	}
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected transform gizmo hidden in Fuselage Shape Mode")
	}
	if ctrl.CGNPOverlayVisible() {
		t.Fatal("expected CG/NP overlay hidden in Fuselage Shape Mode")
	}
	if ShouldDrawFuselageCenterlineHandles(ctrl, true) {
		t.Fatal("expected centerline handles hidden while flight HUD is active")
	}

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	frontW, rearW, ok := fuselageEndHandleWorldPositions(f, math3d.Vec3{})
	if !ok {
		t.Fatal("fuselageEndHandleWorldPositions returned false")
	}

	fp, okF := projectWorldToScreen(ctrl.Camera, frontW, w, h)
	rp, okR := projectWorldToScreen(ctrl.Camera, rearW, w, h)
	sp1, okS := projectWorldToScreen(ctrl.Camera, app.FuselageStationCenterWorld(f, 1), w, h)
	if !okF || !okR || !okS {
		t.Fatalf("failed to project handles: front=%v rear=%v sta1=%v", okF, okR, okS)
	}

	if kind, _, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, fp, w, h); !hit || kind != "cap_front" || fIdx != 0 {
		t.Fatalf("front handle hitTest = (%q, fIdx=%d, hit=%v), want cap_front", kind, fIdx, hit)
	}
	if kind, _, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, rp, w, h); !hit || kind != "cap_rear" || fIdx != 0 {
		t.Fatalf("rear handle hitTest = (%q, fIdx=%d, hit=%v), want cap_rear", kind, fIdx, hit)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, sp1, w, h); !hit || kind != "station" || idx != 1 || fIdx != 0 {
		t.Fatalf("station 1 hitTest = (%q, idx=%d, fIdx=%d, hit=%v), want station 1", kind, idx, fIdx, hit)
	}

	// Clearing selection exits Fuselage Shape Mode and hides handles.
	ctrl.SetSelection(0, "", true)
	if ctrl.Viewport.EditFuselageNodes || ShouldDrawFuselageCenterlineHandles(ctrl, false) {
		t.Fatal("expected Fuselage Shape Mode cleared and handles hidden when nothing is selected")
	}
}

func TestViewportFrontRearEndHandleClickDragCancelUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	frontW, rearW, _ := fuselageEndHandleWorldPositions(f, math3d.Vec3{})
	fp, _ := projectWorldToScreen(ctrl.Camera, frontW, w, h)
	rp, _ := projectWorldToScreen(ctrl.Camera, rearW, w, h)

	// 1. Click Front handle (no drag) -> inserts 6 real editable sections (length = 0.75 * 0.5 = 0.375m), 1 Undo reverts.
	if !vp.beginFuselageNodeDrag("cap_front", 0, 0, fp) {
		t.Fatal("beginFuselageNodeDrag(cap_front) failed")
	}
	vp.finishFuselageNodeDrag(fp, w, h, true)
	afterClick := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(afterClick.Sections) != 9 {
		t.Fatalf("front handle click: expected 9 sections, got %d", len(afterClick.Sections))
	}
	if afterClick.Sections[0].Width > 0.002 || afterClick.Sections[0].Height > 0.002 {
		t.Fatalf("front handle click tip must be <= 0.002m, got W=%g H=%g",
			afterClick.Sections[0].Width, afterClick.Sections[0].Height)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo front click cap: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 sections after Undo, got %d", got)
	}

	// 2. Drag Rear handle outward (+X) and down (-Z droop), verify live preview and single-Undo commit.
	targetWorld := rearW.Add(math3d.Vec3{X: 1.0, Z: -0.35})
	tp, okT := projectWorldToScreen(ctrl.Camera, targetWorld, w, h)
	if !okT {
		t.Fatal("failed to project rear drag target")
	}
	if !vp.beginFuselageNodeDrag("cap_rear", 0, 2, rp) {
		t.Fatal("beginFuselageNodeDrag(cap_rear) failed")
	}
	vp.previewFuselageNodeDrag(tp, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live 3D preview model during rear cap drag")
	}
	prevFus := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0]
	if len(prevFus.Sections) != 9 {
		t.Fatalf("expected 9 preview sections during drag, got %d", len(prevFus.Sections))
	}
	vp.finishFuselageNodeDrag(tp, w, h, true)
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview cleared after commit")
	}
	committed := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(committed.Sections) != 9 {
		t.Fatalf("expected 9 committed sections after rear drag, got %d", len(committed.Sections))
	}
	tip := committed.Sections[8]
	if tip.StationX <= 4.5 {
		t.Fatalf("expected rear tip extended outward past 4.5m, got %.3f", tip.StationX)
	}
	if tip.CenterZ >= -0.10 {
		t.Fatalf("expected downward droop CenterZ < -0.10, got %.3f", tip.CenterZ)
	}
	if tip.Width > 0.002 || tip.Height > 0.002 {
		t.Fatalf("expected watertight closed tip <= 0.002m, got W=%g H=%g", tip.Width, tip.Height)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rear drag cap: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 sections after Undo, got %d", got)
	}

	// 3. Cancel drag -> clears preview, leaves model untouched.
	if !vp.beginFuselageNodeDrag("cap_rear", 0, 2, rp) {
		t.Fatal("beginFuselageNodeDrag(cancel test) failed")
	}
	vp.previewFuselageNodeDrag(tp, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected preview before cancel")
	}
	vp.finishFuselageNodeDrag(tp, w, h, false)
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview cleared on Cancel")
	}
	if vp.fusNodeDragKind != "" {
		t.Fatalf("expected drag state cleared on Cancel, got %q", vp.fusNodeDragKind)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("Cancel must not mutate model, got %d sections", got)
	}
}

func TestViewportStationCenterlineDragClampAndUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	sta1W := app.FuselageStationCenterWorld(f, 1)
	sp1, ok := projectWorldToScreen(ctrl.Camera, sta1W, w, h)
	if !ok {
		t.Fatal("failed to project station 1")
	}

	// 1. Click without dragging selects ActiveStation without mutating geometry.
	ctrl.ActiveStation = 0
	if !vp.beginFuselageNodeDrag("station", 0, 1, sp1) {
		t.Fatal("beginFuselageNodeDrag(station) failed")
	}
	vp.finishFuselageNodeDrag(sp1, w, h, true)
	if ctrl.ActiveStation != 1 {
		t.Fatalf("expected ActiveStation=1 on click, got %d", ctrl.ActiveStation)
	}
	if math.Abs(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].StationX-2.0) > 1e-9 {
		t.Fatal("click without drag must not move station")
	}

	// 2. Drag station 1 forward (+X) and upward (+Z) with live preview and single-Undo commit.
	targetW := sta1W.Add(math3d.Vec3{X: 0.6, Z: 0.4})
	tp, ok := projectWorldToScreen(ctrl.Camera, targetW, w, h)
	if !ok {
		t.Fatal("failed to project station drag target")
	}
	if !vp.beginFuselageNodeDrag("station", 0, 1, sp1) {
		t.Fatal("beginFuselageNodeDrag(station drag) failed")
	}
	vp.previewFuselageNodeDrag(tp, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during station drag")
	}
	vp.finishFuselageNodeDrag(tp, w, h, true)

	moved := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if moved.StationX <= 2.2 || moved.StationX >= 4.0-app.MinFuselageStationGapM+1e-9 {
		t.Fatalf("expected station 1 shifted right and clamped < next neighbor, got X=%.4f", moved.StationX)
	}
	if moved.CenterZ <= 0.2 {
		t.Fatalf("expected station 1 shifted up in Z, got Z=%.4f", moved.CenterZ)
	}

	// Single Undo restores exact original station 1.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo station drag: %v", err)
	}
	restored := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if math.Abs(restored.StationX-2.0) > 1e-9 || math.Abs(restored.CenterZ-0.0) > 1e-9 {
		t.Fatalf("Undo did not restore station 1: got (%.4f, %.4f)", restored.StationX, restored.CenterZ)
	}

	// 3. Extreme drag past neighbor clamps strictly below Sections[2].StationX - MinFuselageStationGapM.
	farRight := f32.Pt(sp1.X+500, sp1.Y)
	if !vp.beginFuselageNodeDrag("station", 0, 1, sp1) {
		t.Fatal("beginFuselageNodeDrag(clamp test) failed")
	}
	vp.previewFuselageNodeDrag(farRight, w, h)
	vp.finishFuselageNodeDrag(farRight, w, h, true)
	clamped := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if clamped.StationX > 4.0-app.MinFuselageStationGapM+1e-9 {
		t.Fatalf("station 1 inverted past neighbor: got X=%.6f", clamped.StationX)
	}
}

func TestViewportCapStationPerimeterResizeClampAndUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	// Oblique 3/4 camera so both +Y and +Z axes project cleanly with non-zero screen vectors.
	ctrl.Camera = camera.State{
		Target:     math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Distance:   8.0,
		YawRad:     -math.Pi * 0.28,
		PitchRad:   0.22,
		FOVDeg:     40.0,
		Proj:       camera.Perspective,
		OrthoHalfH: 3.0,
	}

	// Extrude a 6-station rear cap and enter Fuselage Shape Mode.
	if !ctrl.ExtrudeFuselageCap(0, true, 0.9, 0.0) {
		t.Fatal("ExtrudeFuselageCap failed")
	}
	ctrl.SetFuselageShapeMode(true)

	// Select an interior extruded cap station (index 5 of 9) and drag its +Y Width handle outward.
	capMidIdx := 5
	ctrl.SetActiveStation(capMidIdx)
	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origW := f.Sections[capMidIdx].Width
	origH := f.Sections[capMidIdx].Height

	posY, posZ, ok := fuselageStationPerimeterHandleWorldPositions(f, capMidIdx, math3d.Vec3{})
	if !ok {
		t.Fatal("fuselageStationPerimeterHandleWorldPositions returned false")
	}
	yp, okY := projectWorldToScreen(ctrl.Camera, posY, w, h)
	zp, okZ := projectWorldToScreen(ctrl.Camera, posZ, w, h)
	if !okY || !okZ {
		t.Fatalf("failed to project perimeter handles: okY=%v okZ=%v", okY, okZ)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, yp, w, h); !hit || kind != "ring_y" || idx != capMidIdx || fIdx != 0 {
		t.Fatalf("hitTest(+Y) = (%q, idx=%d, fIdx=%d, hit=%v), want ring_y at %d", kind, idx, fIdx, hit, capMidIdx)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, zp, w, h); !hit || kind != "ring_z" || idx != capMidIdx || fIdx != 0 {
		t.Fatalf("hitTest(+Z) = (%q, idx=%d, fIdx=%d, hit=%v), want ring_z at %d", kind, idx, fIdx, hit, capMidIdx)
	}

	// 1. Drag +Y handle outward by +0.25m -> Width widens by ~0.50m with live preview and single Undo.
	targetYWorld := posY.Add(math3d.Vec3{Y: 0.25})
	targetYP, okTY := projectWorldToScreen(ctrl.Camera, targetYWorld, w, h)
	if !okTY {
		t.Fatal("failed to project +Y drag target")
	}
	if !vp.beginFuselageNodeDrag("ring_y", 0, capMidIdx, yp) {
		t.Fatal("beginFuselageNodeDrag(ring_y) failed")
	}
	vp.previewFuselageNodeDrag(targetYP, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during +Y width drag")
	}
	prevW := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].Sections[capMidIdx].Width
	if prevW <= origW+0.2 {
		t.Fatalf("expected preview width > %.3f, got %.3f", origW+0.2, prevW)
	}
	vp.finishFuselageNodeDrag(targetYP, w, h, true)
	afterW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[capMidIdx]
	if afterW.Width <= origW+0.2 || math.Abs(afterW.Height-origH) > 1e-6 {
		t.Fatalf("after +Y drag: got W=%.4f H=%.4f (orig W=%.4f H=%.4f)", afterW.Width, afterW.Height, origW, origH)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo +Y resize: %v", err)
	}
	restoredW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[capMidIdx]
	if math.Abs(restoredW.Width-origW) > 1e-9 || math.Abs(restoredW.Height-origH) > 1e-9 {
		t.Fatalf("single Undo did not restore cap station: got (%.4f, %.4f), want (%.4f, %.4f)",
			restoredW.Width, restoredW.Height, origW, origH)
	}

	// 2. Drag +Z handle far inward (-Z) -> clamps >= 0.002 m in both preview and commit, single Undo reverts.
	f = ctrl.Store.Snapshot().Geometry.Fuselages[0]
	_, posZ, _ = fuselageStationPerimeterHandleWorldPositions(f, capMidIdx, math3d.Vec3{})
	zp, _ = projectWorldToScreen(ctrl.Camera, posZ, w, h)
	inwardZWorld := posZ.Add(math3d.Vec3{Z: -2.5})
	inwardZP, okTZ := projectWorldToScreen(ctrl.Camera, inwardZWorld, w, h)
	if !okTZ {
		t.Fatal("failed to project inward -Z drag target")
	}
	if !vp.beginFuselageNodeDrag("ring_z", 0, capMidIdx, zp) {
		t.Fatal("beginFuselageNodeDrag(ring_z) failed")
	}
	vp.previewFuselageNodeDrag(inwardZP, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during +Z clamp drag")
	}
	prevClampedH := ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].Sections[capMidIdx].Height
	if prevClampedH < app.MinFuselageStationDimM-1e-9 || prevClampedH > app.MinFuselageStationDimM+1e-6 {
		t.Fatalf("expected preview height clamped to %.4f m, got %.6f", app.MinFuselageStationDimM, prevClampedH)
	}
	vp.finishFuselageNodeDrag(inwardZP, w, h, true)
	committedH := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[capMidIdx].Height
	if committedH < app.MinFuselageStationDimM-1e-9 || committedH > app.MinFuselageStationDimM+1e-6 {
		t.Fatalf("expected committed height clamped to %.4f m, got %.6f", app.MinFuselageStationDimM, committedH)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo +Z clamp resize: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[capMidIdx].Height; math.Abs(got-origH) > 1e-9 {
		t.Fatalf("single Undo did not restore height: got %.4f, want %.4f", got, origH)
	}
}

func TestClosedFuselagePoleNoStarburstEdgesInEDGESMode(t *testing.T) {
	base := model.FuselageSpec{
		ID:        "fus_pole_test",
		Name:      "PoleTest",
		OriginCAD: math3d.Vec3{},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
			{StationX: 2.0, CenterZ: 0.0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
			{StationX: 4.0, CenterZ: 0.0, Width: 0.8, Height: 0.6, Shape: "ellipse"},
		},
	}
	withFront, _, ok := app.BuildExtrudedFuselageCapSpec(base, false, 0.8, 0.0)
	if !ok {
		t.Fatal("BuildExtrudedFuselageCapSpec(front) failed")
	}
	withBoth, _, ok := app.BuildExtrudedFuselageCapSpec(withFront, true, 0.8, 0.0)
	if !ok {
		t.Fatal("BuildExtrudedFuselageCapSpec(rear) failed")
	}
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{withBoth},
		},
	}
	mb := scene.BuildAircraftPreviewMesh(m)
	edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg)

	frontTipX := float32(withBoth.OriginCAD.X + withBoth.Sections[0].StationX)
	rearTipX := float32(withBoth.OriginCAD.X + withBoth.Sections[len(withBoth.Sections)-1].StationX)
	poleEdges := 0
	for _, e := range edges {
		nearFront := math.Abs(float64(e.A[0]-frontTipX)) < 0.01 || math.Abs(float64(e.B[0]-frontTipX)) < 0.01
		nearRear := math.Abs(float64(e.A[0]-rearTipX)) < 0.01 || math.Abs(float64(e.B[0]-rearTipX)) < 0.01
		if nearFront || nearRear {
			poleEdges++
		}
	}
	if poleEdges != 0 {
		for i := 0; i < len(edges) && i < 6; i++ {
			e := edges[i]
			t.Logf("edge[%d]: A=%v B=%v boundary=%v crease=%v", i, e.A, e.B, e.IsBoundary, e.IsCrease)
		}
		t.Fatalf("expected 0 pole starburst edges near closed nose/tail tips in EDGES mode, got %d (total edges=%d)", poleEdges, len(edges))
	}
}

func TestViewportProportionalTipDragWheelAltSharpnessAndSpherePod(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	// 1. Extrude a 6-section rear cap and verify dragging cap_rear scales ALL 6 cap rings proportionally.
	if !ctrl.ExtrudeFuselageCap(0, true, 0.8, 0.0) {
		t.Fatal("ExtrudeFuselageCap failed")
	}
	ctrl.SetFuselageShapeMode(true)
	before := cloneFuselageSpec(ctrl.Store.Snapshot().Geometry.Fuselages[0])
	if len(before.Sections) != 9 {
		t.Fatalf("expected 9 sections before proportional drag, got %d", len(before.Sections))
	}

	_, rearW, ok := fuselageEndHandleWorldPositions(before, math3d.Vec3{})
	if !ok {
		t.Fatal("fuselageEndHandleWorldPositions failed")
	}
	rp, okR := projectWorldToScreen(ctrl.Camera, rearW, w, h)
	targetW := rearW.Add(math3d.Vec3{X: 0.8})
	tp, okT := projectWorldToScreen(ctrl.Camera, targetW, w, h)
	if !okR || !okT {
		t.Fatal("failed to project rear tip handle or drag target")
	}

	if !vp.beginFuselageNodeDrag("cap_rear", 0, len(before.Sections)-1, rp) {
		t.Fatal("beginFuselageNodeDrag(cap_rear reshape) failed")
	}
	if !vp.fusNodeDragCapReshape {
		t.Fatal("expected proportional cap reshape mode for existing rear cap")
	}
	vp.previewFuselageNodeDrag(tp, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during proportional cap stretch")
	}
	vp.finishFuselageNodeDrag(tp, w, h, true)

	after := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(after.Sections) != 9 {
		t.Fatalf("proportional drag must not add duplicate cap sections: got %d", len(after.Sections))
	}
	// Shoulder sits at index 2 (StationX=4.0). Every cap ring 3..8 must have moved outward proportionally.
	for i := 3; i < len(after.Sections); i++ {
		if after.Sections[i].StationX <= before.Sections[i].StationX+0.15 {
			t.Fatalf("cap ring %d did not move proportionally with tip (before=%.4f after=%.4f)",
				i, before.Sections[i].StationX, after.Sections[i].StationX)
		}
		if after.Sections[i].StationX <= after.Sections[i-1].StationX+app.MinFuselageStationGapM-1e-9 {
			t.Fatalf("non-monotonic StationX at cap ring %d", i)
		}
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo proportional stretch: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[8].StationX-before.Sections[8].StationX) > 1e-6 {
		t.Fatal("single Undo did not restore proportional cap stretch")
	}

	// 2. Spawn Sphere / Pod via manifest part_sphere_pod and morph front hemisphere dome -> cone via Mouse Wheel + Alt.
	ctrl.SetModel(&model.AircraftModel{})
	spawnManifestPart(ctrl, schema.PrimitiveItem{ID: "part_sphere_pod", CommandID: "add_fuselage"})
	ctrl.SetSelection(1, "", true)
	ctrl.SetFuselageShapeMode(true)
	pod := cloneFuselageSpec(ctrl.Store.Snapshot().Geometry.Fuselages[0])
	if len(pod.Sections) != 11 {
		t.Fatalf("spawnManifestPart(part_sphere_pod) expected 11 stations, got %d", len(pod.Sections))
	}
	frontW, _, ok := fuselageEndHandleWorldPositions(pod, math3d.Vec3{})
	if !ok {
		t.Fatal("fuselageEndHandleWorldPositions(pod) failed")
	}
	fp, okF := projectWorldToScreen(ctrl.Camera, frontW, w, h)
	if !okF {
		t.Fatal("failed to project pod front handle")
	}
	if !vp.beginFuselageNodeDrag("cap_front", 0, 0, fp) {
		t.Fatal("beginFuselageNodeDrag(pod cap_front) failed")
	}
	// Wheel scroll steps sharpness smoothly toward POINT (1.00) with live preview.
	for step := 0; step < 6; step++ {
		if !vp.adjustFuselageCapDragSharpness(-120, w, h) {
			t.Fatalf("adjustFuselageCapDragSharpness step %d failed", step)
		}
	}
	if vp.fusNodeDragSharpness <= 0.70 {
		t.Fatalf("expected wheel scroll to increase sharpness past 0.70, got %.3f", vp.fusNodeDragSharpness)
	}
	// Alt+Drag upward scrubs sharpness all the way to POINT (1.00).
	vp.previewFuselageNodeDragWithMods(f32.Pt(fp.X, fp.Y-120), w, h, key.ModAlt)
	if math.Abs(vp.fusNodeDragSharpness-1.0) > 1e-6 {
		t.Fatalf("expected Alt+Drag upward to reach sharpness 1.00, got %.3f", vp.fusNodeDragSharpness)
	}
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview while morphing sharpness")
	}
	vp.finishFuselageNodeDrag(f32.Pt(fp.X, fp.Y-120), w, h, true)

	morphed := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	// Mid-cap ring (index 2 of 0..5) must have shrunk from dome radius toward sharp cone radius.
	if morphed.Sections[2].Width >= pod.Sections[2].Width-0.15 {
		t.Fatalf("expected morphed cone mid-ring narrower than dome (before=%.4f after=%.4f)",
			pod.Sections[2].Width, morphed.Sections[2].Width)
	}
	// Single Ctrl+Z Undo restores exact original spherical pod.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo pod sharpness morph: %v", err)
	}
	restoredPod := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(restoredPod.Sections[2].Width-pod.Sections[2].Width) > 1e-6 {
		t.Fatalf("single Undo did not restore Sphere / Pod width: got %.4f want %.4f",
			restoredPod.Sections[2].Width, pod.Sections[2].Width)
	}
}
