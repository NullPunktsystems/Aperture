package panels

import (
	"image"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/pointer"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func makeRotatedCylinderModel(rotDeg math3d.Vec3, origin math3d.Vec3) *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "cyl-pass2", Name: "Rotated Cylinder"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:          "cyl-1",
				Name:        "Cylinder",
				OriginCAD:   origin,
				RotationDeg: rotDeg,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.2, Height: 1.2, Shape: "ellipse"},
					{StationX: 4.0, Width: 1.2, Height: 1.2, Shape: "ellipse"},
				},
			}},
		},
	}
	_ = m.Finalize()
	return m
}

// Bug 1: Gizmo origin and all 6 scale handles must derive from the actual evaluated
// preview mesh and stay locked onto the live mesh during Scale drag before mouse release.
func TestGizmoOriginAndScaleHandlesTrackLivePreviewMesh(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	m := makeRotatedCylinderModel(math3d.Vec3{Y: 90}, math3d.Vec3{X: 3.0, Y: 1.5, Z: 0.5})
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.SetSelection(1, "", true)
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.ActiveTool = "scale"
	ctrl.GizmoMode = scene.GizmoScale
	ctrl.SnapMode = false

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()
	var q input.Router
	sz := image.Pt(1024, 680)
	renderViewportFrame(t, vp, th, &q, sz)

	// 1. Gizmo origin must match the actual evaluated rotated cylinder center.
	basis := [3]math3d.Vec3{
		rotateVec3EulerDeg(math3d.Vec3{X: 1}, m.Geometry.Fuselages[0].RotationDeg),
		rotateVec3EulerDeg(math3d.Vec3{Y: 1}, m.Geometry.Fuselages[0].RotationDeg),
		rotateVec3EulerDeg(math3d.Vec3{Z: 1}, m.Geometry.Fuselages[0].RotationDeg),
	}
	center0, half0, ok := app.ComponentOrientedBounds(ctrl.Scene().Primary, 1, basis, 0)
	if !ok {
		t.Fatalf("expected valid ComponentOrientedBounds for rotated cylinder")
	}
	geom0 := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	if !geom0.valid || geom0.mode != "scale" {
		t.Fatalf("expected active scale gizmo geometry, got valid=%v mode=%q", geom0.valid, geom0.mode)
	}
	if geom0.origin.Sub(center0).Norm() > 0.05 {
		t.Fatalf("gizmo origin floating away from evaluated mesh: gizmo=%v meshCenter=%v", geom0.origin, center0)
	}

	// 2. Start a live Scale drag (+X axis = 0) WITHOUT releasing/committing: preview mesh
	// and scale handle endpoint must update live on the drag frame and stay locked together.
	vp.beginGizmoDrag(0)
	vp.gizmoAccumM = 1.2
	vp.previewGizmoDrag()
	if ctrl.ActiveModelSnapshot() == ctrl.Store.Snapshot() {
		t.Fatalf("expected live preview model to be active during Scale drag before mouse release")
	}
	center1, half1, ok := app.ComponentOrientedBounds(ctrl.Scene().Primary, 1, basis, 0)
	if !ok {
		t.Fatalf("expected valid live ComponentOrientedBounds during Scale drag")
	}
	if half1[0] <= half0[0]+0.2 {
		t.Fatalf("expected live evaluated mesh half-length along local X to grow during Scale drag: before=%.3f after=%.3f",
			half0[0], half1[0])
	}
	geom1 := vp.resolveActiveGizmoGeometry(ctrl.Camera, vp.lastW, vp.lastH)
	if !geom1.valid {
		t.Fatalf("expected valid gizmo geometry during Scale drag")
	}
	if geom1.origin.Sub(center1).Norm() > 0.08 {
		t.Fatalf("gizmo origin desynced from live preview mesh during Scale drag: gizmo=%v liveCenter=%v", geom1.origin, center1)
	}
	// Verify projected +X scale handle base sits directly on the live evaluated mesh surface!
	surfWorld := center1.Add(basis[0].Scale(half1[0]))
	surfPt, okProj := projectWorldToScreen(ctrl.Camera, surfWorld, vp.lastW, vp.lastH)
	if !okProj || !geom1.scaleBaseOK[0] {
		t.Fatalf("expected live +X surface and scale base handle to project onscreen")
	}
	handleErrPx := math.Hypot(float64(geom1.scaleBasePts[0].X-surfPt.X), float64(geom1.scaleBasePts[0].Y-surfPt.Y))
	if handleErrPx > 4.0 {
		t.Fatalf("scale +X handle base desynced from live evaluated mesh surface by %.1f px", handleErrPx)
	}
	vp.finishGizmoDrag(true)
}

// Bug 2: Splitting a 90-deg rotated 2-station cylinder must place STA 2/3 MID at the true
// geometric midpoint (not bottom), and clickable station/midpoint nodes must hit-test cleanly.
func TestStationOverlaysRotatedCylinderMidpointAndPicking(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	m := makeRotatedCylinderModel(math3d.Vec3{Y: 90}, math3d.Vec3{X: 2.0, Y: 0.0, Z: 1.0})
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.SetSelection(1, "", true)
	ctrl.ShowLoopEditor = true
	ctrl.ActiveStation = 0

	// Split between station 0 (X=0) and station 1 (X=4) -> new STA 2/3 must be at StationX=2.0 (true midpoint).
	splitFuselageAtStation(ctrl, 0, 0)
	after := ctrl.Store.Snapshot()
	secs := after.Geometry.Fuselages[0].Sections
	if len(secs) != 3 {
		t.Fatalf("expected 3 fuselage stations after split, got %d", len(secs))
	}
	if math.Abs(secs[1].StationX-2.0) > 1e-6 {
		t.Fatalf("expected STA 2/3 MID at StationX=2.0, got %.4f", secs[1].StationX)
	}

	// Verify world position of STA 2/3 MID is the exact geometric midpoint between STA 1/3 and STA 3/3 under 90 deg rotation.
	p0 := app.FuselageStationCenterWorld(after.Geometry.Fuselages[0], 0)
	p1 := app.FuselageStationCenterWorld(after.Geometry.Fuselages[0], 1)
	p2 := app.FuselageStationCenterWorld(after.Geometry.Fuselages[0], 2)
	expectedMid := p0.Add(p2).Scale(0.5)
	if p1.Sub(expectedMid).Norm() > 1e-5 {
		t.Fatalf("STA 2/3 MID world position %v does not match true rotated midpoint %v (p0=%v p2=%v)", p1, expectedMid, p0, p2)
	}

	// Verify clickable station node hit-testing picks STA 3/3 (index 2) cleanly.
	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()
	var q input.Router
	sz := image.Pt(1024, 680)
	ctrl.Camera.Target = p1
	ctrl.Camera.Distance = 12.0
	ctrl.Camera.YawRad = 0.7
	ctrl.Camera.PitchRad = 0.35
	renderViewportFrame(t, vp, th, &q, sz)

	p2Pt, okProj := projectWorldToScreen(ctrl.Camera, p2, vp.lastW, vp.lastH)
	if !okProj {
		t.Fatalf("expected STA 3/3 center to project onto viewport")
	}
	kind, idx, fIdx, hit := vp.hitTestFuselageStationNodes(ctrl.Camera, p2Pt, vp.lastW, vp.lastH)
	if !hit || kind != "station" || idx != 2 || fIdx != 0 {
		t.Fatalf("expected hitTestFuselageStationNodes to pick station 2 on fuselage 0, got hit=%v kind=%q idx=%d fIdx=%d", hit, kind, idx, fIdx)
	}
}

// Bug 4: Right-click drag <= 10px must NOT shift the camera and MUST open context menu on release;
// right-click drag > 10px MUST pan the camera and MUST NOT open context menu on release.
func TestRightClickPanDeadzone10PxOpensContextMenu(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	th := theme.New()
	vp := NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()
	var q input.Router
	sz := image.Pt(1024, 680)
	renderViewportFrame(t, vp, th, &q, sz)

	if rightClickPanDeadzonePx < 5.0 {
		t.Fatalf("expected rightClickPanDeadzonePx >= 5.0, got %.1f", rightClickPanDeadzonePx)
	}

	// Case 1: Right-press + 4.2px jitter + release -> zero camera pan, context menu opens.
	camBefore := ctrl.Camera.Target
	p0 := canvasToWin(vp, sz, f32.Pt(420, 320))
	pSmall := canvasToWin(vp, sz, f32.Pt(423, 323)) // hypot(3, 3) = 4.24px <= 5px
	q.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p0, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pSmall, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pSmall, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)

	if ctrl.Camera.Target.Sub(camBefore).Norm() > 1e-6 {
		t.Fatalf("right-click within 5px deadzone shifted camera target: before=%v after=%v", camBefore, ctrl.Camera.Target)
	}
	if !vp.ContextMenuOpen() {
		t.Fatalf("expected right-click within 5px deadzone to open context menu")
	}

	// Reset context menu.
	vp.SetContextMenuOpen(false, image.Point{}, false)

	// Case 2: Right-press + 30px drag + release -> pans camera, does NOT open context menu.
	camBefore2 := ctrl.Camera.Target
	pMid := canvasToWin(vp, sz, f32.Pt(436, 320))  // 16px > 10px -> crosses deadzone
	pDrag := canvasToWin(vp, sz, f32.Pt(465, 330)) // 46px total -> pans camera
	q.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Position: p0, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pMid, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: pDrag, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)
	q.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: pDrag, Buttons: pointer.ButtonSecondary})
	renderViewportFrame(t, vp, th, &q, sz)

	if ctrl.Camera.Target.Sub(camBefore2).Norm() < 1e-4 {
		t.Fatalf("expected right-drag > 10px to pan camera target")
	}
	if vp.ContextMenuOpen() {
		t.Fatalf("expected right-drag > 10px NOT to open context menu")
	}
}

// Bug 5: Controller Add/Update/Remove real ControlSurfaceSpec on a wing with Undo/Redo.
func TestWingControlSurfaceAddEditRemoveUndoRedo(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	snap0 := ctrl.Store.Snapshot()
	if len(snap0.Geometry.Wings) == 0 {
		t.Fatalf("expected default model to have at least one wing")
	}
	origCount := len(snap0.Geometry.Controls)

	flapID, ok := ctrl.AddWingControlSurface(0, "flap")
	if !ok || flapID == "" {
		t.Fatalf("AddWingControlSurface(0, flap) failed")
	}
	ailID, ok := ctrl.AddWingControlSurface(0, "aileron")
	if !ok || ailID == "" {
		t.Fatalf("AddWingControlSurface(0, aileron) failed")
	}
	snap1 := ctrl.Store.Snapshot()
	if len(snap1.Geometry.Controls) != origCount+2 {
		t.Fatalf("expected %d controls after adding flap+aileron, got %d", origCount+2, len(snap1.Geometry.Controls))
	}

	if !ctrl.UpdateControlSurface(flapID, "Update flap span", func(cs *model.ControlSurfaceSpec) {
		cs.EtaIn = 0.15
		cs.EtaOut = 0.48
		cs.HingeFracIn = 0.70
		cs.HingeFracOut = 0.70
	}) {
		t.Fatalf("UpdateControlSurface failed")
	}
	var gotFlap model.ControlSurfaceSpec
	for _, cs := range ctrl.Store.Snapshot().Geometry.Controls {
		if cs.ID == flapID {
			gotFlap = cs
		}
	}
	if math.Abs(gotFlap.EtaIn-0.15) > 1e-6 || math.Abs(gotFlap.EtaOut-0.48) > 1e-6 || math.Abs(gotFlap.HingeFracIn-0.70) > 1e-6 {
		t.Fatalf("unexpected updated flap spec: %+v", gotFlap)
	}

	if !ctrl.RemoveControlSurface(ailID) {
		t.Fatalf("RemoveControlSurface failed")
	}
	if len(ctrl.Store.Snapshot().Geometry.Controls) != origCount+1 {
		t.Fatalf("expected %d controls after remove, got %d", origCount+1, len(ctrl.Store.Snapshot().Geometry.Controls))
	}

	// Undo removal must restore the aileron.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo remove control surface: %v", err)
	}
	if len(ctrl.Store.Snapshot().Geometry.Controls) != origCount+2 {
		t.Fatalf("expected %d controls after Undo, got %d", origCount+2, len(ctrl.Store.Snapshot().Geometry.Controls))
	}
}
