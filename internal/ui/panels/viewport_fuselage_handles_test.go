package panels

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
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

func TestViewportQuickCapToggleAddsZeroStationsAndUndoes(t *testing.T) {
	ctrl, vp, _, _ := setupFuselageHandleViewport(t)
	ctrl.SetFuselageShapeMode(true)

	// Toggle front cap through Round -> Ogive -> Point -> Flat; each adds 0 stations and reverts in 1 Undo.
	for _, capType := range []string{
		model.FuselageCapRound,
		model.FuselageCapOgive,
		model.FuselageCapPoint,
		model.FuselageCapFlat,
	} {
		if !vp.applyFuselageQuickCapType(0, false, capType) {
			t.Fatalf("applyFuselageQuickCapType(front, %q) failed", capType)
		}
		f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
		if len(f.Sections) != 3 {
			t.Fatalf("cap %q added extra stations: got %d, want 3", capType, len(f.Sections))
		}
		if f.FrontCapType != capType {
			t.Fatalf("FrontCapType = %q, want %q", f.FrontCapType, capType)
		}
		if model.FuselageCapHasLength(capType) && f.FrontCapLenM <= 0.02 {
			t.Fatalf("cap %q expected positive FrontCapLenM, got %.4f", capType, f.FrontCapLenM)
		}
		if capType == model.FuselageCapFlat && f.FrontCapLenM != 0 {
			t.Fatalf("flat cap expected FrontCapLenM=0, got %.4f", f.FrontCapLenM)
		}
	}

	// Single Undo reverts Flat -> Point.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo Flat: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].FrontCapType; got != model.FuselageCapPoint {
		t.Fatalf("after 1 Undo: FrontCapType = %q, want point", got)
	}

	// Rear cap Ogive adds 0 stations and reverts in 1 Undo.
	if !vp.applyFuselageQuickCapType(0, true, model.FuselageCapOgive) {
		t.Fatal("applyFuselageQuickCapType(rear, ogive) failed")
	}
	fRear := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(fRear.Sections) != 3 || fRear.RearCapType != model.FuselageCapOgive || fRear.RearCapLenM <= 0.02 {
		t.Fatalf("rear ogive unexpected state: n=%d type=%q len=%.4f", len(fRear.Sections), fRear.RearCapType, fRear.RearCapLenM)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rear ogive: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RearCapType; got != "" {
		t.Fatalf("after rear Undo: RearCapType = %q, want empty", got)
	}
}

func TestViewportEndCapHandleClickDragSnapAndUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	frontW, rearW, _ := fuselageEndHandleWorldPositions(f, math3d.Vec3{})
	fp, _ := projectWorldToScreen(ctrl.Camera, frontW, w, h)
	rp, _ := projectWorldToScreen(ctrl.Camera, rearW, w, h)

	// 1. Click Front handle (no drag) -> enables Round cap with 0 extra stations, 1 Undo reverts.
	if !vp.beginFuselageNodeDrag("cap_front", 0, 0, fp) {
		t.Fatal("beginFuselageNodeDrag(cap_front) failed")
	}
	vp.finishFuselageNodeDrag(fp, w, h, true)
	afterClick := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(afterClick.Sections) != 3 {
		t.Fatalf("front handle click must add 0 stations, got %d", len(afterClick.Sections))
	}
	if afterClick.FrontCapType != model.FuselageCapRound || afterClick.FrontCapLenM <= 0.05 {
		t.Fatalf("front handle click expected round cap with default len, got type=%q len=%.4f",
			afterClick.FrontCapType, afterClick.FrontCapLenM)
	}
	// Verify handle position sits at the actual cap tip (noseX - FrontCapLenM).
	tipFrontW, _, ok := fuselageEndHandleWorldPositions(afterClick, math3d.Vec3{})
	if !ok || math.Abs(tipFrontW.X-(-afterClick.FrontCapLenM)) > 1e-6 {
		t.Fatalf("front cap handle not at cap tip: got X=%.4f, want %.4f", tipFrontW.X, -afterClick.FrontCapLenM)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo front click cap: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].FrontCapType; got != "" {
		t.Fatalf("expected FrontCapType cleared after Undo, got %q", got)
	}

	// 2. Drag Rear handle outward (+X) -> live preview switches to Round + length, adds 0 stations, 1 Undo reverts.
	targetWorld := rearW.Add(math3d.Vec3{X: 1.0})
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
	if len(prevFus.Sections) != 3 || prevFus.RearCapType != model.FuselageCapRound || prevFus.RearCapLenM <= 0.5 {
		t.Fatalf("rear drag preview unexpected: n=%d type=%q len=%.4f", len(prevFus.Sections), prevFus.RearCapType, prevFus.RearCapLenM)
	}
	vp.finishFuselageNodeDrag(tp, w, h, true)
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview cleared after commit")
	}
	committed := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(committed.Sections) != 3 || committed.RearCapType != model.FuselageCapRound || committed.RearCapLenM <= 0.5 {
		t.Fatalf("rear drag commit unexpected: n=%d type=%q len=%.4f", len(committed.Sections), committed.RearCapType, committed.RearCapLenM)
	}

	// 3. Push Rear handle inward past 0.01m -> snaps to Flat with len=0, 0 stations added.
	_, rearTipW, _ := fuselageEndHandleWorldPositions(committed, math3d.Vec3{})
	rtp, _ := projectWorldToScreen(ctrl.Camera, rearTipW, w, h)
	pushInW := rearTipW.Add(math3d.Vec3{X: -2.0})
	pip, _ := projectWorldToScreen(ctrl.Camera, pushInW, w, h)
	if !vp.beginFuselageNodeDrag("cap_rear", 0, 2, rtp) {
		t.Fatal("beginFuselageNodeDrag(cap_rear snap flat) failed")
	}
	vp.previewFuselageNodeDrag(pip, w, h)
	vp.finishFuselageNodeDrag(pip, w, h, true)
	snapped := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if snapped.RearCapType != model.FuselageCapFlat || snapped.RearCapLenM != 0 || len(snapped.Sections) != 3 {
		t.Fatalf("push inward expected flat cap: n=%d type=%q len=%.4f", len(snapped.Sections), snapped.RearCapType, snapped.RearCapLenM)
	}

	// Undo snap-to-flat, then Undo rear drag -> back to original.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo snap flat: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rear drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RearCapType; got != "" {
		t.Fatalf("expected original empty RearCapType after Undo, got %q", got)
	}

	// 4. Cancel drag -> clears preview, leaves model untouched.
	if !vp.beginFuselageNodeDrag("cap_rear", 0, 2, rp) {
		t.Fatal("beginFuselageNodeDrag(cancel test) failed")
	}
	vp.previewFuselageNodeDrag(tp, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected preview before cancel")
	}
	vp.finishFuselageNodeDrag(tp, w, h, false)
	if ctrl.HasPreviewModel() || vp.fusNodeDragKind != "" {
		t.Fatalf("expected preview & drag state cleared on Cancel, kind=%q", vp.fusNodeDragKind)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RearCapType; got != "" {
		t.Fatalf("Cancel must not mutate model, got RearCapType=%q", got)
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

	// 3. End station 0 also drags directly in X and Z (never hijacked into capReshape).
	sta0W := app.FuselageStationCenterWorld(f, 0)
	sp0, _ := projectWorldToScreen(ctrl.Camera, sta0W, w, h)
	tp0, _ := projectWorldToScreen(ctrl.Camera, sta0W.Add(math3d.Vec3{X: -0.5, Z: 0.3}), w, h)
	if !vp.beginFuselageNodeDrag("station", 0, 0, sp0) {
		t.Fatal("beginFuselageNodeDrag(station 0) failed")
	}
	vp.previewFuselageNodeDrag(tp0, w, h)
	vp.finishFuselageNodeDrag(tp0, w, h, true)
	moved0 := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	if moved0.StationX >= -0.2 || moved0.CenterZ <= 0.15 {
		t.Fatalf("end station 0 drag failed: got X=%.4f Z=%.4f", moved0.StationX, moved0.CenterZ)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo station 0 drag: %v", err)
	}

	// 4. Extreme drag past neighbor clamps strictly below Sections[2].StationX - MinFuselageStationGapM.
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

func TestViewportStationPerimeterWidthTopBottomIndependentAndUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	// Oblique 3/4 camera so +Y, +Z, and -Z axes all project cleanly with non-zero screen vectors.
	ctrl.Camera = camera.State{
		Target:     math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Distance:   8.0,
		YawRad:     -math.Pi * 0.28,
		PitchRad:   0.22,
		FOVDeg:     40.0,
		Proj:       camera.Perspective,
		OrthoHalfH: 3.0,
	}

	ctrl.SetFuselageShapeMode(true)
	staIdx := 1
	ctrl.SetActiveStation(staIdx)
	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origW := f.Sections[staIdx].Width
	origH := f.Sections[staIdx].Height
	origBotZ, origTopZ := app.FuselageSectionBoundsZ(f.Sections[staIdx])

	posY, posTop, posBot, ok := fuselageStationPerimeterHandleWorldPositions(f, staIdx, math3d.Vec3{})
	if !ok {
		t.Fatal("fuselageStationPerimeterHandleWorldPositions returned false")
	}
	yp, okY := projectWorldToScreen(ctrl.Camera, posY, w, h)
	tp, okT := projectWorldToScreen(ctrl.Camera, posTop, w, h)
	bp, okB := projectWorldToScreen(ctrl.Camera, posBot, w, h)
	if !okY || !okT || !okB {
		t.Fatalf("failed to project perimeter handles: okY=%v okT=%v okB=%v", okY, okT, okB)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, yp, w, h); !hit || kind != "ring_y" || idx != staIdx || fIdx != 0 {
		t.Fatalf("hitTest(+Y) = (%q, idx=%d, fIdx=%d, hit=%v), want ring_y at %d", kind, idx, fIdx, hit, staIdx)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, tp, w, h); !hit || kind != "ring_z_top" || idx != staIdx || fIdx != 0 {
		t.Fatalf("hitTest(+Z top) = (%q, idx=%d, fIdx=%d, hit=%v), want ring_z_top at %d", kind, idx, fIdx, hit, staIdx)
	}
	if kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, bp, w, h); !hit || kind != "ring_z_bot" || idx != staIdx || fIdx != 0 {
		t.Fatalf("hitTest(-Z bot) = (%q, idx=%d, fIdx=%d, hit=%v), want ring_z_bot at %d", kind, idx, fIdx, hit, staIdx)
	}

	// 1. Drag +Y Width handle outward -> Width widens, Height stays unchanged, 1 Undo reverts.
	targetYP, _ := projectWorldToScreen(ctrl.Camera, posY.Add(math3d.Vec3{Y: 0.25}), w, h)
	if !vp.beginFuselageNodeDrag("ring_y", 0, staIdx, yp) {
		t.Fatal("beginFuselageNodeDrag(ring_y) failed")
	}
	vp.previewFuselageNodeDrag(targetYP, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during +Y width drag")
	}
	vp.finishFuselageNodeDrag(targetYP, w, h, true)
	afterW := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[staIdx]
	if afterW.Width <= origW+0.2 || math.Abs(afterW.Height-origH) > 1e-6 {
		t.Fatalf("after +Y drag: got W=%.4f H=%.4f (orig W=%.4f H=%.4f)", afterW.Width, afterW.Height, origW, origH)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo +Y resize: %v", err)
	}

	// 2. Drag +Z Top handle upward (+0.40m) -> top moves up while bottom Z stays FIXED, 1 Undo reverts.
	targetTopP, _ := projectWorldToScreen(ctrl.Camera, posTop.Add(math3d.Vec3{Z: 0.40}), w, h)
	if !vp.beginFuselageNodeDrag("ring_z_top", 0, staIdx, tp) {
		t.Fatal("beginFuselageNodeDrag(ring_z_top) failed")
	}
	vp.previewFuselageNodeDrag(targetTopP, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during +Z top drag")
	}
	prevBot, prevTop := app.FuselageSectionBoundsZ(ctrl.ActiveModelSnapshot().Geometry.Fuselages[0].Sections[staIdx])
	if math.Abs(prevBot-origBotZ) > 1e-6 || prevTop <= origTopZ+0.20 {
		t.Fatalf("top drag preview: bot=%.4f (want %.4f), top=%.4f (want > %.4f)", prevBot, origBotZ, prevTop, origTopZ+0.20)
	}
	vp.finishFuselageNodeDrag(targetTopP, w, h, true)
	afterTopBot, afterTopTop := app.FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[staIdx])
	if math.Abs(afterTopBot-origBotZ) > 1e-6 || afterTopTop <= origTopZ+0.20 {
		t.Fatalf("top drag commit: bot=%.4f (want %.4f), top=%.4f (want > %.4f)", afterTopBot, origBotZ, afterTopTop, origTopZ+0.20)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo +Z top drag: %v", err)
	}
	uBot, uTop := app.FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[staIdx])
	if math.Abs(uBot-origBotZ) > 1e-9 || math.Abs(uTop-origTopZ) > 1e-9 {
		t.Fatalf("single Undo did not restore top drag: got (%.4f, %.4f)", uBot, uTop)
	}

	// 3. Drag -Z Bottom handle downward (-0.40m) -> bottom moves down while top Z stays FIXED, 1 Undo reverts.
	targetBotP, _ := projectWorldToScreen(ctrl.Camera, posBot.Add(math3d.Vec3{Z: -0.40}), w, h)
	if !vp.beginFuselageNodeDrag("ring_z_bot", 0, staIdx, bp) {
		t.Fatal("beginFuselageNodeDrag(ring_z_bot) failed")
	}
	vp.previewFuselageNodeDrag(targetBotP, w, h)
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected live preview during -Z bottom drag")
	}
	vp.finishFuselageNodeDrag(targetBotP, w, h, true)
	afterBotBot, afterBotTop := app.FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[staIdx])
	if math.Abs(afterBotTop-origTopZ) > 1e-6 || afterBotBot >= origBotZ-0.20 {
		t.Fatalf("bottom drag commit: bot=%.4f (want < %.4f), top=%.4f (want %.4f)", afterBotBot, origBotZ-0.20, afterBotTop, origTopZ)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo -Z bottom drag: %v", err)
	}
	uBot2, uTop2 := app.FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[staIdx])
	if math.Abs(uBot2-origBotZ) > 1e-9 || math.Abs(uTop2-origTopZ) > 1e-9 {
		t.Fatalf("single Undo did not restore bottom drag: got (%.4f, %.4f)", uBot2, uTop2)
	}
}
