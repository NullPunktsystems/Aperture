package scene

import (
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

func TestAppendFuselageHonorsOriginCADAndChine(t *testing.T) {
	canopy := model.FuselageSpec{
		ID:        "canopy",
		Name:      "canopy",
		OriginCAD: math3d.Vec3{X: 2.8, Y: 0.0, Z: 0.65},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 0.2, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 1.5, CenterZ: 0.2, Width: 1.0, Height: 0.6, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 3.0, CenterZ: 0.0, Width: 0.2, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
		},
	}
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{canopy}},
	}
	mb := BuildAircraftPreviewMesh(m)
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty canopy mesh")
	}
	// Canopy must render at OriginCAD.X = 2.8..5.8, NOT at X = 0.
	if math.Abs(mb.BBox.Min.X-2.8) > 1e-4 || math.Abs(mb.BBox.Max.X-5.8) > 1e-4 {
		t.Fatalf("canopy X bounds = [%.4f, %.4f], want [2.8, 5.8]", mb.BBox.Min.X, mb.BBox.Max.X)
	}
	// Peak Z at station 1.5: OriginCAD.Z (0.65) + CenterZ (0.2) + Height/2 (0.3) = 1.15.
	if math.Abs(mb.BBox.Max.Z-1.15) > 1e-4 {
		t.Fatalf("canopy Max.Z = %.4f, want 1.15", mb.BBox.Max.Z)
	}
	// Chine cross-section at mid station (Width=1.0, Height=0.6) must be pinched relative to an ellipse
	// at intermediate angles (theta=pi/4: chine z = b*0.5 = 0.15 vs ellipse b*0.707 = 0.212).
	ellipseCanopy := canopy
	ellipseCanopy.Sections = append([]model.FuselageSection(nil), canopy.Sections...)
	for i := range ellipseCanopy.Sections {
		ellipseCanopy.Sections[i].Shape = "ellipse"
	}
	mbEll := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{ellipseCanopy}},
	})
	var sumChineZDev, sumEllZDev float64
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		if math.Abs(float64(mb.Positions[i])-(2.8+1.5)) < 1e-3 {
			sumChineZDev += math.Abs(float64(mb.Positions[i+2]) - 0.85)
		}
	}
	for i := 0; i+2 < len(mbEll.Positions); i += 3 {
		if math.Abs(float64(mbEll.Positions[i])-(2.8+1.5)) < 1e-3 {
			sumEllZDev += math.Abs(float64(mbEll.Positions[i+2]) - 0.85)
		}
	}
	if !(sumChineZDev < sumEllZDev*0.92) {
		t.Fatalf("expected chine cross-section to be sharper/pinched vs ellipse: chine=%.4f ellipse=%.4f", sumChineZDev, sumEllZDev)
	}
}

func TestAppendWing89DegDihedralNoBlowupAndMirroredOriginY(t *testing.T) {
	deg2Rad := math.Pi / 180.0
	vtail := model.WingSpec{
		ID:        "vtail",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.0, Y: 0.75, Z: 0.40},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.5, SweepRad: 35 * deg2Rad, Dihedral: 89 * deg2Rad, SweepFrac: 0.0},
			{SpanY: 2.4, Chord: 1.0, SweepRad: 35 * deg2Rad, Dihedral: 89 * deg2Rad, SweepFrac: 0.0},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}},
	})
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty vtail mesh")
	}
	// With panel-length sin(89 deg), Z span must be ~2.4 m (Max.Z ~ 2.8 m), NEVER 137 m!
	if mb.BBox.Max.Z > 3.2 || mb.BBox.Max.Z < 2.6 {
		t.Fatalf("89-deg vtail Max.Z = %.4f, want ~2.80 (must not blow up via tan(dihedral))", mb.BBox.Max.Z)
	}
	// Symmetric twin tails must sit at Y = ±0.75 m (mirrored), NOT collide at Y = 0!
	if mb.BBox.Min.Y > -0.70 || mb.BBox.Max.Y < 0.70 {
		t.Fatalf("mirrored vtail Y bounds = [%.4f, %.4f], want symmetric around ±0.75", mb.BBox.Min.Y, mb.BBox.Max.Y)
	}
	// No vertex should land near the centerline Y = 0 (minimum |Y| should be > 0.55 m even with half-thickness ~0.125 m).
	minAbsY := math.Inf(1)
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		ay := math.Abs(float64(mb.Positions[i+1]))
		if ay < minAbsY {
			minAbsY = ay
		}
	}
	if minAbsY < 0.55 {
		t.Fatalf("mirrored twin tail collided near centerline: min |Y| = %.4f, want >= 0.55", minAbsY)
	}
	// Verify thickness normal rotated into Y: at root (Z ~ 0.40), right fin has non-zero Y thickness.
	var minRightY, maxRightY = math.Inf(1), math.Inf(-1)
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		y := float64(mb.Positions[i+1])
		z := float64(mb.Positions[i+2])
		if y > 0 && math.Abs(z-0.40) < 0.15 {
			if y < minRightY {
				minRightY = y
			}
			if y > maxRightY {
				maxRightY = y
			}
		}
	}
	if maxRightY-minRightY < 0.15 {
		t.Fatalf("expected 89-deg fin thickness rotated along Y, got dY=%.4f", maxRightY-minRightY)
	}
}

func TestAppendFuselageOutwardNormals(t *testing.T) {
	t.Parallel()
	fus := model.FuselageSpec{
		ID:   "fuselage",
		Name: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 2.0, Height: 2.0, Shape: "ellipse", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 4.0, CenterZ: 0.0, Width: 2.0, Height: 2.0, Shape: "ellipse", ExpTop: 2.0, ExpBot: 2.0},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty fuselage mesh")
	}
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0 := mb.Indices[tri*3]
		i1 := mb.Indices[tri*3+1]
		i2 := mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}

		n := p1.Sub(p0).Cross(p2.Sub(p0))
		centroid := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		// Cylinder centered on Y=0, Z=0: radial outward direction is (0, centroid.Y, centroid.Z).
		radial := math3d.Vec3{X: 0, Y: centroid.Y, Z: centroid.Z}
		if n.Dot(radial) <= 0 {
			t.Fatalf("triangle %d has inward normal %+v at centroid %+v (dot=%.4f)", tri, n, centroid, n.Dot(radial))
		}
	}
}
