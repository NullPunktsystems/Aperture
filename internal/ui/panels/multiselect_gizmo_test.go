package panels

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

func TestSelectInBoxMultiSelection(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	vp := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}
	sc := ctrl.Scene()
	if sc == nil || sc.Primary == nil {
		t.Fatalf("expected built scene")
	}
	const w, h = 640, 400
	ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w)/float64(h))

	// 1. Test screen-space fallback (fb == nil, vk == nil): full-viewport marquee selects 2+ parts
	if !vp.SelectInBox(f32.Pt(0, 0), f32.Pt(w-1, h-1), w, h) {
		t.Fatalf("SelectInBox fallback returned false")
	}
	if got := ctrl.SelectionCount(); got < 2 {
		t.Fatalf("SelectInBox fallback selected %d parts, want >= 2", got)
	}

	// 2. Test pick-buffer path via swrast Framebuffer
	ctrl.SetSelection(0, "", true)
	fb := swrast.NewFramebuffer(w, h)
	swrast.Render(fb, ctrl.Scene(), swrast.Options{
		Width:   w,
		Height:  h,
		Camera:  ctrl.Camera,
		Shading: swrast.ShadingMatte,
	})
	vp.fb = fb
	if !vp.SelectInBox(f32.Pt(0, 0), f32.Pt(w-1, h-1), w, h) {
		t.Fatalf("SelectInBox pick-buffer returned false")
	}
	if got := ctrl.SelectionCount(); got < 2 {
		t.Fatalf("SelectInBox pick-buffer selected %d parts, want >= 2", got)
	}
}

func TestMultiPartGizmoMoveAndSingleUndo(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SnapMode = false
	ctrl.SetGizmoTool("move")
	vp := &ViewportPanel{ctrl: ctrl, gizmoAxis: -1, gizmoHoverAxis: -1, wingNodeDragIdx: -1}

	cur0 := ctrl.Store.Snapshot()
	nFus := len(cur0.Geometry.Fuselages)
	origFusX0 := cur0.Geometry.Fuselages[0].Sections[0].StationX
	origWingX0 := cur0.Geometry.Wings[0].OriginCAD.X

	// Select fuselage 1 + main wing (compID = nFus + 1)
	ctrl.SetMultiSelection([]uint32{1, uint32(nFus + 1)}, nil, false, true)
	vp.SimulateGizmoDrag(0, 1.5, true)

	cur1 := ctrl.Store.Snapshot()
	if math.Abs(cur1.Geometry.Fuselages[0].Sections[0].StationX-(origFusX0+1.5)) > 1e-4 {
		t.Fatalf("multi-move fuselage X = %v, want %v", cur1.Geometry.Fuselages[0].Sections[0].StationX, origFusX0+1.5)
	}
	if math.Abs(cur1.Geometry.Wings[0].OriginCAD.X-(origWingX0+1.5)) > 1e-4 {
		t.Fatalf("multi-move wing X = %v, want %v", cur1.Geometry.Wings[0].OriginCAD.X, origWingX0+1.5)
	}

	// Single Undo restores both!
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	cur2 := ctrl.Store.Snapshot()
	if math.Abs(cur2.Geometry.Fuselages[0].Sections[0].StationX-origFusX0) > 1e-4 {
		t.Fatalf("after Undo fuselage X = %v, want %v", cur2.Geometry.Fuselages[0].Sections[0].StationX, origFusX0)
	}
	if math.Abs(cur2.Geometry.Wings[0].OriginCAD.X-origWingX0) > 1e-4 {
		t.Fatalf("after Undo wing X = %v, want %v", cur2.Geometry.Wings[0].OriginCAD.X, origWingX0)
	}
}

func TestMatrixComposedRotationNoGimbalLock(t *testing.T) {
	// Cylinder pitched 90 deg around Y (standing upright vertically)
	origDeg := math3d.Vec3{X: 0, Y: 90, Z: 0}
	rotX := viewport.ComposeRotationEulerDeg(origDeg, math3d.Vec3{X: 1, Y: 0, Z: 0}, 30)
	rotZ := viewport.ComposeRotationEulerDeg(origDeg, math3d.Vec3{X: 0, Y: 0, Z: 1}, 30)

	// Test vector along local +X (which points along world -Z after Ry=90)
	// and local +Y (world +Y) to verify X-ring and Z-ring produce distinct orthogonal world rotations!
	v := math3d.Vec3{X: 1, Y: 0.5, Z: 0.25}
	pX := model.RotatePointEulerDeg(v, rotX)
	pZ := model.RotatePointEulerDeg(v, rotZ)

	// Expected via direct Rodrigues composition: R_delta * (R_orig * v)
	vOrig := model.RotatePointEulerDeg(v, origDeg)
	wantX := viewport.Mat3MulVec(viewport.AxisAngleDegToMat3(math3d.Vec3{X: 1}, 30), vOrig)
	wantZ := viewport.Mat3MulVec(viewport.AxisAngleDegToMat3(math3d.Vec3{Z: 1}, 30), vOrig)

	if pX.Sub(wantX).Norm() > 1e-6 {
		t.Fatalf("X-ring rotation mismatch: got %v, want %v (rotX=%v)", pX, wantX, rotX)
	}
	if pZ.Sub(wantZ).Norm() > 1e-6 {
		t.Fatalf("Z-ring rotation mismatch: got %v, want %v (rotZ=%v)", pZ, wantZ, rotZ)
	}
	if pX.Sub(pZ).Norm() < 0.25 {
		t.Fatalf("X-ring and Z-ring collapsed (gimbal lock): pX=%v pZ=%v", pX, pZ)
	}
}

func TestRotatedFuselageScaleAnchoredFaceAndCenterline(t *testing.T) {
	orig := model.FuselageSpec{
		ID:          "cyl",
		Name:        "Upright Cylinder",
		OriginCAD:   math3d.Vec3{X: 5.0, Y: 0.0, Z: 1.0},
		RotationDeg: math3d.Vec3{X: 0, Y: 90, Z: 0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
			{StationX: 4.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
		},
	}

	// Compute world position of anchored nose vertex (StationX = 0) before scaling
	pOrig := fuselageScenePivot(orig)
	noseUnrotOrig := math3d.Vec3{X: orig.OriginCAD.X + orig.Sections[0].StationX, Y: orig.OriginCAD.Y, Z: orig.OriginCAD.Z}
	noseWorldOrig := model.RotatePointAboutEulerDeg(noseUnrotOrig, pOrig, orig.RotationDeg)

	// Scale along +X by +2.0m (one-sided, nose anchored)
	scaled, ok := applyFuselageGizmoTransformOpts(orig, 0, "scale", gizmoHitAxisX, 2.0, false)
	if !ok {
		t.Fatalf("applyFuselageGizmoTransformOpts(+X) returned false")
	}
	pNew := fuselageScenePivot(scaled)
	noseUnrotNew := math3d.Vec3{X: scaled.OriginCAD.X + scaled.Sections[0].StationX, Y: scaled.OriginCAD.Y, Z: scaled.OriginCAD.Z}
	noseWorldNew := model.RotatePointAboutEulerDeg(noseUnrotNew, pNew, scaled.RotationDeg)

	if errDist := noseWorldNew.Sub(noseWorldOrig).Norm(); errDist > 1e-4 {
		t.Fatalf("anchored nose face drifted by %.6f m (want < 1e-4 m): before=%v after=%v", errDist, noseWorldOrig, noseWorldNew)
	}

	// Scaling a centered fuselage (OriginCAD.Y == 0) along +Y must keep it on Y=0
	scaledY, ok := applyFuselageGizmoTransformOpts(orig, 0, "scale", gizmoHitAxisY, 0.8, false)
	if !ok {
		t.Fatalf("applyFuselageGizmoTransformOpts(+Y) returned false")
	}
	if math.Abs(scaledY.OriginCAD.Y) > 1e-6 {
		t.Fatalf("centered fuselage knocked off Y=0: OriginCAD.Y = %v", scaledY.OriginCAD.Y)
	}
}

func TestRenderProofPNGs(t *testing.T) {
	proofDir := os.Getenv("APERTURE_PROOF_DIR")
	if proofDir == "" {
		t.Skip("set APERTURE_PROOF_DIR to generate visual proof PNGs")
	}
	if err := os.MkdirAll(proofDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	renderAndSave := func(name string, sc *scene.Scene, cam camera.State) {
		const w, h = 960, 600
		opts := swrast.Options{
			Width:     w,
			Height:    h,
			Camera:    cam,
			Shading:   swrast.ShadingMatte,
			ShowTriad: true,
			DarkTheme: true,
			SSAA2x:    true,
		}
		var out *image.RGBA
		if vk, err := gpuvk.New(); err == nil {
			defer vk.Close()
			vk.SetViewportShadingMode(gpuvk.ShadingCADWithEdges)
			if img, err := vk.Render(nil, sc, opts, 1); err == nil {
				out = img
			}
		}
		if out == nil {
			fb := swrast.NewFramebuffer(w, h)
			swrast.Render(fb, sc, opts)
			out = fb.Image
		}
		f, err := os.Create(filepath.Join(proofDir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, out); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	// Proof 1: Plain cylinder in CAD mode (confirming zero dark/brown nose/tail bands!)
	ctrl1, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true, AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	_ = ctrl1.LoadReferenceAircraft("blank")
	ctrl1.AddFuselageRingPrimitive(32, false)
	ctrl1.SetSelection(0, "", true)
	sc1 := ctrl1.Scene()
	cam1 := camera.DefaultIso()
	cam1.FitBBoxAspect(sc1.Primary.BBox, 960.0/600.0)
	renderAndSave("cad_cylinder_clean.png", sc1, cam1)

	// Proof 2: 2+ parts Shift-selected simultaneously in CAD mode (both highlighted together!)
	ctrl2, err := app.NewControllerWithOptions(nil, app.ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	nFus := len(ctrl2.Store.Snapshot().Geometry.Fuselages)
	ctrl2.SetSelection(1, "", false)
	ctrl2.ToggleSelection(uint32(nFus+1), "", true)
	sc2 := ctrl2.Scene()
	cam2 := camera.DefaultIso()
	cam2.FitBBoxAspect(sc2.Primary.BBox, 960.0/600.0)
	renderAndSave("cad_multiselect_parts.png", sc2, cam2)
}
