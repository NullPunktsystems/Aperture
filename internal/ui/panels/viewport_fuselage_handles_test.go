package panels

import (
	"math"
	"testing"

	"gioui.org/f32"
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

	if !ShouldDrawFuselageCenterlineHandles(ctrl, false) {
		t.Fatal("expected centerline handles visible when fuselage is selected even with ShowLoopEditor=false")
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

	// Clearing selection hides centerline handles when Loop Editor is closed.
	ctrl.SetSelection(0, "", true)
	if ShouldDrawFuselageCenterlineHandles(ctrl, false) {
		t.Fatal("expected centerline handles hidden when nothing is selected")
	}
}

func TestViewportFrontRearEndHandleClickDragCancelUndo(t *testing.T) {
	ctrl, vp, w, h := setupFuselageHandleViewport(t)

	f := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	frontW, rearW, _ := fuselageEndHandleWorldPositions(f, math3d.Vec3{})
	fp, _ := projectWorldToScreen(ctrl.Camera, frontW, w, h)
	rp, _ := projectWorldToScreen(ctrl.Camera, rearW, w, h)

	// 1. Click Front handle (no drag) -> inserts 3 real editable sections (length = 0.75 * 0.5 = 0.375m), 1 Undo reverts.
	if !vp.beginFuselageNodeDrag("cap_front", 0, 0, fp) {
		t.Fatal("beginFuselageNodeDrag(cap_front) failed")
	}
	vp.finishFuselageNodeDrag(fp, w, h, true)
	afterClick := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(afterClick.Sections) != 6 {
		t.Fatalf("front handle click: expected 6 sections, got %d", len(afterClick.Sections))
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
	if len(prevFus.Sections) != 6 {
		t.Fatalf("expected 6 preview sections during drag, got %d", len(prevFus.Sections))
	}
	vp.finishFuselageNodeDrag(tp, w, h, true)
	if ctrl.HasPreviewModel() {
		t.Fatal("expected preview cleared after commit")
	}
	committed := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(committed.Sections) != 6 {
		t.Fatalf("expected 6 committed sections after rear drag, got %d", len(committed.Sections))
	}
	tip := committed.Sections[5]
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
