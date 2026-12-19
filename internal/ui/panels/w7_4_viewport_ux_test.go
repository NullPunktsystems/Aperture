package panels

import (
	"image"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

func newW7_4TestController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	return ctrl
}

func TestW7_4_ViewCubeOnOrbitAndSecondaryClick(t *testing.T) {
	ctrl := newW7_4TestController(t)
	vp := NewViewportPanel(ctrl)
	vp.lastW, vp.lastH = 1280, 720

	// 1. ViewCubeCallbacks.OnOrbit (#7 / #51)
	ctrl.Camera.Proj = camera.Orthographic
	yaw0 := ctrl.Camera.YawRad
	pitch0 := ctrl.Camera.PitchRad
	cb := vp.viewCubeCallbacks(1280.0 / 720.0)
	if cb.OnOrbit == nil {
		t.Fatalf("ViewCubeCallbacks.OnOrbit must be wired")
	}
	cb.OnOrbit(0.25, -0.15)
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("OnOrbit should exit Orthographic into Perspective, got %v", ctrl.Camera.Proj)
	}
	if math.Abs(ctrl.Camera.YawRad-yaw0) < 1e-6 || math.Abs(ctrl.Camera.PitchRad-pitch0) < 1e-6 {
		t.Fatalf("OnOrbit did not update camera yaw/pitch: before=(%.4f,%.4f) after=(%.4f,%.4f)",
			yaw0, pitch0, ctrl.Camera.YawRad, ctrl.Camera.PitchRad)
	}

	// 2. CanvasController.OnSecondaryClick (#7 / #51)
	var router input.Router
	var ops op.Ops
	bounds := image.Rect(0, 0, 1280, 720)
	var canvasCtrl viewport.CanvasController
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Now:         time.Now(),
		Constraints: layout.Exact(bounds.Size()),
	}
	// First frame registers pointer filter on canvasCtrl.
	canvasCtrl.HandleEvents(gtx, bounds, vp.canvasCallbacks(1280, 720))
	router.Frame(gtx.Ops)

	clickPos := f32.Pt(420, 310)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: clickPos},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: clickPos},
	)
	ops.Reset()
	gtx.Ops = &ops
	canvasCtrl.HandleEvents(gtx, bounds, vp.canvasCallbacks(1280, 720))
	if !vp.ctxMenuOpen {
		t.Fatalf("CanvasController.OnSecondaryClick did not open viewport context menu")
	}
	if vp.ctxMenuPos != image.Pt(420, 310) {
		t.Fatalf("context menu position = %v, want (420, 310)", vp.ctxMenuPos)
	}
}

func TestW7_4_ZoomAtCursorInvariancePerspectiveAndOrtho(t *testing.T) {
	const (
		physW = 1280
		physH = 720
	)
	aspect := float64(physW) / float64(physH)
	for _, tc := range []struct {
		name string
		proj camera.Projection
	}{
		{name: "Perspective", proj: camera.Perspective},
		{name: "Orthographic", proj: camera.Orthographic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := newW7_4TestController(t)
			ctrl.Camera = camera.DefaultIso()
			ctrl.Camera.Proj = tc.proj
			ctrl.Camera.Target = math3d.Vec3{X: 3.0, Y: 0.5, Z: 0.2}
			ctrl.Camera.Distance = 16.0
			ctrl.Camera.YawRad = 0.65
			ctrl.Camera.PitchRad = 0.35

			vp := NewViewportPanel(ctrl)
			// Choose a world point on the camera's target plane offset from Target.
			right, up, _ := ctrl.Camera.Basis()
			worldAnchor := ctrl.Camera.Target.Add(right.Scale(2.4)).Add(up.Scale(-1.3))
			beforePt, ok := viewport.ProjectWorldToScreen(ctrl.Camera, worldAnchor, physW, physH)
			if !ok {
				t.Fatalf("failed to project worldAnchor before zoom")
			}
			distBefore := ctrl.Camera.Distance

			// Scroll up (negative Scroll.Y in Gio) zooms in toward cursor.
			vp.zoomCameraAtCursor(beforePt, -120, physW, physH)

			if ctrl.Camera.Distance >= distBefore {
				t.Fatalf("expected distance to shrink on zoom-in: before=%.3f after=%.3f", distBefore, ctrl.Camera.Distance)
			}
			afterPt, ok := viewport.ProjectWorldToScreen(ctrl.Camera, worldAnchor, physW, physH)
			if !ok {
				t.Fatalf("failed to project worldAnchor after zoom")
			}
			errPx := math.Hypot(float64(afterPt.X-beforePt.X), float64(afterPt.Y-beforePt.Y))
			if errPx > 1.5 {
				t.Fatalf("%s ZoomAtCursor drift = %.3f px (before=%v, after=%v, aspect=%.3f), want <= 1.5 px",
					tc.name, errPx, beforePt, afterPt, aspect)
			}
		})
	}
}

func TestW7_4_AdaptiveGridDecadeSwitching(t *testing.T) {
	cases := []struct {
		name      string
		distance  float64
		wantMinor float64
		dark      bool
	}{
		{name: "1cm_decade_dark", distance: 0.25, wantMinor: 0.01, dark: true},
		{name: "10cm_decade_light", distance: 2.2, wantMinor: 0.1, dark: false},
		{name: "1m_decade_dark", distance: 18.0, wantMinor: 1.0, dark: true},
		{name: "10m_decade_light", distance: 85.0, wantMinor: 10.0, dark: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cam := camera.DefaultIso()
			cam.Target = math3d.Vec3{X: 3.7, Y: -2.3, Z: 1.5}
			cam.Distance = tc.distance
			segs, cfg := BuildViewportAdaptiveGrid(cam, tc.dark)
			if math.Abs(cfg.MinorStep-tc.wantMinor) > 1e-9 {
				t.Fatalf("cam.Distance=%.2f MinorStep=%.4f, want %.4f", tc.distance, cfg.MinorStep, tc.wantMinor)
			}
			if len(segs) == 0 {
				t.Fatalf("expected non-empty adaptive grid segments for distance=%.2f", tc.distance)
			}
			if cfg.Origin.Z != 0 {
				t.Fatalf("adaptive grid origin Z = %.3f, want 0", cfg.Origin.Z)
			}
		})
	}
}

func TestW7_4_GizmoScaleUniformAndEdgeOnShaftCulling(t *testing.T) {
	const (
		physW = 1280
		physH = 720
	)
	ctrl := newW7_4TestController(t)
	hw := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{{
			ID:          "w7_4_test_box",
			Name:        "Test Avionics Box",
			PositionCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
			LengthM:     1.0,
			WidthM:      0.8,
			HeightM:     0.6,
		}},
	}
	ctrl.SetHardwareLayout(hw)
	ctrl.SetSelection(0, "w7_4_test_box", true)
	ctrl.ActiveTool = "scale"

	vp := NewViewportPanel(ctrl)
	vp.lastW, vp.lastH = physW, physH

	// 1. Uniform center scale handle hit-test (#53)
	ctrl.Camera = camera.DefaultIso()
	ctrl.Camera.Target = math3d.Vec3{}
	ctrl.Camera.Distance = 8.0
	ctrl.Camera.YawRad = 0.7
	ctrl.Camera.PitchRad = 0.4

	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, physW, physH)
	if !g.valid || !g.isScale {
		t.Fatalf("expected valid Scale gizmo geometry")
	}
	hit, ok := vp.hitTestActiveGizmo(ctrl.Camera, g.originPt, physW, physH)
	if !ok || hit != viewport.GizmoHitScaleUniform {
		t.Fatalf("hitTestActiveGizmo at scale center = (%d, %v), want (%d, true)", hit, ok, viewport.GizmoHitScaleUniform)
	}
	if got := gizmoAxisLabel(viewport.GizmoHitScaleUniform); got != "XYZ" {
		t.Fatalf("gizmoAxisLabel(GizmoHitScaleUniform) = %q, want XYZ", got)
	}

	// Verify uniform scale drag preview + commit scales L/W/H equally.
	vp.beginGizmoDragHit(viewport.GizmoHitScaleUniform, g.originPt, physW, physH)
	vp.gizmoAccumM = 0.5 // +50% -> 1.5x uniform scale
	vp.previewUniformScaleDrag()
	vp.finishUniformScaleDrag(true)
	afterHW := ctrl.ActiveHardwareSnapshot().Find("w7_4_test_box")
	if afterHW == nil {
		t.Fatalf("hardware item missing after uniform scale")
	}
	if math.Abs(afterHW.LengthM-1.5) > 0.06 || math.Abs(afterHW.WidthM-1.2) > 0.06 || math.Abs(afterHW.HeightM-0.9) > 0.06 {
		t.Fatalf("uniform scale dims = (%.3f, %.3f, %.3f), want ~(1.500, 1.200, 0.900)",
			afterHW.LengthM, afterHW.WidthM, afterHW.HeightM)
	}

	// 2. Edge-on shaft culling |dot| > 0.94 (#54)
	// Align camera view directly along +Z (top-down orthographic) so Z axis has |dot| == 1.0 > 0.94.
	ctrl.ActiveTool = "move"
	topCam := camera.DefaultIso()
	topCam.Proj = camera.Orthographic
	topCam.Target = math3d.Vec3{}
	topCam.Distance = 10.0
	topCam.YawRad = 0
	topCam.PitchRad = math.Pi/2 - 0.01 // |dot(Z, viewDir)| > 0.999 > 0.94

	gMove := vp.resolveActiveGizmoGeometry(topCam, physW, physH)
	if !gMove.valid {
		t.Fatalf("expected valid Move gizmo in top-down view")
	}
	if gMove.tipOK[2] {
		t.Fatalf("expected Z axis shaft to be culled when edge-on (|dot| > 0.94)")
	}
	if !gMove.tipOK[0] || !gMove.tipOK[1] {
		t.Fatalf("expected X and Y shafts to remain visible in top-down view: tipOK=%v", gMove.tipOK)
	}

	// Same edge-on check in Scale mode: +Z (idx 2) and -Z (idx 5) culled.
	ctrl.ActiveTool = "scale"
	gScale := vp.resolveActiveGizmoGeometry(topCam, physW, physH)
	if gScale.scaleTipOK[2] || gScale.scaleTipOK[5] {
		t.Fatalf("expected +Z and -Z scale handles culled when edge-on: scaleTipOK=%v", gScale.scaleTipOK)
	}
	if !gScale.scaleTipOK[0] || !gScale.scaleTipOK[1] {
		t.Fatalf("expected +X and +Y scale handles visible in top-down view: scaleTipOK=%v", gScale.scaleTipOK)
	}
}

// TestW7_4_UniformScalePreservesUndoWave46AndShiftFineDrag verifies that uniform XYZ
// scaling commits via CommitEditInteractive (preserving prior Undo entries and Wave 4-6
// sidecar stores, supporting UndoAny/RedoAny) and that Shift toggles fine-drag without
// cancelling an active GizmoHitScaleUniform drag.
func TestW7_4_UniformScalePreservesUndoWave46AndShiftFineDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.CancelAllAsyncWorkers() })
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft: %v", err)
	}

	// Populate Wave 4-6 sidecar state + a prior Undo entry.
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "keep_fairing", FilletRadiusM: 0.14}})
	customLam := composites.NewQuasiIsotropicLaminate("keep_lam", "CFK_T700_UD", nil)
	ctrl.SetWave6Laminate("main_wing", customLam)
	depthBefore := ctrl.UndoDepth()
	if depthBefore < 1 {
		t.Fatalf("expected UndoDepth >= 1 before uniform scale, got %d", depthBefore)
	}

	// Select primary fuselage (compID == 1) in scale mode.
	ctrl.SetSelection(1, "", true)
	ctrl.ActiveTool = "scale"
	origWidth := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].Width

	const physW, physH = 1280, 720
	vp := NewViewportPanel(ctrl)
	vp.lastW, vp.lastH = physW, physH
	g := vp.resolveActiveGizmoGeometry(ctrl.Camera, physW, physH)
	if !g.valid {
		t.Fatalf("expected valid gizmo geometry for fuselage")
	}

	// Simulate real user flow: Frame 1 registers canvas hit area; Frame 2 presses on
	// GizmoHitScaleUniform (acquiring focusTag & starting uniform scale drag);
	// Frame 3 registers the active-drag Shift filter; Frame 4/5 press & release Shift.
	th := theme.New()
	var router input.Router
	runFrame := func(evs ...any) {
		for _, raw := range evs {
			switch ev := raw.(type) {
			case pointer.Event:
				router.Queue(ev)
			case key.Event:
				router.Queue(ev)
			}
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(physW, physH)),
		}
		vp.layoutSingle3DCanvas(gtx, th, physW, physH)
		router.Frame(&ops)
	}
	runFrame()
	g = vp.resolveActiveGizmoGeometry(ctrl.Camera, physW, physH)
	runFrame(pointer.Event{
		Kind:     pointer.Press,
		Source:   pointer.Mouse,
		Buttons:  pointer.ButtonPrimary,
		Position: g.originPt,
	})
	if vp.gizmoAxis != viewport.GizmoHitScaleUniform {
		t.Fatalf("expected gizmoAxis == GizmoHitScaleUniform after click, got %d", vp.gizmoAxis)
	}
	// Frame 3 registers the active-drag Shift key.Filter on focused focusTag.
	runFrame()
	runFrame(key.Event{Name: key.NameShift, State: key.Press})
	if vp.gizmoAxis != viewport.GizmoHitScaleUniform {
		t.Fatalf("Shift press cancelled uniform scale drag: gizmoAxis=%d", vp.gizmoAxis)
	}
	if !vp.gizmoFineDrag {
		t.Fatalf("expected gizmoFineDrag == true on Shift press during uniform scale drag")
	}
	runFrame(key.Event{Name: key.NameShift, State: key.Release})
	if vp.gizmoAxis != viewport.GizmoHitScaleUniform {
		t.Fatalf("Shift release cancelled uniform scale drag: gizmoAxis=%d", vp.gizmoAxis)
	}
	if vp.gizmoFineDrag {
		t.Fatalf("expected gizmoFineDrag == false on Shift release during uniform scale drag")
	}

	vp.gizmoAccumM = 0.5 // +50% uniform scale
	vp.previewUniformScaleDrag()
	vp.finishUniformScaleDrag(true)

	scaledWidth := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].Width
	if math.Abs(scaledWidth-origWidth) < 1e-3 {
		t.Fatalf("expected fuselage width to change after uniform scale commit: orig=%.4f got=%.4f", origWidth, scaledWidth)
	}
	if ctrl.UndoDepth() != depthBefore+1 {
		t.Fatalf("finishUniformScaleDrag wiped undoStack: got UndoDepth=%d want %d", ctrl.UndoDepth(), depthBefore+1)
	}
	if fairings := ctrl.Wave4Fairings(); len(fairings) != 1 || fairings[0].ID != "keep_fairing" {
		t.Fatalf("finishUniformScaleDrag wiped Wave 4 fairings: %+v", fairings)
	}
	if lam, ok := ctrl.Wave6Laminate("main_wing"); !ok || lam.ID != "keep_lam" {
		t.Fatalf("finishUniformScaleDrag wiped Wave 6 laminate: ok=%v lam=%+v", ok, lam)
	}

	// UndoAny reverts uniform scale; RedoAny reapplies it.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(uniform scale): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].Width; math.Abs(got-origWidth) > 1e-6 {
		t.Fatalf("UndoAny did not restore fuselage width: got=%.6f want=%.6f", got, origWidth)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(uniform scale): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1].Width; math.Abs(got-scaledWidth) > 1e-6 {
		t.Fatalf("RedoAny did not reapply fuselage width: got=%.6f want=%.6f", got, scaledWidth)
	}
}
