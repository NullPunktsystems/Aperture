package panels

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestB2_GizmoDragCancelRestoresExactTransform(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := newViewportPanel(ctrl)
	ctrl.SetSelection(1, "", true)
	ctrl.SetGizmoTool("move")

	origRev := ctrl.Store.Snapshot().Revision
	origOrigin := ctrl.Store.Snapshot().Geometry.Fuselages[0].OriginCAD

	// Start a real gizmo drag, mutate live preview, then cancel via CancelActiveGizmoDrag (Esc / RMB path).
	vp.beginGizmoDrag(gizmoHitAxisX)
	vp.gizmoAccumM = 1.75
	vp.previewGizmoDrag()

	if !ctrl.HasPreviewModel() {
		t.Fatalf("expected active preview model during gizmo drag")
	}
	if !vp.CancelActiveGizmoDrag() {
		t.Fatalf("expected CancelActiveGizmoDrag to report cancelled=true")
	}
	if ctrl.HasPreviewModel() {
		t.Fatalf("expected preview model cleared after cancel")
	}
	if vp.gizmoAxis != -1 {
		t.Fatalf("expected gizmoAxis=-1 after cancel, got %d", vp.gizmoAxis)
	}
	gotSnap := ctrl.Store.Snapshot()
	if gotSnap.Revision != origRev {
		t.Fatalf("cancel must not commit: rev changed %s -> %s", origRev, gotSnap.Revision)
	}
	if gotSnap.Geometry.Fuselages[0].OriginCAD != origOrigin {
		t.Fatalf("expected exact pre-drag origin %+v, got %+v", origOrigin, gotSnap.Geometry.Fuselages[0].OriginCAD)
	}
}

func TestB2_UnifiedShadingStateSync(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	SetViewportShading(ctrl, UnifiedShadingShaded)
	mode, seg, isXRay := ResolveUnifiedShading(ctrl)
	if mode != UnifiedShadingShaded || seg != 1 || isXRay || ctrl.ViewportShading != gpuvk.ShadingCAD || ctrl.Shading != swrast.ShadingMatte {
		t.Fatalf("SHADED mismatch: mode=%v seg=%d xray=%v vp=%v sh=%v", mode, seg, isXRay, ctrl.ViewportShading, ctrl.Shading)
	}

	// W toggles Wireframe on, then back to previous solid mode (SHADED).
	if !ToggleWireframeShading(ctrl) {
		t.Fatalf("expected ToggleWireframeShading to enter wireframe")
	}
	mode, seg, isXRay = ResolveUnifiedShading(ctrl)
	if mode != UnifiedShadingWire || seg != 2 || isXRay || ctrl.ViewportShading != gpuvk.ShadingWireframe || ctrl.Shading != swrast.ShadingWireframeHLR {
		t.Fatalf("WIRE mismatch: mode=%v seg=%d xray=%v vp=%v sh=%v", mode, seg, isXRay, ctrl.ViewportShading, ctrl.Shading)
	}
	if ToggleWireframeShading(ctrl) {
		t.Fatalf("expected second ToggleWireframeShading to exit wireframe")
	}
	if mode, seg, _ = ResolveUnifiedShading(ctrl); mode != UnifiedShadingShaded || seg != 1 {
		t.Fatalf("expected W toggle-off to restore SHADED, got mode=%v seg=%d", mode, seg)
	}

	// X toggles X-Ray on, then restores SHADED cleanly.
	if !ToggleXRayShading(ctrl) {
		t.Fatalf("expected ToggleXRayShading to enter X-Ray")
	}
	if mode, seg, isXRay = ResolveUnifiedShading(ctrl); mode != UnifiedShadingXRay || seg != -1 || !isXRay || ctrl.Shading != swrast.ShadingXRay {
		t.Fatalf("XRAY mismatch: mode=%v seg=%d xray=%v sh=%v", mode, seg, isXRay, ctrl.Shading)
	}
	if ToggleXRayShading(ctrl) {
		t.Fatalf("expected second ToggleXRayShading to exit X-Ray")
	}
	if mode, seg, isXRay = ResolveUnifiedShading(ctrl); mode != UnifiedShadingShaded || seg != 1 || isXRay {
		t.Fatalf("expected X toggle-off to restore SHADED, got mode=%v seg=%d xray=%v", mode, seg, isXRay)
	}
}

func TestB2_AlignCenterNoseAndMatchParentDiameter(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Add a second fuselage pod offset in X and Y with smaller diameter.
	ctrl.AddFuselageRingPrimitive(16, true)
	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) < 2 {
		t.Fatalf("expected >= 2 fuselages, got %d", len(snap.Geometry.Fuselages))
	}
	podIdx := len(snap.Geometry.Fuselages) - 1
	ctrl.SetSelection(uint32(podIdx+1), "", true)

	// Offset pod off-center in Y and X.
	origPod := cloneFuselageSpec(snap.Geometry.Fuselages[podIdx])
	shifted := cloneFuselageSpec(origPod)
	shifted.OriginCAD = math3d.Vec3{X: 3.5, Y: 2.25, Z: 0}
	shifted.Sections[0].OffsetY = 0.4
	shifted.Sections[0].ContourYZ = nil
	shifted.Sections[0].Width = 0.4
	shifted.Sections[0].Height = 0.4
	if !commitFuselageTransform(ctrl, podIdx, origPod, shifted, "test-shift", "shift pod") {
		t.Fatalf("failed to shift pod")
	}

	// 1. Center Y=0
	if !AlignSelectedCenterY0(ctrl) {
		t.Fatalf("AlignSelectedCenterY0 failed")
	}
	got := ctrl.Store.Snapshot().Geometry.Fuselages[podIdx]
	if math.Abs(got.OriginCAD.Y) > 1e-6 || math.Abs(got.Sections[0].OffsetY) > 1e-6 {
		t.Fatalf("expected Y=0, got originY=%.4f offY=%.4f", got.OriginCAD.Y, got.Sections[0].OffsetY)
	}

	// 2. Align Nose X=0
	if !AlignSelectedNoseX0(ctrl) {
		t.Fatalf("AlignSelectedNoseX0 failed")
	}
	got = ctrl.Store.Snapshot().Geometry.Fuselages[podIdx]
	minX, _ := fuselageBoundsX(got)
	if math.Abs(got.OriginCAD.X+minX) > 1e-6 {
		t.Fatalf("expected nose world X=0, got %.4f", got.OriginCAD.X+minX)
	}

	// 3. Match Parent Diameter
	parentW, parentH, ok := interpolateFuselageDimsAtX(ctrl.Store.Snapshot().Geometry.Fuselages[0], got.OriginCAD.X+got.Sections[0].StationX)
	if !ok {
		t.Fatalf("expected valid parent dims")
	}
	if !MatchSelectedParentDiameter(ctrl) {
		t.Fatalf("MatchSelectedParentDiameter failed")
	}
	got = ctrl.Store.Snapshot().Geometry.Fuselages[podIdx]
	gotW, gotH := app.FuselageSectionEffectiveDims(got.Sections[0])
	if math.Abs(gotW-parentW) > 1e-3 || math.Abs(gotH-parentH) > 1e-3 {
		t.Fatalf("expected matched diameter (%.3f, %.3f), got (%.3f, %.3f)", parentW, parentH, gotW, gotH)
	}

	// Single Undo reverts MatchSelectedParentDiameter cleanly.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	reverted := ctrl.Store.Snapshot().Geometry.Fuselages[podIdx]
	revW, _ := app.FuselageSectionEffectiveDims(reverted.Sections[0])
	if math.Abs(revW-0.4) > 1e-3 {
		t.Fatalf("expected Undo to restore width 0.4, got %.3f", revW)
	}
}

func TestB2_MultiAxisSectionCutAnd3DTapeMeasureSnap(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Multi-axis section cut X, Y, Z.
	SetSectionCutPosition(ctrl, SectionAxisX, 4.5)
	pl, ax, pos := ComputeSectionSlicePlane(ctrl)
	if pl == nil || ax != SectionAxisX || pos != 4.5 || (*pl != [4]float32{1, 0, 0, -4.5}) {
		t.Fatalf("X slice plane mismatch: pl=%v ax=%v pos=%v", pl, ax, pos)
	}
	SetSectionCutPosition(ctrl, SectionAxisY, 1.25)
	pl, ax, pos = ComputeSectionSlicePlane(ctrl)
	if pl == nil || ax != SectionAxisY || math.Abs(float64(pos-1.25)) > 1e-4 || (*pl)[1] != 1 {
		t.Fatalf("Y slice plane mismatch: pl=%v ax=%v pos=%v", pl, ax, pos)
	}
	SetSectionCutPosition(ctrl, SectionAxisZ, -0.5)
	pl, ax, pos = ComputeSectionSlicePlane(ctrl)
	if pl == nil || ax != SectionAxisZ || math.Abs(float64(pos-(-0.5))) > 1e-4 || (*pl)[2] != 1 {
		t.Fatalf("Z slice plane mismatch: pl=%v ax=%v pos=%v", pl, ax, pos)
	}

	// 3D Tape Measure: dX/dY/dZ + ground-clearance angle.
	ro := ComputeMeasureDelta(math3d.Vec3{X: 0, Y: 0, Z: 0}, math3d.Vec3{X: 3, Y: 4, Z: 5}, "Gear", "Tail")
	if !ro.Valid {
		t.Fatalf("expected valid MeasureReadout")
	}
	if math.Abs(ro.DX-3) > 1e-6 || math.Abs(ro.DY-4) > 1e-6 || math.Abs(ro.DZ-5) > 1e-6 {
		t.Fatalf("delta mismatch: %+v", ro)
	}
	// Horizontal distance = hypot(3, 4) = 5, dZ = 5 -> ground-clearance angle = 45.0 deg.
	if math.Abs(ro.GroundClearanceAngleDeg-45.0) > 1e-4 {
		t.Fatalf("expected 45.0 deg ground-clearance angle, got %.4f", ro.GroundClearanceAngleDeg)
	}
	summary := FormatMeasureSummary(ro, units.SystemSI)
	if !strings.Contains(summary, "45.0°") {
		t.Fatalf("expected summary to include ground-clearance angle, got %q", summary)
	}

	// Vertex & Surface snapping against a known single-triangle scene.
	triScene := &scene.Scene{
		Primary: &scene.MeshBuffer{
			Positions: []float32{
				0, -1, 0,
				0, 1, 0,
				2, 0, 0,
			},
			Indices: []uint32{0, 1, 2},
		},
	}
	cam := camera.DefaultIso()
	cam.Target = math3d.Vec3{X: 0.6, Y: 0, Z: 0}
	cam.Distance = 6.0

	// Snap to vertex (2, 0, 0).
	vPt, ok := projectWorldToScreen(cam, math3d.Vec3{X: 2, Y: 0, Z: 0}, 800, 600)
	if !ok {
		t.Fatalf("failed to project test vertex")
	}
	snapped, kind, okSnap := SnapMeasurePointToScene(cam, f32.Pt(vPt.X+2, vPt.Y-2), 800, 600, triScene, 12.0)
	if !okSnap || kind != "vertex" || snapped.Sub(math3d.Vec3{X: 2, Y: 0, Z: 0}).Norm() > 1e-4 {
		t.Fatalf("expected vertex snap to (2,0,0), got ok=%v kind=%q pt=%+v", okSnap, kind, snapped)
	}

	// Snap to triangle centroid surface (farther than 2px from vertices).
	cPt, ok := projectWorldToScreen(cam, math3d.Vec3{X: 0.66, Y: 0, Z: 0}, 800, 600)
	if !ok {
		t.Fatalf("failed to project test centroid")
	}
	snappedS, kindS, okS := SnapMeasurePointToScene(cam, cPt, 800, 600, triScene, 4.0)
	if !okS || kindS != "surface" || math.Abs(snappedS.Z) > 1e-3 {
		t.Fatalf("expected surface snap on Z=0 triangle, got ok=%v kind=%q pt=%+v", okS, kindS, snappedS)
	}
}

func TestB2_MassSpherePickDragCommitAndExternalHandleHook(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Ensure at least one discrete mass item exists.
	snap := ctrl.Store.Snapshot()
	if len(snap.MassItems) == 0 {
		cmd := &model.FuncCommand{
			CmdID: "add-test-mass",
			Desc:  "Add test mass item",
			Paths: []string{"mass_items"},
			DoFn: func(m *model.AircraftModel) error {
				m.MassItems = append(m.MassItems, model.MassItem{
					ID:     "payload_1",
					Name:   "Payload Bay",
					MassKg: 420,
					CGCAD:  math3d.Vec3{X: 4.0, Y: 0, Z: 0.1},
				})
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if len(m.MassItems) > 0 {
					m.MassItems = m.MassItems[:len(m.MassItems)-1]
				}
				return nil
			},
		}
		if err := ctrl.CommitEditInteractive(cmd); err != nil {
			t.Fatalf("add mass item: %v", err)
		}
	}

	vp := newViewportPanel(ctrl)
	handles := vp.collectViewportPointHandles()
	if len(handles) == 0 {
		t.Fatalf("expected discrete mass spheres as pickable point handles")
	}
	h0 := handles[0]
	origPos := h0.Position

	// Drag with cancel (commit=false) must restore exact position.
	if !vp.SimulatePointHandleDrag(h0.ID, math3d.Vec3{X: 1.5, Y: 0, Z: 0}, false) {
		t.Fatalf("SimulatePointHandleDrag cancel failed")
	}
	if got := ctrl.Store.Snapshot().MassItems[0].CGCAD; got != origPos {
		t.Fatalf("cancel mutated mass item: got %+v want %+v", got, origPos)
	}

	// Drag with commit=true must persist and be undoable.
	delta := math3d.Vec3{X: 0.75, Y: 0, Z: -0.25}
	if !vp.SimulatePointHandleDrag(h0.ID, delta, true) {
		t.Fatalf("SimulatePointHandleDrag commit failed")
	}
	wantPos := origPos.Add(delta)
	if got := ctrl.Store.Snapshot().MassItems[0].CGCAD; got.Sub(wantPos).Norm() > 1e-6 {
		t.Fatalf("expected mass sphere at %+v, got %+v", wantPos, got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo mass sphere drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().MassItems[0].CGCAD; got.Sub(origPos).Norm() > 1e-6 {
		t.Fatalf("expected Undo to restore %+v, got %+v", origPos, got)
	}

	// Verify Stage-2 hook for B4 ThrustPointCAD binds onto the exact same pipeline.
	var thrustCommitted math3d.Vec3
	RegisterViewportPointHandles(vp, func(_ *app.Controller) []ViewportPointHandle {
		return []ViewportPointHandle{{
			ID:       "thrust:0",
			Kind:     "thrust",
			Label:    "Thrust Point",
			Position: math3d.Vec3{X: 10, Y: 0, Z: 0},
			OnCommit: func(_, next math3d.Vec3) { thrustCommitted = next },
		}}
	})
	defer ClearViewportPointHandles(vp)
	if !vp.SimulatePointHandleDrag("thrust:0", math3d.Vec3{X: 0.5, Y: 0, Z: 0}, true) {
		t.Fatalf("external ThrustPointCAD handle drag failed")
	}
	if math.Abs(thrustCommitted.X-10.5) > 1e-6 {
		t.Fatalf("expected thrust handle committed at X=10.5, got %+v", thrustCommitted)
	}
}

func TestB2_HonestOverlaysRocketXCPAndVLMFieldMeshCp(t *testing.T) {
	// 1. Blank aircraft with zero mass & zero hardware: zero fabricated numbers.
	blank := kinematics.NewBlankAircraft("EmptyTest", "custom")
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController blank: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	ctrl.SetModel(blank)

	ro := ResolveHonestCGAndNP(ctrl)
	if ro.HasCG || ro.MassKg == 14800 || ro.HasNP || strings.Contains(ro.CGTag, "14800") || strings.Contains(ro.NPTag, "+6.5%") {
		t.Fatalf("fabricated overlay data leaked on empty aircraft: %+v", ro)
	}
	fPts, hPts, bPts := BuildHardwareRoutingPolylines(ctrl)
	if len(fPts) != 0 || len(hPts) != 0 || len(bPts) != 0 {
		t.Fatalf("fabricated static pipes leaked with zero hardware: fuel=%d hyd=%d bus=%d", len(fPts), len(hPts), len(bPts))
	}

	// 2. Rocket Mode displays real Rocket X_CP and static margin in calibers (cal).
	rkt := kinematics.NewBlankAircraft("SoundingRocket", "rocket")
	rkt.Geometry.Fuselages = []model.FuselageSpec{{
		ID:           "body",
		Name:         "Airframe",
		FrontCapType: "ogive",
		FrontCapLenM: 0.45,
		Sections: []model.FuselageSection{
			{StationX: 0.45, Width: 0.12, Height: 0.12, Shape: "circle"},
			{StationX: 2.00, Width: 0.12, Height: 0.12, Shape: "circle"},
		},
	}}
	rkt.Geometry.Wings = []model.WingSpec{{
		ID:        "fins",
		Name:      "Tail Fins",
		Role:      "vstab",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 1.65, Y: 0.06, Z: 0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 0.28, SweepRad: 0.35},
			{SpanY: 0.14, Chord: 0.10},
		},
	}}
	rkt.MassItems = []model.MassItem{
		{ID: "motor", Name: "Motor", MassKg: 12.0, FuelMassKg: 4.0, CGCAD: math3d.Vec3{X: 1.4, Y: 0, Z: 0}},
		{ID: "payload", Name: "Payload", MassKg: 8.0, CGCAD: math3d.Vec3{X: 0.7, Y: 0, Z: 0}},
	}
	ctrlRkt, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController rocket: %v", err)
	}
	defer ctrlRkt.CancelBackgroundRefresh()
	ctrlRkt.SetModel(rkt)

	roRkt := ResolveHonestCGAndNP(ctrlRkt)
	if !roRkt.RocketMode || !roRkt.HasNP || roRkt.RocketXCP <= 0 || !strings.Contains(roRkt.NPTag, "cal") {
		t.Fatalf("expected real Rocket X_CP/cal readout, got %+v", roRkt)
	}

	// 3. VLM AeroFieldMesh Cp contour coloring maps real Cp values onto mesh triangles.
	mb := &scene.MeshBuffer{
		Positions: []float32{
			0, 0, 0, 1, 0, 0, 0, 1, 0,
			10, 0, 0, 11, 0, 0, 10, 1, 0,
		},
		Indices: []uint32{0, 1, 2, 3, 4, 5},
	}
	fm := &aero.AeroFieldMesh{
		Positions: []float32{
			0.3, 0.3, 0,
			10.3, 0.3, 0,
		},
		Cp: []float32{-1.25, 0.45},
	}
	ov := BuildAeroFieldMeshCpOverlay(mb, fm)
	if ov == nil || len(ov.Values) != 2 {
		t.Fatalf("expected 2 per-triangle Cp values, got %+v", ov)
	}
	if math.Abs(float64(ov.Values[0])-(-1.25)) > 1e-4 || math.Abs(float64(ov.Values[1])-0.45) > 1e-4 {
		t.Fatalf("unexpected Cp mapping: %+v", ov.Values)
	}
}

func TestB2_ThreeViewCalibrationAndCSEUnderlay(t *testing.T) {
	// 2-point scale calibration math: 200 px separating nose & tail of a 15.0 m aircraft -> 0.075 m/px.
	mpp, ok := CalibrateTwoPointScale([2]float64{100, 50}, [2]float64{300, 50}, 15.0)
	if !ok || math.Abs(mpp-0.075) > 1e-9 {
		t.Fatalf("expected 0.075 m/px, got ok=%v mpp=%v", ok, mpp)
	}
	if _, okBad := CalibrateTwoPointScale([2]float64{10, 10}, [2]float64{10, 10}, 5.0); okBad {
		t.Fatalf("expected coincident calibration points to be rejected")
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	pl := RefPlaneCalibration{Active: true, Path: "front.png", Image: img}
	if !pl.ApplyTwoPointCalibration([2]float64{0, 0}, [2]float64{200, 0}, 10.0, math3d.Vec3{X: 2.0}) {
		t.Fatalf("ApplyTwoPointCalibration failed")
	}
	corners, okC := pl.WorldCorners(RefPlaneFront)
	if !okC {
		t.Fatalf("WorldCorners(Front) failed")
	}
	// Front plane is YZ at X=2.0, width 10m (Y in [-5, +5]), height 5m (Z in [-2.5, +2.5]).
	if math.Abs(corners[0].X-2.0) > 1e-6 || math.Abs(corners[1].Y-5.0) > 1e-6 || math.Abs(corners[0].Z-2.5) > 1e-6 {
		t.Fatalf("unexpected Front plane corners: %+v", corners)
	}

	SetThreeViewPlane(ctrl, RefPlaneFront, pl)
	gotSt := GetThreeViewState(ctrl)
	if !gotSt.Planes[RefPlaneFront].Calibrated || math.Abs(gotSt.Planes[RefPlaneFront].MetersPerPixel-0.05) > 1e-9 {
		t.Fatalf("GetThreeViewState round-trip mismatch: %+v", gotSt.Planes[RefPlaneFront])
	}

	// CSE Underlay toggle & headless layout smoke test.
	loopPanel := NewLoopEditorPanel(ctrl)
	loopPanel.SetCSEUnderlayEnabled(true)
	if !loopPanel.CSEUnderlayEnabled() {
		t.Fatalf("expected CSE underlay enabled")
	}
	th := theme.New()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(340, 680)),
	}
	dims := loopPanel.Layout(gtx, th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("expected non-empty LoopEditorPanel layout, got %+v", dims.Size)
	}
}
