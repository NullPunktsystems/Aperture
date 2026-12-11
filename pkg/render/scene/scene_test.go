package scene

import (
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/hardware"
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
		// Nose cap at X=0 faces -X; aft cap at X=4 faces +X; side skin faces radially outward.
		if math.Abs(p0.X) < 1e-4 && math.Abs(p1.X) < 1e-4 && math.Abs(p2.X) < 1e-4 {
			if n.X >= 0 {
				t.Fatalf("nose cap triangle %d has inward normal %+v", tri, n)
			}
			continue
		}
		if math.Abs(p0.X-4.0) < 1e-4 && math.Abs(p1.X-4.0) < 1e-4 && math.Abs(p2.X-4.0) < 1e-4 {
			if n.X <= 0 {
				t.Fatalf("aft cap triangle %d has inward normal %+v", tri, n)
			}
			continue
		}
		radial := math3d.Vec3{X: 0, Y: centroid.Y, Z: centroid.Z}
		if n.Dot(radial) <= 0 {
			t.Fatalf("triangle %d has inward normal %+v at centroid %+v (dot=%.4f)", tri, n, centroid, n.Dot(radial))
		}
	}
}

func TestFreeformContour32PtAndOpenHalfShellLoft(t *testing.T) {
	t.Parallel()

	// 32-point custom asymmetric ContourYZ (wider on +Y than -Y)
	contour := make([][2]float64, 32)
	for k := 0; k < 32; k++ {
		th := 2.0 * math.Pi * float64(k) / 32.0
		y := 0.8 * math.Cos(th)
		if y > 0 {
			y *= 1.4
		}
		z := 0.5 * math.Sin(th)
		contour[k] = [2]float64{y, z}
	}

	fus := model.FuselageSpec{
		ID:   "custom_body",
		Name: "Custom Body",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 1.0, ContourYZ: contour},
			{StationX: 4.0, Width: 1.0, Height: 1.0, ContourYZ: contour},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty mesh for 32-pt ContourYZ")
	}
	if math.Abs(mb.BBox.Max.Y-1.12) > 0.05 || math.Abs(mb.BBox.Min.Y-(-0.8)) > 0.05 {
		t.Fatalf("ContourYZ Y bounds = [%.3f, %.3f], want ~[-0.80, 1.12]", mb.BBox.Min.Y, mb.BBox.Max.Y)
	}

	// Open half-shell mode (bottom tub 180..360 deg with 0.04m wall thickness)
	openFus := model.FuselageSpec{
		ID:              "open_tub",
		Name:            "Open Tub",
		OpenLoop:        true,
		OpenArcStartDeg: 180,
		OpenArcEndDeg:   360,
		ShellThicknessM: 0.04,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.2, Height: 0.8, Shape: "ellipse"},
			{StationX: 3.0, Width: 1.4, Height: 0.9, Shape: "ellipse"},
		},
	}
	mbOpen := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{openFus}},
	})
	if mbOpen.TriangleCount() < 100 {
		t.Fatalf("expected double-sided open half-shell triangles >= 100, got %d", mbOpen.TriangleCount())
	}
	if mbOpen.BBox.Max.Z > 0.02 {
		t.Fatalf("bottom half-shell (180..360 deg) should not extend above Z=0, got Max.Z=%.4f", mbOpen.BBox.Max.Z)
	}

	loops := BuildAllFuselageStationLoops(openFus, 16)
	if len(loops) != 2 || len(loops[0]) != 17 {
		t.Fatalf("BuildAllFuselageStationLoops = %d loops (len0=%d), want 2 loops of 17 pts", len(loops), len(loops[0]))
	}
}

func TestAppendWingSweepZeroPreservedOffsetCADAnd90DegClamp(t *testing.T) {
	t.Parallel()

	// 1. SweepFrac == 0.0 must be preserved (LE sweep = 0 means X_LE stays constant across span,
	// NOT shifted aft by 0.25*(c0 - c1)).
	wLE := model.WingSpec{
		ID:        "le_zero",
		Role:      "main_wing",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.0, SweepRad: 0.0, SweepFrac: 0.0},
			{SpanY: 5.0, Chord: 1.0, SweepRad: 0.0, SweepFrac: 0.0, OffsetCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.5}},
		},
	}
	mbLE := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wLE}},
	})
	if math.Abs(mbLE.BBox.Min.X-2.0) > 1e-4 {
		t.Fatalf("SweepFrac=0 LE Min.X = %.4f, want 2.0", mbLE.BBox.Min.X)
	}
	// Tip X at Y=5.0 should start at X=2.0 (not 2.75 from the old 0.25 override) and have OffsetCAD.Z=0.5.
	tipMinX := math.Inf(1)
	for i := 0; i+2 < len(mbLE.Positions); i += 3 {
		if mbLE.Positions[i+1] > 4.9 {
			if float64(mbLE.Positions[i]) < tipMinX {
				tipMinX = float64(mbLE.Positions[i])
			}
		}
	}
	if math.Abs(tipMinX-2.0) > 1e-3 {
		t.Fatalf("SweepFrac=0 tip LE X = %.4f, want 2.000 (must not coerce SweepFrac=0 to 0.25)", tipMinX)
	}
	if mbLE.BBox.Max.Z < 0.49 {
		t.Fatalf("expected OffsetCAD.Z=0.5 to raise tip, got Max.Z=%.4f", mbLE.BBox.Max.Z)
	}

	// 2. SweepRad = 90 deg must be safely clamped to <= 88 deg (no Inf/NaN blowup).
	w90 := model.WingSpec{
		ID:   "sweep90",
		Role: "main_wing",
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0, SweepRad: math.Pi * 0.5},
			{SpanY: 3.0, Chord: 1.0, SweepRad: math.Pi * 0.5},
		},
	}
	mb90 := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{w90}},
	})
	for i, v := range mb90.Positions {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) || math.Abs(float64(v)) > 1e4 {
			t.Fatalf("90-deg sweep blew up at pos[%d] = %v", i, v)
		}
	}
}

func assertFiniteMeshAndNormals(t *testing.T, mb *MeshBuffer, label string) {
	t.Helper()
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatalf("%s: expected non-empty mesh", label)
	}
	for i, v := range mb.Positions {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("%s: non-finite position[%d] = %v", label, i, v)
		}
	}
	for i, v := range mb.Normals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("%s: non-finite normal[%d] = %v", label, i, v)
		}
	}
	if len(mb.SmoothNormals) != mb.TriangleCount()*3 {
		t.Fatalf("%s: SmoothNormals len = %d, want %d", label, len(mb.SmoothNormals), mb.TriangleCount()*3)
	}
	for i, n := range mb.SmoothNormals {
		nx, ny, nz := float64(n[0]), float64(n[1]), float64(n[2])
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if math.IsNaN(l) || math.IsInf(l, 0) || math.Abs(l-1.0) > 1e-3 {
			t.Fatalf("%s: invalid SmoothNormals[%d] = %v (len=%.5f)", label, i, n, l)
		}
	}
}

func TestSeamlessMixedCockpitCoamingWithCanopy(t *testing.T) {
	t.Parallel()

	fus := model.FuselageSpec{
		ID:              "fighter_fus",
		Name:            "Fighter Fuselage",
		Role:            "fuselage",
		ShellThicknessM: 0.04,
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 0.12, Height: 0.12, Shape: "ellipse"},
			{StationX: 2.0, CenterZ: 0.0, Width: 1.20, Height: 0.96, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 2.2, CenterZ: 0.0, Width: 1.24, Height: 1.00, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 4.8, CenterZ: 0.0, Width: 1.32, Height: 1.06, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 5.0, CenterZ: 0.0, Width: 1.34, Height: 1.08, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 11.0, CenterZ: 0.0, Width: 0.90, Height: 0.85, Shape: "ellipse"},
		},
	}
	canopy := model.FuselageSpec{
		ID:        "canopy",
		Name:      "Bubble Canopy",
		Role:      "canopy",
		OriginCAD: math3d.Vec3{X: 2.2, Y: 0.0, Z: 0.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 1.24, Height: 0.40, Shape: "ellipse"},
			{StationX: 1.3, CenterZ: 0.0, Width: 1.28, Height: 0.90, Shape: "ellipse"},
			{StationX: 2.6, CenterZ: 0.0, Width: 1.32, Height: 0.40, Shape: "ellipse"},
		},
	}

	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus, canopy}},
	})
	assertFiniteMeshAndNormals(t, mb, "mixed_cockpit_with_canopy")

	// Inspect fuselage component (compID == 1) specifically.
	var fwdCollarTris, aftCollarTris, flangeTris int
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		if mb.ComponentID[tri] != 1 {
			continue
		}
		i0, i1, i2 := mb.Indices[tri*3], mb.Indices[tri*3+1], mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}
		n := p1.Sub(p0).Cross(p2.Sub(p0))
		if n.Norm() <= 1e-12 {
			continue
		}
		nUnit := n.Normalized()
		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)

		// 1. No vertical flat bulkhead slab sticking up above the coaming rim (Z > 0.02) at X=2.2 or X=4.8.
		if math.Abs(p0.X-2.2) < 1e-3 && math.Abs(p1.X-2.2) < 1e-3 && math.Abs(p2.X-2.2) < 1e-3 && c.Z > 0.02 {
			t.Fatalf("vertical bulkhead slab protrudes above coaming rim at X=2.2: centroid=%+v", c)
		}
		if math.Abs(p0.X-4.8) < 1e-3 && math.Abs(p1.X-4.8) < 1e-3 && math.Abs(p2.X-4.8) < 1e-3 && c.Z > 0.02 {
			t.Fatalf("vertical bulkhead slab protrudes above coaming rim at X=4.8: centroid=%+v", c)
		}

		// 2. Interior of open cockpit (beyond the 12cm sloped coaming collars) must stay at or below the sill (Z <= 0.005).
		if c.X > 2.34 && c.X < 4.66 && c.Z > 0.005 {
			t.Fatalf("fuselage geometry protrudes above cockpit sill at centroid=%+v", c)
		}

		// 3. Forward sloped coaming collar (2.2 < X < 2.33, Z > 0.02) must face aft (+X) and upward (+Z).
		if c.X > 2.201 && c.X < 2.33 && c.Z > 0.02 {
			if nUnit.X <= 0 || nUnit.Z <= 0 {
				t.Fatalf("forward coaming collar tri %d has inward/inverted normal %+v at %+v", tri, nUnit, c)
			}
			fwdCollarTris++
		}
		// 4. Aft sloped coaming collar (4.67 < X < 4.799, Z > 0.02) must face forward (-X) and upward (+Z).
		if c.X > 4.67 && c.X < 4.799 && c.Z > 0.02 {
			if nUnit.X >= 0 || nUnit.Z <= 0 {
				t.Fatalf("aft coaming collar tri %d has inward/inverted normal %+v at %+v", tri, nUnit, c)
			}
			aftCollarTris++
		}
		// 5. Longitudinal coaming trim flanges sit just below sill Z in [-0.02, 0.0] along the inner sills.
		if c.X > 2.4 && c.X < 4.6 && c.Z < -0.001 && c.Z > -0.02 && math.Abs(c.Y) > 0.50 {
			flangeTris++
		}
	}

	if fwdCollarTris < fuselageOpenSegs*2 {
		t.Fatalf("expected sealed forward sloped coaming collar tris >= %d, got %d", fuselageOpenSegs*2, fwdCollarTris)
	}
	if aftCollarTris < fuselageOpenSegs*2 {
		t.Fatalf("expected sealed aft sloped coaming collar tris >= %d, got %d", fuselageOpenSegs*2, aftCollarTris)
	}
	if flangeTris == 0 {
		t.Fatalf("expected longitudinal coaming trim flange triangles along cockpit sills, got 0")
	}
}

func TestContourYZArcLengthBlendedBodyLofting(t *testing.T) {
	t.Parallel()

	// Build a 24-point twin-dorsal-hump ContourYZ (valley at Y=0, humps at Y=±0.45)
	// intentionally in CW order and starting at the bottom belly to verify deterministic
	// CCW normalization and top-dead-center seam alignment.
	const nTwin = 24
	twinCW := make([][2]float64, nTwin)
	for k := 0; k < nTwin; k++ {
		// Start at bottom (-pi/2) and walk CW (-theta)
		th := -math.Pi*0.5 - 2.0*math.Pi*float64(k)/float64(nTwin)
		y := 0.95 * math.Cos(th)
		z := 0.55 * math.Sin(th)
		if z > 0 {
			// Twin dorsal engine humps peaking at |Y| ~ 0.45 with a centerline valley at Y=0
			hump := 0.22 * math.Exp(-math.Pow((math.Abs(y)-0.45)/0.22, 2))
			z += hump
		}
		twinCW[k] = [2]float64{y, z}
	}

	// Verify normalized closed contour starts at deterministic TDC (Y ≈ 0, Z > 0).
	yTDC, zTDC := sampleContourYZ(twinCW, 0.0, true)
	if math.Abs(yTDC) > 1e-6 || zTDC <= 0.4 {
		t.Fatalf("sampleContourYZ(u=0) = (%.5f, %.5f), want TDC (Y≈0, Z>0.4)", yTDC, zTDC)
	}
	// Verify EvaluateFuselageSectionPoint(theta = pi/2) hits the exact same TDC seam.
	yEval, zEval := EvaluateFuselageSectionPoint(model.FuselageSection{ContourYZ: twinCW}, math.Pi*0.5)
	if math.Abs(yEval-yTDC) > 1e-6 || math.Abs(zEval-zTDC) > 1e-6 {
		t.Fatalf("EvaluateFuselageSectionPoint(pi/2) = (%.5f, %.5f), want TDC (%.5f, %.5f)", yEval, zEval, yTDC, zTDC)
	}

	// Loft point -> superellipse -> twin-hump CW ContourYZ -> 16-pt oval CCW ContourYZ.
	aftCCW := make([][2]float64, 16)
	for k := 0; k < 16; k++ {
		th := 2.0 * math.Pi * float64(k) / 16.0
		aftCCW[k] = [2]float64{0.75 * math.Cos(th), 0.45 * math.Sin(th)}
	}
	fus := model.FuselageSpec{
		ID:   "blended_body",
		Name: "Blended Body",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.0, Height: 0.0, Shape: "point"},
			{StationX: 2.5, Width: 1.4, Height: 0.9, Shape: "superellipse", ExpTop: 2.4, ExpBot: 2.0},
			{StationX: 6.0, Width: 1.9, Height: 1.3, ContourYZ: twinCW},
			{StationX: 10.0, Width: 1.5, Height: 0.9, ContourYZ: aftCCW},
		},
	}

	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	assertFiniteMeshAndNormals(t, mb, "blended_body_contour_yz")

	// Verify zero twisted quads / zero degenerate normals on side loft faces.
	var sideTris int
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0, i1, i2 := mb.Indices[tri*3], mb.Indices[tri*3+1], mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}
		n := p1.Sub(p0).Cross(p2.Sub(p0))
		if n.Norm() <= 1e-12 {
			t.Fatalf("degenerate zero-area triangle %d in blended-body loft", tri)
		}
		// Skip flat aft end-cap at X = 10.0
		if math.Abs(p0.X-10.0) < 1e-4 && math.Abs(p1.X-10.0) < 1e-4 && math.Abs(p2.X-10.0) < 1e-4 {
			continue
		}
		// Skip nose cap at X = 0.0
		if math.Abs(p0.X) < 1e-4 && math.Abs(p1.X) < 1e-4 && math.Abs(p2.X) < 1e-4 {
			continue
		}
		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		// Radial check in YZ plane (note: in the slight twin-hump valley the normal still points +Z outward)
		radial := math3d.Vec3{X: 0, Y: c.Y, Z: c.Z}
		if radial.Norm() > 0.05 && n.Dot(radial) <= 0 {
			t.Fatalf("twisted/inward side triangle %d at centroid=%+v: normal=%+v dot radial=%.5f", tri, c, n.Normalized(), n.Dot(radial))
		}
		sideTris++
	}
	if sideTris < fuselageClosedSegs*10 {
		t.Fatalf("expected rich blended-body loft side triangles, got %d", sideTris)
	}
}

func TestOpenNoseAndOpenAftAerodynamicShroudLipsWatertight(t *testing.T) {
	t.Parallel()

	fus := model.FuselageSpec{
		ID:              "jet_nacelle",
		Name:            "Jet Nacelle",
		OpenNose:        true,
		OpenAft:         true,
		ShellThicknessM: 0.04,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
			{StationX: 2.0, Width: 1.2, Height: 1.2, Shape: "ellipse"},
			{StationX: 4.0, Width: 0.9, Height: 0.9, Shape: "ellipse"},
		},
	}

	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	assertFiniteMeshAndNormals(t, mb, "open_nose_aft_lips")

	// Aerodynamic lips should extend slightly beyond nominal [0.0, 4.0] stations.
	if !(mb.BBox.Min.X < -0.005) {
		t.Fatalf("expected rounded OpenNose intake cowl lip to protrude forward (Min.X < -0.005), got %.5f", mb.BBox.Min.X)
	}
	if !(mb.BBox.Max.X > 4.005) {
		t.Fatalf("expected beveled OpenAft nozzle lip to protrude aft (Max.X > 4.005), got %.5f", mb.BBox.Max.X)
	}

	// Verify watertight directed edge pairing along both lip rims (every edge on the outer->lip->throat
	// transition outside the deep interior tunnel termination must have an opposite twin edge).
	type vKey struct{ x, y, z int64 }
	type dirEdge struct{ a, b vKey }
	quant := func(idx uint32) vKey {
		return vKey{
			x: int64(math.Round(float64(mb.Positions[idx*3]) * 1e4)),
			y: int64(math.Round(float64(mb.Positions[idx*3+1]) * 1e4)),
			z: int64(math.Round(float64(mb.Positions[idx*3+2]) * 1e4)),
		}
	}
	edges := make(map[dirEdge]int, mb.TriangleCount()*3)
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		v0 := quant(mb.Indices[tri*3])
		v1 := quant(mb.Indices[tri*3+1])
		v2 := quant(mb.Indices[tri*3+2])
		edges[dirEdge{v0, v1}]++
		edges[dirEdge{v1, v2}]++
		edges[dirEdge{v2, v0}]++
	}

	var openLipEdges int
	for e, cnt := range edges {
		if edges[dirEdge{e.b, e.a}] == cnt {
			continue
		}
		// Only the deep interior tunnel end rings (X ≈ 0.30 for nose tunnel, X ≈ 3.65 for aft tunnel)
		// are intentionally open boundaries; the lip rims (X <= 0.15 or X >= 3.85) must have ZERO cracks.
		xA := float64(e.a.x) / 1e4
		xB := float64(e.b.x) / 1e4
		if xA < 0.15 || xB < 0.15 || xA > 3.85 || xB > 3.85 {
			openLipEdges++
		}
	}
	if openLipEdges != 0 {
		t.Fatalf("expected watertight aerodynamic intake/exhaust lip rims (0 open edges), got %d open edges", openLipEdges)
	}
}

func TestSymmetricVTailOutwardNormalsPortAndStarboard(t *testing.T) {
	t.Parallel()

	const deg2Rad = math.Pi / 180.0
	const dihRad = 56.0 * deg2Rad
	vtail := model.WingSpec{
		ID:        "vtail",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.55, Y: 1.14, Z: 0.44},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.65, SweepRad: 38 * deg2Rad, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.042}},
			{SpanY: 2.2, Chord: 1.22, SweepRad: 38 * deg2Rad, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.036}},
		},
	}

	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}},
	})
	assertFiniteMeshAndNormals(t, mb, "symmetric_vtail_56deg")

	sinD, cosD := math.Sincos(dihRad)
	var stbdChecked, portChecked int
	var stbdCtrl, portCtrl, stbdGroove, portGroove int

	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0, i1, i2 := mb.Indices[tri*3], mb.Indices[tri*3+1], mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}

		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		gn := p1.Sub(p0).Cross(p2.Sub(p0))
		if gn.Norm() <= 1e-12 {
			continue
		}
		gn = gn.Normalized()

		sign := 1.0
		if c.Y < 0 {
			sign = -1.0
		}
		// Airfoil midplane lies through root origin (Y0 = sign*1.14, Z0 = 0.44) with
		// upper/inboard unit normal Tu = (0, -sign*sinD, cosD).
		tu := math3d.Vec3{X: 0, Y: -sign * sinD, Z: cosD}
		rel := math3d.Vec3{X: 0, Y: c.Y - sign*vtail.OriginCAD.Y, Z: c.Z - vtail.OriginCAD.Z}
		signedOff := rel.Dot(tu)

		// Skip wingtip cap triangles (which face outboard along span, not +/-Tu) and ultra-thin LE/TE edges.
		if math.Abs(signedOff) < 0.008 {
			continue
		}
		wantOut := tu
		if signedOff < 0 {
			wantOut = tu.Scale(-1)
		}
		if dot := gn.Dot(wantOut); dot <= 0.1 {
			t.Fatalf("vtail tri %d (sign=%.0f) at %+v has inward normal %+v (dot outward=%.4f)", tri, sign, c, gn, dot)
		}
		sn := mb.SmoothNormals[tri*3]
		snVec := math3d.Vec3{X: float64(sn[0]), Y: float64(sn[1]), Z: float64(sn[2])}
		if dot := snVec.Dot(wantOut); dot <= 0.1 {
			t.Fatalf("vtail tri %d (sign=%.0f) has inward SmoothNormal %+v (dot outward=%.4f)", tri, sign, snVec, dot)
		}

		pid := mb.PanelID[tri]
		if sign > 0 {
			stbdChecked++
			if pid&PanelFlagControlSurface != 0 {
				stbdCtrl++
			}
			if pid&PanelFlagHingeGroove != 0 {
				stbdGroove++
			}
		} else {
			portChecked++
			if pid&PanelFlagControlSurface != 0 {
				portCtrl++
			}
			if pid&PanelFlagHingeGroove != 0 {
				portGroove++
			}
		}
	}

	if stbdChecked < 100 || portChecked < 100 {
		t.Fatalf("expected >=100 checked tris per side, got stbd=%d port=%d", stbdChecked, portChecked)
	}
	if stbdCtrl == 0 || portCtrl == 0 || stbdGroove == 0 || portGroove == 0 {
		t.Fatalf("expected symmetric V-tail ruddervator & hinge groove flags on both sides, got stbd=(ctrl=%d groove=%d) port=(ctrl=%d groove=%d)",
			stbdCtrl, stbdGroove, portCtrl, portGroove)
	}
}

func TestMainWingControlSurfaceFlagsAndFlapTrackFairings(t *testing.T) {
	t.Parallel()

	wing := model.WingSpec{
		ID:        "main_wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 5.0, SweepRad: -0.40},
			{SpanY: 7.0, Chord: 1.5, SweepRad: -0.40},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}},
	})
	assertFiniteMeshAndNormals(t, mb, "main_wing_control_surfaces")

	var ctrlTris, grooveTris int
	for _, pid := range mb.PanelID {
		if pid&PanelFlagControlSurface != 0 {
			ctrlTris++
		}
		if pid&PanelFlagHingeGroove != 0 {
			grooveTris++
		}
	}
	if ctrlTris == 0 || grooveTris == 0 {
		t.Fatalf("expected main_wing control surface and hinge groove triangles, got ctrl=%d groove=%d", ctrlTris, grooveTris)
	}
}

func TestExhaustTailpipeShroudHollow16PetalNozzle(t *testing.T) {
	t.Parallel()

	item := hardware.HardwareItem{
		ID:        "nozzle_stbd",
		CatalogID: "exhaust_tailpipe_shroud",
		LengthM:   1.40,
		WidthM:    0.90,
		HeightM:   0.90,
	}
	center := math3d.Vec3{X: 15.0, Y: 0.55, Z: 0.0}
	mb := BuildHardwareMesh(item, center, 1001)
	assertFiniteMeshAndNormals(t, mb, "exhaust_tailpipe_shroud_16petal")

	// 16 primary + 16 secondary C-D petals, titanium collar, sync ring, 16 actuators,
	// corrugated liner, 2 V-gutter rings, 6 spraybars, and turbine cone => rich mesh.
	if mb.TriangleCount() < 900 {
		t.Fatalf("expected multi-petal 16-feather exhaust nozzle >= 900 tris, got %d", mb.TriangleCount())
	}

	xMin := center.X - 0.5*item.LengthM
	xMax := center.X + 0.5*item.LengthM
	if math.Abs(mb.BBox.Max.X-xMax) > 0.03 {
		t.Fatalf("nozzle BBox.Max.X = %.4f, want ~%.4f", mb.BBox.Max.X, xMax)
	}

	var blockingExitTris, turbineConeTris int
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		i0, i1, i2 := mb.Indices[tri*3], mb.Indices[tri*3+1], mb.Indices[tri*3+2]
		p0 := math3d.Vec3{X: float64(mb.Positions[i0*3]), Y: float64(mb.Positions[i0*3+1]), Z: float64(mb.Positions[i0*3+2])}
		p1 := math3d.Vec3{X: float64(mb.Positions[i1*3]), Y: float64(mb.Positions[i1*3+1]), Z: float64(mb.Positions[i1*3+2])}
		p2 := math3d.Vec3{X: float64(mb.Positions[i2*3]), Y: float64(mb.Positions[i2*3+1]), Z: float64(mb.Positions[i2*3+2])}
		c := p0.Add(p1).Add(p2).Scale(1.0 / 3.0)
		rad := math.Hypot(c.Y-center.Y, c.Z-center.Z)

		// Open hollow aft exit: ZERO blocking centerline disc triangles near xMax.
		if c.X > xMax-0.12*item.LengthM && rad < 0.28*item.WidthM {
			blockingExitTris++
		}
		// Recessed central turbine exhaust centerbody cone deep inside the bore.
		if c.X >= xMin+0.04*item.LengthM && c.X <= xMin+0.60*item.LengthM && rad < 0.14*item.WidthM {
			turbineConeTris++
		}
	}
	if blockingExitTris != 0 {
		t.Fatalf("expected completely hollow open aft exhaust exit (0 blocking centerline tris near xMax), got %d", blockingExitTris)
	}
	if turbineConeTris < 16 {
		t.Fatalf("expected recessed central turbine exhaust cone tris >= 16, got %d", turbineConeTris)
	}
}

func TestWingPhysical3DRecessedHingeCoveAndActuatorPods(t *testing.T) {
	t.Parallel()

	// 1. Main wing: verify physical 3D recessed hinge groove depth & upper/lower actuator pods.
	wing := model.WingSpec{
		ID:        "main_wing",
		Role:      "main_wing",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.0, SweepRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			{SpanY: 5.0, Chord: 4.0, SweepRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}},
	})
	assertFiniteMeshAndNormals(t, mb, "main_wing_3d_recessed_hinge")

	// Measure max Z on upper skin at mid-flap span (Y ≈ 1.75m, s = 0.35):
	// flush lip at u = 0.708 (X = 10.832) vs recessed cove trough at u = 0.717 (X = 10.868).
	var maxZLip, maxZTrough = math.Inf(-1), math.Inf(-1)
	var upperPodZ, lowerPodZ = math.Inf(-1), math.Inf(1)
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		x := float64(mb.Positions[i])
		y := float64(mb.Positions[i+1])
		z := float64(mb.Positions[i+2])
		// Mid-flap span station s = 0.25 (Y = 1.25m, away from pods at s = 0.22, 0.36, 0.50)
		if math.Abs(y-1.25) < 0.08 && z > 0 {
			if math.Abs(x-(8.0+0.708*4.0)) < 0.008 && z > maxZLip {
				maxZLip = z
			}
			if math.Abs(x-(8.0+0.717*4.0)) < 0.008 && z > maxZTrough {
				maxZTrough = z
			}
		}
		// Actuator pods at s = 0.22 (Y = 1.10) across u in [0.64, 0.80]
		if math.Abs(y-1.10) < 0.05 && x >= 8.0+0.64*4.0 && x <= 8.0+0.80*4.0 {
			if z > upperPodZ {
				upperPodZ = z
			}
			if z < lowerPodZ {
				lowerPodZ = z
			}
		}
	}
	recessDepth := maxZLip - maxZTrough
	if !(recessDepth >= 0.008) {
		t.Fatalf("expected physical 3D recessed hinge cove >= 8mm on main_wing, got %.4fm (lip=%.4f trough=%.4f)", recessDepth, maxZLip, maxZTrough)
	}
	if !(upperPodZ > maxZLip+0.008) {
		t.Fatalf("expected upper hinge actuator blister protruding above wing skin (upperPodZ=%.4f vs lip=%.4f)", upperPodZ, maxZLip)
	}
	if !(lowerPodZ < -maxZLip-0.015) {
		t.Fatalf("expected underwing flap-track canoe protruding below wing skin (lowerPodZ=%.4f vs -lip=%.4f)", lowerPodZ, -maxZLip)
	}

	// 2. V-tail (56 deg): verify physical 3D recessed ruddervator cove & actuator fairings on both fins.
	const deg2Rad = math.Pi / 180.0
	const dihRad = 56.0 * deg2Rad
	vtail := model.WingSpec{
		ID:        "vtail",
		Role:      "vtail",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 13.0, Y: 1.0, Z: 0.4},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 3.0, SweepRad: 0.0, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
			{SpanY: 2.0, Chord: 3.0, SweepRad: 0.0, Dihedral: dihRad, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.06}},
		},
	}
	mbVT := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{vtail}},
	})
	assertFiniteMeshAndNormals(t, mbVT, "vtail_3d_recessed_hinge_and_pods")

	sinD, cosD := math.Sincos(dihRad)
	tuStbd := math3d.Vec3{X: 0, Y: -sinD, Z: cosD}
	var vtLipOff, vtTroughOff = math.Inf(-1), math.Inf(-1)
	var vtOutPodMin = math.Inf(1)
	for i := 0; i+2 < len(mbVT.Positions); i += 3 {
		x := float64(mbVT.Positions[i])
		y := float64(mbVT.Positions[i+1])
		z := float64(mbVT.Positions[i+2])
		if y <= 0 {
			continue
		}
		rel := math3d.Vec3{X: 0, Y: y - 1.0, Z: z - 0.4}
		sSpan := rel.Y*cosD + rel.Z*sinD
		off := rel.Dot(tuStbd)
		// Check cove recess at mid-span s = 0.50 (sSpan = 1.0m, away from pods at s = 0.34, 0.66)
		if math.Abs(sSpan-1.0) < 0.08 && off > 0 {
			if math.Abs(x-(13.0+0.708*3.0)) < 0.008 && off > vtLipOff {
				vtLipOff = off
			}
			if math.Abs(x-(13.0+0.717*3.0)) < 0.008 && off > vtTroughOff {
				vtTroughOff = off
			}
		}
		// Check outboard ruddervator actuator fairing at s = 0.34 (sSpan = 0.68m)
		if math.Abs(sSpan-0.68) < 0.05 && x >= 13.0+0.64*3.0 && x <= 13.0+0.80*3.0 {
			if off < vtOutPodMin {
				vtOutPodMin = off
			}
		}
	}
	if !(vtLipOff-vtTroughOff >= 0.006) {
		t.Fatalf("expected physical 3D recessed ruddervator cove >= 6mm on vtail, got %.4fm (lip=%.4f trough=%.4f)", vtLipOff-vtTroughOff, vtLipOff, vtTroughOff)
	}
	if !(vtOutPodMin < -vtLipOff-0.008) {
		t.Fatalf("expected outboard ruddervator actuator fairing protruding on vtail (vtOutPodMin=%.4f vs -lip=%.4f)", vtOutPodMin, -vtLipOff)
	}
}

func TestBuildAircraftPreviewMeshRotationDeg(t *testing.T) {
	t.Parallel()

	// 1. Fuselage rotated 90 deg around Z (Yaw) must swap X and Y extents about its pivot.
	fus := model.FuselageSpec{
		ID:          "rot_fus",
		Name:        "rot_fus",
		OriginCAD:   math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		RotationDeg: math3d.Vec3{Z: 90.0},
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
			{StationX: 6.0, Width: 1.0, Height: 0.8, Shape: "ellipse"},
		},
	}
	mbFus := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{fus}},
	})
	assertFiniteMeshAndNormals(t, mbFus, "rotated_fuselage")
	fSize := mbFus.BBox.Size()
	if math.Abs(fSize.X-1.0) > 0.05 || math.Abs(fSize.Y-6.0) > 0.05 {
		t.Fatalf("90-deg yawed fuselage size = %+v, want ~(1.0, 6.0, 0.8)", fSize)
	}

	// 2. Symmetric wing rotated 90 deg in Roll (X) must rotate starboard +Y upward to +Z
	// and mirrored port -Y upward to +Z as well (mirrored roll negates X).
	wing := model.WingSpec{
		ID:          "rot_wing",
		Role:        "main_wing",
		Symmetric:   true,
		OriginCAD:   math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
		RotationDeg: math3d.Vec3{X: 90.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0},
			{SpanY: 4.0, Chord: 1.0},
		},
	}
	mbWing := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Wings: []model.WingSpec{wing}},
	})
	assertFiniteMeshAndNormals(t, mbWing, "rotated_symmetric_wing")
	if mbWing.BBox.Max.Z < 3.8 {
		t.Fatalf("90-deg rolled symmetric wing Max.Z = %.3f, want ~4.0", mbWing.BBox.Max.Z)
	}
	if mbWing.BBox.Min.Z < -0.5 {
		t.Fatalf("mirrored symmetric wing should roll both halves upward (+Z), got Min.Z = %.3f", mbWing.BBox.Min.Z)
	}
}

func TestBuildHardwarePartsAll20EmbeddedBlenderAssetsAndRotation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		catID     string
		category  hardware.Category
		mount     hardware.MountType
		wantAsset string
		wantRoles []string
	}{
		{"ej200", hardware.CategoryEngine, hardware.MountInternal, "turbofan_afterburner", []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"}},
		{"f119_pw_100", hardware.CategoryEngine, hardware.MountInternal, "turbofan_stealth_2d", []string{"hw_engine_fan", "hw_engine_core", "hw_engine_nozzle", "hw_engine_flameholder"}},
		{"ge9x_105b", hardware.CategoryEngine, hardware.MountExternal, "turbofan_high_bpr", []string{"hw_engine_cowl", "hw_engine_fan", "hw_engine_core", "hw_engine_nozzle"}},
		{"exhaust_tailpipe_shroud", hardware.CategoryInletNozzle, hardware.MountInternal, "exhaust_nozzle_cd", []string{"hw_exhaust_shroud", "hw_engine_flameholder", "hw_engine_pipes"}},
		{"aces_ii_cockpit", hardware.CategoryCockpit, hardware.MountInternal, "aces_ii_cockpit", []string{"hw_cockpit_tub", "hw_cockpit_seat", "hw_cockpit_hud", "hw_cockpit_handle"}},
		{"aesa_apg77", hardware.CategoryAvionics, hardware.MountInternal, "aesa_radar", []string{"hw_radar_face", "hw_radar_feed", "hw_radar_gimbal"}},
		{"eots_aaq40", hardware.CategoryAvionics, hardware.MountExternal, "eots_turret", []string{"hw_eots_housing", "hw_eots_lens", "hw_eots_prism"}},
		{"nose_gear_fighter", hardware.CategoryGear, hardware.MountInternal, "landing_gear_nose", []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"}},
		{"main_gear_fighter", hardware.CategoryGear, hardware.MountInternal, "landing_gear_main", []string{"hw_gear_strut", "hw_gear_tire", "hw_gear_hub"}},
		{"aim120d_amraam", hardware.CategoryWeapons, hardware.MountExternal, "aim120_amraam", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"aim9x_sidewinder", hardware.CategoryWeapons, hardware.MountExternal, "aim9x_sidewinder", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"mbda_meteor", hardware.CategoryWeapons, hardware.MountExternal, "meteor_bvraam", []string{"hw_weapon_body", "hw_weapon_fins", "hw_weapon_nozzle"}},
		{"wingtip_lau128_rail", hardware.CategoryWeapons, hardware.MountExternal, "lau128_rail", []string{"hw_weapon_rail"}},
		{"gun_m61a2_vulcan", hardware.CategoryWeapons, hardware.MountInternal, "m61a2_vulcan", []string{"hw_gun_barrels", "hw_gun_breech", "hw_gun_drum"}},
		{"conformal_fuel_tank", hardware.CategoryFuel, hardware.MountExternal, "conformal_fuel_tank", []string{"hw_fuel_cell", "hw_fuel_pump"}},
		{"moog_eha_actuator", hardware.CategoryAvionics, hardware.MountInternal, "eha_actuator", []string{"hw_actuator_body", "hw_actuator_piston"}},
		{"avionics_ecs_rack", hardware.CategoryAvionics, hardware.MountInternal, "avionics_ecs_rack", []string{"hw_avionics_rack", "hw_avionics_fins"}},
		{"refueling_probe_retractable", hardware.CategoryFuel, hardware.MountExternal, "refueling_probe", []string{"hw_probe_boom", "hw_probe_drogue"}},
		{"arresting_tailhook", hardware.CategoryGear, hardware.MountExternal, "tailhook_assembly", []string{"hw_tailhook_beam", "hw_tailhook_shoe"}},
		{"dorsal_speedbrake", hardware.CategoryGear, hardware.MountExternal, "dorsal_speedbrake", []string{"hw_speedbrake_panel", "hw_speedbrake_strut"}},
	}

	seenAssets := make(map[string]bool, len(cases))
	for _, tc := range cases {
		seenAssets[tc.wantAsset] = true
		layout := &hardware.HardwareLayout{
			Items: []hardware.HardwareItem{{
				ID:          "item_" + tc.catID,
				CatalogID:   tc.catID,
				Category:    tc.category,
				Mount:       tc.mount,
				PositionCAD: math3d.Vec3{X: 6.0, Y: 0.0, Z: 0.0},
				RotationDeg: math3d.Vec3{Z: 90.0},
				LengthM:     3.0,
				WidthM:      0.8,
				HeightM:     0.6,
			}},
		}
		parts := BuildHardwareParts(layout, nil)
		roles := map[string]bool{}
		var unionBB math3d.BBox3 = math3d.EmptyBBox3()
		for _, p := range parts {
			if p.Role == "hw_exhaust_plume" {
				continue
			}
			roles[p.Role] = true
			if p.Color.A == 0 {
				t.Errorf("%s role %q missing authentic PBR color (Color.A == 0)", tc.catID, p.Role)
			}
			unionBB.Expand(p.Mesh.BBox.Min)
			unionBB.Expand(p.Mesh.BBox.Max)
		}
		for _, wr := range tc.wantRoles {
			if !roles[wr] {
				t.Errorf("%s (%s): missing expected Blender submesh role %q (got %v)", tc.catID, tc.wantAsset, wr, roles)
			}
		}
		// 90-deg Yaw rotation swaps LengthM (3.0 -> Y) and WidthM (0.8 -> X).
		sz := unionBB.Size()
		if math.Abs(sz.X-0.8) > 0.05 || math.Abs(sz.Y-3.0) > 0.05 {
			t.Errorf("%s rotated 90 deg yaw size = %+v, want ~(0.8, 3.0, 0.6)", tc.catID, sz)
		}
	}
	if len(seenAssets) != 20 {
		t.Fatalf("expected all 20 embedded Blender assets verified, got %d", len(seenAssets))
	}
}
