package scene

import (
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"testing"
)

func TestAppendFuselageHonorsOriginCADAndChine(t *testing.T) {
	pod := model.FuselageSpec{
		ID:        "pod",
		Name:      "pod",
		OriginCAD: math3d.Vec3{X: 2.8, Y: 0.0, Z: 0.65},
		Sections: []model.FuselageSection{
			{StationX: 0.0, CenterZ: 0.0, Width: 0.2, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 1.5, CenterZ: 0.2, Width: 1.0, Height: 0.6, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
			{StationX: 3.0, CenterZ: 0.0, Width: 0.2, Height: 0.1, Shape: "chine", ExpTop: 2.0, ExpBot: 2.0},
		},
	}
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{pod}},
	}
	mb := BuildAircraftPreviewMesh(m)
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty fuselage mesh")
	}
	// Pod must render at OriginCAD.X = 2.8..5.8, NOT at X = 0.
	if math.Abs(mb.BBox.Min.X-2.8) > 1e-4 || math.Abs(mb.BBox.Max.X-5.8) > 1e-4 {
		t.Fatalf("pod X bounds = [%.4f, %.4f], want [2.8, 5.8]", mb.BBox.Min.X, mb.BBox.Max.X)
	}
	// Peak Z at station 1.5: OriginCAD.Z (0.65) + CenterZ (0.2) + Height/2 (0.3) = 1.15.
	if math.Abs(mb.BBox.Max.Z-1.15) > 1e-4 {
		t.Fatalf("pod Max.Z = %.4f, want 1.15", mb.BBox.Max.Z)
	}
	// Chine cross-section at mid station (Width=1.0, Height=0.6) must be pinched relative to an ellipse
	// at intermediate angles (theta=pi/4: chine z = b*0.5 = 0.15 vs ellipse b*0.707 = 0.212).
	ellipsePod := pod
	ellipsePod.Sections = append([]model.FuselageSection(nil), pod.Sections...)
	for i := range ellipsePod.Sections {
		ellipsePod.Sections[i].Shape = "ellipse"
	}
	mbEll := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{ellipsePod}},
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
	mb := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{vtail},
			Controls: []model.ControlSurfaceSpec{
				{ID: "ruddervator", ParentID: "vtail", Type: "ruddervator", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
			},
		},
	}, ControlDeflections{})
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

	// Inspect fuselage component (compID == 1) specifically and confirm legacy canopy (compID == 2) emits 0 tris.
	var fwdCollarTris, aftCollarTris, flangeTris int
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		if mb.ComponentID[tri] == 2 {
			t.Fatalf("legacy canopy component emitted triangle %d, want 0 canopy triangles", tri)
		}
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

	// Crisp 90-degree machined rims sit flush at nominal [0.0, 4.0] stations (zero protruding chamfer).
	if math.Abs(mb.BBox.Min.X-0.0) > 1e-4 {
		t.Fatalf("expected flush machined OpenNose rim at Min.X=0.0, got %.5f", mb.BBox.Min.X)
	}
	if math.Abs(mb.BBox.Max.X-4.0) > 1e-4 {
		t.Fatalf("expected flush machined OpenAft rim at Max.X=4.0, got %.5f", mb.BBox.Max.X)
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

	mb := BuildAircraftPreviewMeshWithControls(&model.AircraftModel{
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{vtail},
			Controls: []model.ControlSurfaceSpec{
				{ID: "ruddervator", ParentID: "vtail", Type: "ruddervator", Slot: model.SlotRudder, EtaIn: 0.12, EtaOut: 0.90, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
			},
		},
	}, ControlDeflections{})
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

		pid := mb.PanelID[tri]
		if sign > 0 {
			if pid&PanelFlagControlSurface != 0 {
				stbdCtrl++
			}
			if pid&PanelFlagHingeGroove != 0 {
				stbdGroove++
			}
		} else {
			if pid&PanelFlagControlSurface != 0 {
				portCtrl++
			}
			if pid&PanelFlagHingeGroove != 0 {
				portGroove++
			}
		}

		// Fixed-wingbox airfoil skin triangles (excluding cove bulkheads, cutout ribs, hinge
		// brackets, and independently articulated control surfaces/fairings) must face strictly outward (+/-Tu).
		if pid&(PanelFlagControlSurface|PanelFlagHingeGroove) != 0 {
			continue
		}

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

		if sign > 0 {
			stbdChecked++
		} else {
			portChecked++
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
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{wing},
			Controls: []model.ControlSurfaceSpec{
				{ID: "flap", ParentID: "main_wing", Type: "flap", Slot: model.SlotFlap, EtaIn: 0.16, EtaOut: 0.54, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true},
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.56, EtaOut: 0.91, HingeFracIn: 0.72, HingeFracOut: 0.72, Symmetric: true, AntiSym: true},
			},
		},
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

func TestAirfoilInteriorProbesAndFuselageContourStationLoopTransform(t *testing.T) {
	t.Parallel()

	// 1. Interior airfoil probes (single-point and sub-interval) must NOT be zeroed at endpoints,
	// whereas full [0, ..., 1] profiles still seal LE and TE to zero.
	af := model.AirfoilSpec{Type: "naca4", Code: "2412"}
	var zu1, zl1 [1]float64
	evalAirfoilProfileInto(af, 2.0, []float64{0.70}, zu1[:], zl1[:])
	if zu1[0] <= zl1[0] || math.Abs(zu1[0]-zl1[0]) < 0.05 {
		t.Fatalf("expected non-zero cambered thickness at single interior probe u=0.70, got zu=%.5f zl=%.5f", zu1[0], zl1[0])
	}

	// Sub-interval LE slat profile [0.0, 0.07, 0.14] must seal LE (0.0) while preserving aft cove wall thickness at 0.14.
	var zuSlat, zlSlat [3]float64
	evalAirfoilProfileInto(af, 2.0, []float64{0.0, 0.07, 0.14}, zuSlat[:], zlSlat[:])
	if zuSlat[0] != 0 || zlSlat[0] != 0 {
		t.Fatalf("expected LE u=0 to close to 0, got zu=%.5f zl=%.5f", zuSlat[0], zlSlat[0])
	}
	if zuSlat[2]-zlSlat[2] < 0.10 {
		t.Fatalf("expected non-pinched LE slat aft wall at u=0.14, got thickness %.5f", zuSlat[2]-zlSlat[2])
	}

	// Full [0.0, 0.5, 1.0] still closes both LE and TE to zero.
	var zuFull, zlFull [3]float64
	evalAirfoilProfileInto(af, 2.0, []float64{0.0, 0.5, 1.0}, zuFull[:], zlFull[:])
	if zuFull[0] != 0 || zlFull[0] != 0 || zuFull[2] != 0 || zlFull[2] != 0 {
		t.Fatalf("expected full chord endpoints [0,1] to close to 0, got LE=(%.5f,%.5f) TE=(%.5f,%.5f)",
			zuFull[0], zlFull[0], zuFull[2], zlFull[2])
	}

	// 2. Open & closed freeform ContourYZ fuselage station loops honor OffsetY and RotateDeg.
	contour := [][2]float64{
		{0.0, 0.5},
		{-0.4, 0.0},
		{0.0, -0.5},
		{0.4, 0.0},
	}
	fusClosed := model.FuselageSpec{
		ID:        "fus_contour",
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Sections: []model.FuselageSection{{
			StationX:  3.0,
			OffsetY:   1.5,
			CenterZ:   0.2,
			RotateDeg: 90.0,
			ContourYZ: contour,
		}},
	}
	closedLoop := BuildFuselageStationLoop(fusClosed, 0, 24)
	if len(closedLoop) != 24 {
		t.Fatalf("expected 24 closed loop points, got %d", len(closedLoop))
	}
	var sumY float64
	for _, pt := range closedLoop {
		sumY += pt.Y
	}
	meanY := sumY / float64(len(closedLoop))
	if math.Abs(meanY-1.5) > 0.10 {
		t.Fatalf("expected closed ContourYZ loop centered near OffsetY=1.5, got meanY=%.4f", meanY)
	}

	fusOpen := fusClosed
	fusOpen.OpenLoop = true
	fusOpen.OpenArcStartDeg = 0
	fusOpen.OpenArcEndDeg = 180
	openLoop := BuildFuselageStationLoop(fusOpen, 0, 16)
	if len(openLoop) != 17 {
		t.Fatalf("expected 17 open arc loop points, got %d", len(openLoop))
	}
	// With RotateDeg=90 and OffsetY=1.5, point 0 (0.0, 0.5) rotates to (-0.5, 0.0) + OffsetY(1.5) => Y < 1.05.
	if openLoop[0].Y > 1.05 {
		t.Fatalf("expected open ContourYZ arc point 0 to reflect RotateDeg=90 + OffsetY=1.5 (Y < 1.05), got %+v", openLoop[0])
	}

	fusCanopy := fusClosed
	fusCanopy.Role = "canopy"
	if got := BuildFuselageStationLoop(fusCanopy, 0, 16); got != nil {
		t.Fatalf("expected nil station loop for legacy canopy fuselage, got %d points", len(got))
	}
}
