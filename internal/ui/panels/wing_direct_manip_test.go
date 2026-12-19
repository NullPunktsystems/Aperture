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

func newTestWingController(t *testing.T, w model.WingSpec, ctrls []model.ControlSurfaceSpec) (*app.Controller, *ViewportPanel) {
	t.Helper()
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "WingTest"},
		Geometry: model.GeometryTree{
			Wings:    []model.WingSpec{w},
			Controls: ctrls,
		},
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.SetSelection(1, "", true)
	ctrl.Camera = camera.State{
		Target:   w.OriginCAD.Add(math3d.Vec3{X: 1.0, Y: 2.0, Z: 0.0}),
		Distance: 12.0,
		YawRad:   0.6,
		PitchRad: 0.45,
		FOVDeg:   40.0,
	}
	vp := &ViewportPanel{
		ctrl:             ctrl,
		gizmoAxis:        -1,
		gizmoHoverAxis:   -1,
		wingNodeDragIdx:  -1,
		wingNodeHoverIdx: -1,
	}
	return ctrl, vp
}

func TestSelectedWingNodeHandlesVStabFiniteAndRotated(t *testing.T) {
	origin := math3d.Vec3{X: 10.0, Y: 0.0, Z: 0.5}
	rot := math3d.Vec3{X: 10.0, Y: -5.0, Z: 15.0}
	vstab := model.WingSpec{
		ID:          "vstab_1",
		Name:        "Vertical Tail",
		Role:        "vstab",
		Symmetric:   false,
		OriginCAD:   origin,
		RotationDeg: rot,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.4, SweepRad: 35.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5},
			{SpanY: 2.2, Chord: 1.0, SweepRad: 35.0 * math.Pi / 180.0, Dihedral: math.Pi * 0.5},
		},
	}
	ctrl, vp := newTestWingController(t, vstab, nil)
	if ctrl.WingHandlesVisible() {
		t.Fatalf("expected WingHandlesVisible() == false by default when wing is selected")
	}
	if !ctrl.GizmoOverlayVisible() {
		t.Fatalf("expected GizmoOverlayVisible() == true by default when wing is selected")
	}
	ctrl.SetWingShapeMode(true)
	if !ctrl.WingHandlesVisible() || ctrl.GizmoOverlayVisible() {
		t.Fatalf("expected Wing Shape Mode to enable handles and hide gizmo: handles=%v gizmo=%v",
			ctrl.WingHandlesVisible(), ctrl.GizmoOverlayVisible())
	}

	handles := vp.selectedWingNodeHandles()
	if len(handles) < 6 {
		t.Fatalf("expected >= 6 wing handles (2x LE/TE + tip + split), got %d", len(handles))
	}

	var tipLE, tipTE math3d.Vec3
	foundTipLE, foundTipTE := false, false
	for _, h := range handles {
		if math.IsNaN(h.pos3D.X) || math.IsInf(h.pos3D.X, 0) ||
			math.IsNaN(h.pos3D.Y) || math.IsInf(h.pos3D.Y, 0) ||
			math.IsNaN(h.pos3D.Z) || math.IsInf(h.pos3D.Z, 0) {
			t.Fatalf("non-finite handle %q (%s): %+v", h.label, h.kind, h.pos3D)
		}
		if h.kind == "le" && h.secIdx == 1 {
			tipLE = h.pos3D
			foundTipLE = true
		}
		if h.kind == "te" && h.secIdx == 1 {
			tipTE = h.pos3D
			foundTipTE = true
		}
	}
	if !foundTipLE || !foundTipTE {
		t.Fatalf("missing tip LE/TE handles")
	}

	// Verify exact match with unrotated 90-deg vertical tail rotated about OriginCAD.
	ds := 2.2
	unrotTipLE := math3d.Vec3{
		X: origin.X + ds*math.Tan(35.0*math.Pi/180.0),
		Y: origin.Y,
		Z: origin.Z + ds,
	}
	wantTipLE := model.RotatePointAboutEulerDeg(unrotTipLE, origin, rot)
	wantTipTE := model.RotatePointAboutEulerDeg(math3d.Vec3{X: unrotTipLE.X + 1.0, Y: unrotTipLE.Y, Z: unrotTipLE.Z}, origin, rot)
	if tipLE.Sub(wantTipLE).Norm() > 1e-6 {
		t.Fatalf("tip LE mismatch: got %+v, want %+v", tipLE, wantTipLE)
	}
	if tipTE.Sub(wantTipTE).Norm() > 1e-6 {
		t.Fatalf("tip TE mismatch: got %+v, want %+v", tipTE, wantTipTE)
	}
}

func TestInsertWingSectionAtBayMidpointAndUndo(t *testing.T) {
	w := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, SweepRad: 25.0 * math.Pi / 180.0, Dihedral: 5.0 * math.Pi / 180.0},
			{SpanY: 5.0, Chord: 1.4, SweepRad: 25.0 * math.Pi / 180.0, Dihedral: 5.0 * math.Pi / 180.0},
		},
	}
	ctrl, _ := newTestWingController(t, w, nil)
	origLE, origTE, _, _, _ := wingAnchorsUI(ctrl.Store.Snapshot().Geometry.Wings[0])

	if !ctrl.InsertWingSectionAtBayMidpoint(0, 0) {
		t.Fatalf("InsertWingSectionAtBayMidpoint returned false")
	}
	after := ctrl.Store.Snapshot().Geometry.Wings[0]
	if len(after.Sections) != 3 {
		t.Fatalf("expected 3 sections after split, got %d", len(after.Sections))
	}
	if math.Abs(after.Sections[1].SpanY-2.5) > 1e-6 {
		t.Fatalf("expected mid SpanY=2.5, got %v", after.Sections[1].SpanY)
	}
	if math.Abs(after.Sections[1].Chord-2.2) > 1e-6 {
		t.Fatalf("expected mid Chord=2.2, got %v", after.Sections[1].Chord)
	}

	// Verify zero planform jump at the tip and exact midpoint interpolation.
	splitLE, splitTE, _, _, _ := wingAnchorsUI(after)
	if splitLE[2].Sub(origLE[1]).Norm() > 1e-6 || splitTE[2].Sub(origTE[1]).Norm() > 1e-6 {
		t.Fatalf("split shifted tip geometry: LE got %+v want %+v", splitLE[2], origLE[1])
	}
	wantMidLE := origLE[0].Add(origLE[1]).Scale(0.5)
	if splitLE[1].Sub(wantMidLE).Norm() > 1e-6 {
		t.Fatalf("split midpoint LE mismatch: got %+v want %+v", splitLE[1], wantMidLE)
	}

	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	reverted := ctrl.Store.Snapshot().Geometry.Wings[0]
	if len(reverted.Sections) != 2 {
		t.Fatalf("expected 2 sections after Undo, got %d", len(reverted.Sections))
	}
}

func TestWingNodeDragLETETipClampsAndSingleUndo(t *testing.T) {
	w := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.5, SweepRad: 15.0 * math.Pi / 180.0, Dihedral: 0.0},
			{SpanY: 4.0, Chord: 1.2, SweepRad: 15.0 * math.Pi / 180.0, Dihedral: 0.0},
		},
	}
	ctrl, vp := newTestWingController(t, w, nil)
	const physW, physH = 800, 600

	findHandle := func(kind string, secIdx int) (wingNodeHandle, f32.Point) {
		for _, h := range vp.selectedWingNodeHandles() {
			if h.kind == kind && h.secIdx == secIdx {
				sp, ok := projectWorldToScreen(ctrl.Camera, h.pos3D, physW, physH)
				if !ok {
					t.Fatalf("failed to project %s sec %d", kind, secIdx)
				}
				return h, sp
			}
		}
		t.Fatalf("handle %s sec %d not found", kind, secIdx)
		return wingNodeHandle{}, f32.Point{}
	}

	// 1. Drag tip TE strongly toward -X to verify Chord clamps >= 0.05m and never inverts.
	_, teStart := findHandle("te", 1)
	if !vp.tryBeginWingNodeDrag(teStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on tip TE")
	}
	// Find screen direction of -X by projecting an offset point.
	negXPt, _ := projectWorldToScreen(ctrl.Camera, vp.wingNodeCur.pos3D.Add(math3d.Vec3{X: -6.0}), physW, physH)
	vp.previewWingNodeDrag(negXPt, physW, physH)
	vp.finishWingNodeDrag(negXPt, physW, physH, true)

	afterTE := ctrl.Store.Snapshot().Geometry.Wings[0]
	if afterTE.Sections[1].Chord < 0.05-1e-9 {
		t.Fatalf("chord inverted below 0.05m: %v", afterTE.Sections[1].Chord)
	}
	if math.Abs(afterTE.Sections[1].Chord-0.05) > 1e-4 {
		t.Fatalf("expected chord to clamp to 0.05m, got %v", afterTE.Sections[1].Chord)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo TE drag failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].Chord-1.2) > 1e-6 {
		t.Fatalf("Undo did not restore original tip chord 1.2, got %v", ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].Chord)
	}

	// 2. Drag tip LE in +X and +Z to update SweepRad and Dihedral.
	_, leStart := findHandle("le", 1)
	if !vp.tryBeginWingNodeDrag(leStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on tip LE")
	}
	leEnd, _ := projectWorldToScreen(ctrl.Camera, vp.wingNodeCur.pos3D.Add(math3d.Vec3{X: 1.0, Z: 0.6}), physW, physH)
	vp.previewWingNodeDrag(leEnd, physW, physH)
	vp.finishWingNodeDrag(leEnd, physW, physH, true)
	afterLE := ctrl.Store.Snapshot().Geometry.Wings[0]
	if afterLE.Sections[1].SweepRad <= 15.0*math.Pi/180.0 {
		t.Fatalf("expected tip LE +X drag to increase SweepRad, got %v", afterLE.Sections[1].SweepRad)
	}
	if afterLE.Sections[1].Dihedral <= 0.0 {
		t.Fatalf("expected tip LE +Z drag to increase Dihedral, got %v", afterLE.Sections[1].Dihedral)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo LE drag failed: %v", err)
	}

	// 3. Drag tip span handle in +Y to increase SpanY.
	_, tipStart := findHandle("tip", 1)
	if !vp.tryBeginWingNodeDrag(tipStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on tip span handle")
	}
	tipEnd, _ := projectWorldToScreen(ctrl.Camera, vp.wingNodeCur.pos3D.Add(math3d.Vec3{Y: 1.5}), physW, physH)
	vp.previewWingNodeDrag(tipEnd, physW, physH)
	vp.finishWingNodeDrag(tipEnd, physW, physH, true)
	afterTip := ctrl.Store.Snapshot().Geometry.Wings[0]
	if afterTip.Sections[1].SpanY <= 4.5 {
		t.Fatalf("expected tip span drag to increase SpanY > 4.5, got %v", afterTip.Sections[1].SpanY)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo tip drag failed: %v", err)
	}
	if math.Abs(ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].SpanY-4.0) > 1e-6 {
		t.Fatalf("Undo did not restore original SpanY 4.0, got %v", ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].SpanY)
	}
}

func TestControlSurfaceBoundaryDragClampsAndUndo(t *testing.T) {
	w := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.8, SweepRad: 0.0, Dihedral: 0.0},
			{SpanY: 5.0, Chord: 1.4, SweepRad: 0.0, Dihedral: 0.0},
		},
	}
	ctrls := []model.ControlSurfaceSpec{
		{
			ID:           "main_wing-flap",
			ParentID:     "main_wing",
			Type:         "flap",
			Slot:         model.SlotFlap,
			EtaIn:        0.15,
			EtaOut:       0.55,
			HingeFracIn:  0.72,
			HingeFracOut: 0.72,
		},
	}
	ctrl, vp := newTestWingController(t, w, ctrls)
	const physW, physH = 800, 600

	var inHandle, outHandle wingNodeHandle
	foundIn, foundOut := false, false
	for _, h := range vp.selectedWingNodeHandles() {
		if h.kind == "ctrl_in" && h.ctrlID == "main_wing-flap" {
			inHandle = h
			foundIn = true
		}
		if h.kind == "ctrl_out" && h.ctrlID == "main_wing-flap" {
			outHandle = h
			foundOut = true
		}
	}
	if !foundIn || !foundOut {
		t.Fatalf("expected ctrl_in and ctrl_out handles for configured flap")
	}

	// Drag ctrl_out way past wingtip (+10m in Y) -> must clamp <= 0.98 and > EtaIn.
	outStart, ok := projectWorldToScreen(ctrl.Camera, outHandle.pos3D, physW, physH)
	if !ok {
		t.Fatalf("project ctrl_out failed")
	}
	if !vp.tryBeginWingNodeDrag(outStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on ctrl_out")
	}
	if ctrl.SelectedControlIDSnapshot() != "main_wing-flap" {
		t.Fatalf("expected ctrl drag to select control surface")
	}
	farOut, _ := projectWorldToScreen(ctrl.Camera, outHandle.pos3D.Add(math3d.Vec3{Y: 10.0}), physW, physH)
	vp.previewWingNodeDrag(farOut, physW, physH)
	vp.finishWingNodeDrag(farOut, physW, physH, true)

	got := ctrl.Store.Snapshot().Geometry.Controls[0]
	if got.EtaIn < 0 || got.EtaOut > 1 || got.EtaIn >= got.EtaOut || got.EtaOut > 0.98+1e-9 {
		t.Fatalf("ctrl_out clamp violated: EtaIn=%v EtaOut=%v", got.EtaIn, got.EtaOut)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo ctrl_out drag failed: %v", err)
	}
	restored := ctrl.Store.Snapshot().Geometry.Controls[0]
	if math.Abs(restored.EtaOut-0.55) > 1e-6 || math.Abs(restored.EtaIn-0.15) > 1e-6 {
		t.Fatalf("Undo did not restore original EtaIn/EtaOut: got (%v, %v)", restored.EtaIn, restored.EtaOut)
	}

	// Drag ctrl_in past ctrl_out (+10m in Y) -> must clamp <= EtaOut - 0.04.
	inStart, ok := projectWorldToScreen(ctrl.Camera, inHandle.pos3D, physW, physH)
	if !ok {
		t.Fatalf("project ctrl_in failed")
	}
	if !vp.tryBeginWingNodeDrag(inStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on ctrl_in")
	}
	farIn, _ := projectWorldToScreen(ctrl.Camera, inHandle.pos3D.Add(math3d.Vec3{Y: 10.0}), physW, physH)
	vp.previewWingNodeDrag(farIn, physW, physH)
	vp.finishWingNodeDrag(farIn, physW, physH, true)

	gotIn := ctrl.Store.Snapshot().Geometry.Controls[0]
	if gotIn.EtaIn < 0 || gotIn.EtaOut > 1 || gotIn.EtaIn >= gotIn.EtaOut || gotIn.EtaOut-gotIn.EtaIn < 0.04-1e-6 {
		t.Fatalf("ctrl_in clamp violated: EtaIn=%v EtaOut=%v", gotIn.EtaIn, gotIn.EtaOut)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo ctrl_in drag failed: %v", err)
	}
	restoredIn := ctrl.Store.Snapshot().Geometry.Controls[0]
	if math.Abs(restoredIn.EtaIn-0.15) > 1e-6 {
		t.Fatalf("Undo did not restore original EtaIn=0.15, got %v", restoredIn.EtaIn)
	}
}

func TestIntermediateWingSectionSpanClampLEAndTE(t *testing.T) {
	w := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, SweepRad: 15.0 * math.Pi / 180.0, Dihedral: 0.0},
			{SpanY: 2.5, Chord: 2.0, SweepRad: 15.0 * math.Pi / 180.0, Dihedral: 0.0},
			{SpanY: 5.0, Chord: 1.0, SweepRad: 15.0 * math.Pi / 180.0, Dihedral: 0.0},
		},
	}
	ctrl, vp := newTestWingController(t, w, nil)
	ctrl.SetWingShapeMode(true)
	const physW, physH = 800, 600

	findHandle := func(kind string, secIdx int) (wingNodeHandle, f32.Point) {
		for _, h := range vp.selectedWingNodeHandles() {
			if h.kind == kind && h.secIdx == secIdx {
				sp, ok := projectWorldToScreen(ctrl.Camera, h.pos3D, physW, physH)
				if !ok {
					t.Fatalf("failed to project %s sec %d", kind, secIdx)
				}
				return h, sp
			}
		}
		t.Fatalf("handle %s sec %d not found", kind, secIdx)
		return wingNodeHandle{}, f32.Point{}
	}

	// Click without dragging selects ActiveWingStation and does not push a no-op Undo command.
	_, leStart := findHandle("le", 1)
	if !vp.tryBeginWingNodeDrag(leStart, physW, physH) {
		t.Fatalf("tryBeginWingNodeDrag failed on intermediate LE")
	}
	if ctrl.ActiveWingStation != 1 {
		t.Fatalf("expected ActiveWingStation=1 after clicking S2 LE, got %d", ctrl.ActiveWingStation)
	}
	vp.finishWingNodeDrag(leStart, physW, physH, true)
	if err := ctrl.Undo(); err == nil {
		t.Fatalf("expected click-without-drag not to commit a no-op Undo command")
	}

	// Extreme +Y and -Y drags on both intermediate LE and TE handles must strictly stay in (prev, next).
	for _, kind := range []string{"le", "te"} {
		for _, deltaY := range []float64{25.0, -25.0} {
			h, startPt := findHandle(kind, 1)
			if !vp.tryBeginWingNodeDrag(startPt, physW, physH) {
				t.Fatalf("tryBeginWingNodeDrag failed on intermediate %s", kind)
			}
			unitYPt, ok := projectWorldToScreen(ctrl.Camera, h.pos3D.Add(math3d.Vec3{Y: 1.0}), physW, physH)
			if !ok {
				t.Fatalf("failed to project unit +Y screen direction for %s", kind)
			}
			endPt := f32.Pt(
				startPt.X+(unitYPt.X-startPt.X)*float32(deltaY),
				startPt.Y+(unitYPt.Y-startPt.Y)*float32(deltaY),
			)
			vp.previewWingNodeDrag(endPt, physW, physH)
			vp.finishWingNodeDrag(endPt, physW, physH, true)

			secs := ctrl.Store.Snapshot().Geometry.Wings[0].Sections
			if !(secs[0].SpanY < secs[1].SpanY && secs[1].SpanY < secs[2].SpanY) {
				t.Fatalf("%s drag (dY=%v) inverted section order: %v, %v, %v",
					kind, deltaY, secs[0].SpanY, secs[1].SpanY, secs[2].SpanY)
			}
			if math.Abs(secs[1].SpanY-2.5) < 0.5 {
				t.Fatalf("%s drag (dY=%v) did not reposition intermediate section span: got %v",
					kind, deltaY, secs[1].SpanY)
			}
			if err := ctrl.Undo(); err != nil {
				t.Fatalf("Undo after %s drag failed: %v", kind, err)
			}
			if math.Abs(ctrl.Store.Snapshot().Geometry.Wings[0].Sections[1].SpanY-2.5) > 1e-6 {
				t.Fatalf("Undo did not restore intermediate SpanY=2.5 after %s drag", kind)
			}
		}
	}
}

func TestRemoveWingSectionAndUndo(t *testing.T) {
	w := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0},
			{SpanY: 2.5, Chord: 2.0},
			{SpanY: 5.0, Chord: 1.0},
		},
	}
	ctrl, _ := newTestWingController(t, w, nil)
	ctrl.ActiveWingStation = 1

	// Root and tip sections can never be removed.
	if ctrl.RemoveWingSection(0, 0) {
		t.Fatalf("expected RemoveWingSection to reject root section 0")
	}
	if ctrl.RemoveWingSection(0, 2) {
		t.Fatalf("expected RemoveWingSection to reject tip section 2")
	}

	// Removing intermediate section 1 leaves root+tip and clamps ActiveWingStation.
	if !ctrl.RemoveWingSection(0, 1) {
		t.Fatalf("expected RemoveWingSection(0, 1) to succeed")
	}
	after := ctrl.Store.Snapshot().Geometry.Wings[0]
	if len(after.Sections) != 2 {
		t.Fatalf("expected 2 sections after removal, got %d", len(after.Sections))
	}
	if ctrl.ActiveWingStation != 0 {
		t.Fatalf("expected ActiveWingStation=0 after removing S2, got %d", ctrl.ActiveWingStation)
	}

	// Undo restores the removed section cleanly.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo RemoveWingSection failed: %v", err)
	}
	restored := ctrl.Store.Snapshot().Geometry.Wings[0]
	if len(restored.Sections) != 3 {
		t.Fatalf("expected 3 sections after Undo, got %d", len(restored.Sections))
	}
	if math.Abs(restored.Sections[1].SpanY-2.5) > 1e-6 {
		t.Fatalf("expected restored S2 SpanY=2.5 after Undo, got %v", restored.Sections[1].SpanY)
	}
	if ctrl.ActiveWingStation < 0 || ctrl.ActiveWingStation >= len(restored.Sections) {
		t.Fatalf("ActiveWingStation out of range after Undo: %d", ctrl.ActiveWingStation)
	}
}
