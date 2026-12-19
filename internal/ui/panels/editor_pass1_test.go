package panels

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/cse"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

func TestOrthoGizmoRingRotateUsesViewForwardNotCameraRight(t *testing.T) {
	// Set up an orthographic camera and matching perspective camera looking along +Y
	// (so fwd and right are strictly perpendicular, exposing any swapped Basis() tuple).
	persp := camera.State{
		Target:   math3d.Vec3{X: 0, Y: 0, Z: 0},
		Distance: 12.0,
		YawRad:   0.35,
		PitchRad: 0.20,
		FOVDeg:   35.0,
		Proj:     camera.Perspective,
	}

	ortho := persp
	ortho.Proj = camera.Orthographic
	ortho.OrthoHalfH = 6.0

	right, up, fwd := ortho.Basis()
	if math.Abs(fwd.Dot(right)) > 1e-6 || math.Abs(fwd.Dot(up)) > 1e-6 {
		t.Fatalf("expected orthonormal camera basis, got right=%v up=%v fwd=%v", right, up, fwd)
	}

	origin := math3d.Vec3{}
	prevPos := f32.Pt(480, 300) // right of center (400, 300)
	curPos := f32.Pt(400, 380)  // below center -> +90 deg clockwise on screen

	// Axis pointing toward camera (-fwd): ortho and perspective MUST agree on sign.
	dPerspToward := viewport.ComputeGizmoRingRotateDeg(persp, origin, fwd.Scale(-1), prevPos, curPos, 800, 600, false)
	dOrthoToward := viewport.ComputeGizmoRingRotateDeg(ortho, origin, fwd.Scale(-1), prevPos, curPos, 800, 600, false)
	if dPerspToward*dOrthoToward <= 0 {
		t.Fatalf("ortho rotate sign mismatch for axis=-fwd: persp=%.2f ortho=%.2f", dPerspToward, dOrthoToward)
	}
	// Axis pointing away from camera (+fwd): sign MUST flip relative to -fwd.
	dOrthoAway := viewport.ComputeGizmoRingRotateDeg(ortho, origin, fwd, prevPos, curPos, 800, 600, false)
	if dOrthoAway*dOrthoToward >= 0 {
		t.Fatalf("ortho rotate did not flip sign for +fwd vs -fwd: +fwd=%.2f -fwd=%.2f", dOrthoAway, dOrthoToward)
	}

	// Verify UnprojectScreenToPlaneZ uses (right, up, fwd) correctly:
	// moving right in screen X must move along camera-right, not camera-up/fwd.
	pLeft, okL := viewport.UnprojectScreenToPlaneZ(ortho, f32.Pt(300, 300), 800, 600, 0)
	pRight, okR := viewport.UnprojectScreenToPlaneZ(ortho, f32.Pt(500, 300), 800, 600, 0)
	if !okL || !okR {
		t.Fatalf("UnprojectScreenToPlaneZ failed for orthographic camera")
	}
	dxWorld := pRight.Sub(pLeft)
	if dxWorld.Dot(right) <= 0.5*dxWorld.Norm() {
		t.Fatalf("screen +X unprojection did not align with camera right: dx=%v right=%v", dxWorld, right)
	}
}

func TestHardwareGizmoScaleRotatedBasisAndAngleSnap(t *testing.T) {
	// Hardware item yawed +90 deg around Z: local +X points along world +Y.
	orig := hardware.HardwareItem{
		ID:          "hw_rot_test",
		PositionCAD: math3d.Vec3{X: 2.0, Y: 1.0, Z: 0.0},
		RotationDeg: math3d.Vec3{X: 0, Y: 0, Z: 90.0},
		LengthM:     2.0,
		WidthM:      1.0,
		HeightM:     1.0,
	}
	next, ok := applyHardwareGizmoTransform(orig, "scale", gizmoHitAxisX, 1.0)
	if !ok {
		t.Fatalf("applyHardwareGizmoTransform returned ok=false")
	}
	if math.Abs(next.LengthM-3.0) > 1e-6 {
		t.Fatalf("expected LengthM=3.0, got %.4f", next.LengthM)
	}
	// Position shift of +0.5 along local +X must become +0.5 along world +Y (0 along world X).
	if math.Abs(next.PositionCAD.X-2.0) > 1e-6 || math.Abs(next.PositionCAD.Y-1.5) > 1e-6 {
		t.Fatalf("rotated hardware scale shifted along world axis instead of local basis: got %+v, want (2.0, 1.5, 0.0)", next.PositionCAD)
	}

	// QuantizeGizmoDelta must respect custom angleSnapDeg (e.g. 15 deg from EffectiveAngleSnapDeg).
	if got := QuantizeGizmoDelta(0.4, "rotate", true, 15.0); math.Abs(got-15.0) > 1e-9 {
		t.Fatalf("QuantizeGizmoDelta(0.4, rotate, snap, 15) = %.2f, want 15.0", got)
	}
	if got := QuantizeGizmoDelta(0.4, "rotate", true, 45.0); math.Abs(got-0.0) > 1e-9 {
		t.Fatalf("QuantizeGizmoDelta(0.4, rotate, snap, 45) = %.2f, want 0.0", got)
	}

	// selectedRotationDeg must return hardware rotation when SelectedHardwareID is active.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	hw := ctrl.ActiveHardwareSnapshot()
	if hw != nil && len(hw.Items) > 0 {
		id := hw.Items[0].ID
		wantRot := math3d.Vec3{X: 10, Y: -20, Z: 35}
		if !ctrl.SetHardwareRotation(id, wantRot) {
			t.Fatalf("SetHardwareRotation failed")
		}
		ctrl.SetSelection(0, id, true)
		vp := NewViewportPanel(ctrl)
		gotRot := vp.selectedRotationDeg()
		if math.Abs(gotRot.X-wantRot.X) > 1e-4 || math.Abs(gotRot.Y-wantRot.Y) > 1e-4 || math.Abs(gotRot.Z-wantRot.Z) > 1e-4 {
			t.Fatalf("selectedRotationDeg() for hardware = %+v, want %+v", gotRot, wantRot)
		}
	}
}

func TestFuselageStationOverlayTransformsAndSymmetry(t *testing.T) {
	// Fuselage with RotationDeg, Symmetric offset, and section with RotateDeg + OffsetY.
	fus := model.FuselageSpec{
		ID:          "nacelle_sym",
		OriginCAD:   math3d.Vec3{X: 0, Y: 2.0, Z: 0},
		RotationDeg: math3d.Vec3{X: 0, Y: 90.0, Z: 0},
		Symmetric:   true,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2.0, Height: 1.0, OffsetY: 0.25, RotateDeg: 30.0, Shape: "ellipse"},
			{StationX: 4.0, Width: 2.0, Height: 1.0, OffsetY: 0.25, RotateDeg: 30.0, Shape: "ellipse"},
		},
	}

	// BuildAllFuselageStationLoops must emit mirrored loops for Symmetric offset fuselage
	// AND apply f.RotationDeg around the fuselage pivot (X=2.0).
	loops := scene.BuildAllFuselageStationLoops(fus, 16)
	if len(loops) != 4 {
		t.Fatalf("expected 4 station loops (2 starboard + 2 mirrored port), got %d", len(loops))
	}
	// Station 0 (StationX=0, 2m ahead of pivot X=2) pitched +90 deg about Y moves toward X~2, Z~+2.
	if math.Abs(loops[0][0].X-2.0) > 1.2 || loops[0][0].Z < 0.5 {
		t.Fatalf("BuildFuselageStationLoop did not apply f.RotationDeg: pt0=%+v", loops[0][0])
	}
	// Mirrored loop must be on the -Y side.
	if loops[2][0].Y >= 0 {
		t.Fatalf("expected mirrored station loop on -Y side, got Y=%.3f", loops[2][0].Y)
	}

	// Baking a rotated parametric section via cse.ApplyVertexDrag zeroes RotateDeg/OffsetY,
	// so fuselageStationWorldPoints must not double-apply them.
	cs := fuselageSectionToCSEForFuselage(fus, fus.Sections[0])
	pts := cse.ContourPoints(cs, cse.DefaultVertexCount)
	baked := cseSectionToFuselage(cse.ApplyVertexDrag(cs, 0, pts[0][0], pts[0][1], false, false, nil))
	if baked.RotateDeg != 0 || baked.OffsetY != 0 {
		t.Fatalf("expected baked section RotateDeg=0 OffsetY=0, got %+v", baked)
	}
	fusBaked := fus
	fusBaked.Sections = []model.FuselageSection{baked, fus.Sections[1]}
	wParam, _ := fuselageStationWorldPoints(fus, 0)
	wBaked, _ := fuselageStationWorldPoints(fusBaked, 0)
	if math.Abs(wParam[0].X-wBaked[0].X) > 1e-5 || math.Abs(wParam[0].Y-wBaked[0].Y) > 1e-5 || math.Abs(wParam[0].Z-wBaked[0].Z) > 1e-5 {
		t.Fatalf("station overlay mismatch between parametric and baked contour: param=%+v baked=%+v", wParam[0], wBaked[0])
	}
}
